package sink

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	vantagev1 "github.com/jp2195/vantage/schema/vantage/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	idVRFRouter  = "10.0.197.1"
	idLinkRouter = "10.0.197.2"
	idEVPNRouter = "10.0.197.3"
	idPeer       = "10.255.197.1"
)

// idEnv builds an envelope of one session of idPeer on router.
func idEnv(router string, peer *vantagev1.PeerId, peerSession uint32, ts time.Time) *vantagev1.Envelope {
	return &vantagev1.Envelope{
		CollectorId: "c1",
		Router:      &vantagev1.RouterId{Ip: router, SysName: "dash-id"},
		Peer:        peer,
		SessionId:   9900,
		PeerSession: peerSession,
		TsRouter:    timestamppb.New(ts),
		TsCollector: timestamppb.New(ts),
	}
}

func idPeerEvent(router string, peer *vantagev1.PeerId, peerSession uint32, kind vantagev1.PeerEvent_Kind) *vantagev1.Envelope {
	e := idEnv(router, peer, peerSession, corpusCollectorClock.Add(-time.Hour))
	e.Payload = &vantagev1.Envelope_PeerEvent{PeerEvent: &vantagev1.PeerEvent{Kind: kind}}
	return e
}

func idInsert(t *testing.T, ctx context.Context, ch *ClickHouse, envs ...*vantagev1.Envelope) {
	t.Helper()
	for i, e := range envs {
		e.Seq = uint64(i + 1)
		if err := ch.Insert(ctx, mustRowsFor(t, e, uint64(i+1))); err != nil {
			t.Fatalf("insert envelope %d: %v", i, err)
		}
	}
}

// Two VRFs may use one peer address. The peer in one being down says nothing
// about the peer in the other.
func TestFleetPeerStatusCountsAPeerInEachVRF(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	ch := requireClickHouse(t, ctx)
	defer ch.Close()
	blue := &vantagev1.PeerId{Ip: idPeer, Asn: 65001, Distinguisher: 65000<<32 | 1}
	red := &vantagev1.PeerId{Ip: idPeer, Asn: 65001, Distinguisher: 65000<<32 | 2}
	idInsert(t, ctx, ch,
		idPeerEvent(idVRFRouter, blue, 1, vantagev1.PeerEvent_KIND_UP),
		idPeerEvent(idVRFRouter, red, 1, vantagev1.PeerEvent_KIND_UP),
		idPeerEvent(idVRFRouter, red, 1, vantagev1.PeerEvent_KIND_DOWN))

	sql := strings.Replace(panelSQL(t, "fleet-health", "Peer status", "A"), psInnerGrouping,
		"WHERE peer_current.router_ip = toIPv6('"+idVRFRouter+"') "+psInnerGrouping, 1)
	var up, down, viewLost, unspecified, stale uint64
	if err := ch.conn.QueryRow(ctx, qualify(ch, sql)).Scan(&up, &down, &viewLost, &unspecified, &stale); err != nil {
		t.Fatal(err)
	}
	if up+stale != 1 || down != 1 {
		t.Errorf("up %d, stale %d, down %d; want one peer up (stale, with no heartbeat) and one down", up, stale, down)
	}
}

// Many routers send a link's identifiers in the link's attributes and not in
// its NLRI, and a link the peer's last BGP session sent is gone unless the
// new one sends it again.
func TestLinksTableShowsAttributeLinkIDsOfTheLiveSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	ch := requireClickHouse(t, ctx)
	defer ch.Close()
	peer := &vantagev1.PeerId{Ip: idPeer, Asn: 65001}
	link := func(peerSession uint32, remote byte) *vantagev1.Envelope {
		e := idEnv(idLinkRouter, peer, peerSession, corpusCollectorClock)
		e.Payload = &vantagev1.Envelope_Ls{Ls: &vantagev1.LsEvent{Links: []*vantagev1.LsLink{{
			Protocol: 3, Identifier: 100,
			Local: lsDesc([]byte{10, 255, 97, 1}), Remote: lsDesc([]byte{10, 255, 97, remote}),
			AttrLinkLocalId: 41, AttrLinkRemoteId: 42, IgpMetric: 10,
		}}}}
		return e
	}
	idInsert(t, ctx, ch,
		idPeerEvent(idLinkRouter, peer, 1, vantagev1.PeerEvent_KIND_UP),
		link(1, 2), link(1, 3),
		idPeerEvent(idLinkRouter, peer, 1, vantagev1.PeerEvent_KIND_DOWN),
		idPeerEvent(idLinkRouter, peer, 2, vantagev1.PeerEvent_KIND_UP),
		link(2, 2))

	sql := substituteGrafana(panelSQL(t, "link-state-links", "Links", "A"),
		topologyVarsOn(idLinkRouter, idPeer, "0", "0"))
	rows, err := ch.conn.Query(ctx, qualify(ch, sql))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols := rows.Columns()
	got := dashRowsAsStrings(t, rows)
	if len(got) != 1 {
		t.Fatalf("the table shows %d links, want only the one the live session sent: %v", len(got), got)
	}
	for col, want := range map[string]string{"remote": "10.255.97.2", "local_link_id": "41", "remote_link_id": "42"} {
		if v := got[0][slices.Index(cols, col)]; v != want {
			t.Errorf("%s = %q, want %q", col, v, want)
		}
	}
}

// Two Ethernet segments of one route distinguisher are two routes, and a flap
// of one is not a flap of the other.
func TestEvpnChurnKeepsEthernetSegmentsApart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	ch := requireClickHouse(t, ctx)
	defer ch.Close()
	const esiA, esiB = "00010203040506070801", "00010203040506070802"
	peer := &vantagev1.PeerId{Ip: idPeer, Asn: 65001}
	segment := func(ago time.Duration, esi string, withdraw bool) *vantagev1.Envelope {
		e := idEnv(idEVPNRouter, peer, 1, corpusCollectorClock.Add(-ago))
		r := []*vantagev1.EvpnRoute{{RouteType: 4, Rd: "65000:97", Esi: esi, OriginatingIp: "192.0.2.97"}}
		ev := &vantagev1.RouteEvent{Family: &vantagev1.Family{Afi: 25, Safi: 70}, Attrs: &vantagev1.PathAttributes{}}
		if withdraw {
			ev.EvpnWithdrawn = r
		} else {
			ev.EvpnAnnounced = r
		}
		e.Payload = &vantagev1.Envelope_Route{Route: ev}
		return e
	}
	idInsert(t, ctx, ch,
		idPeerEvent(idEVPNRouter, peer, 1, vantagev1.PeerEvent_KIND_UP),
		segment(4*time.Minute, esiA, false),
		segment(3*time.Minute, esiA, true),
		segment(2*time.Minute, esiB, false))

	const anchor = "$__timeFilter(ts_collector)"
	sql := strings.Replace(panelSQL(t, "evpn-churn", "Most unstable routes", "A"), anchor,
		anchor+" AND router_ip = toIPv6('"+idEVPNRouter+"')", 1)
	rows, err := ch.conn.Query(ctx, qualify(ch, substituteGrafana(sql, map[string]string{"rib": ".*", "route_type": ".*"})))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols := rows.Columns()
	flaps := map[string]string{}
	for _, r := range dashRowsAsStrings(t, rows) {
		flaps[r[slices.Index(cols, "route")]] = r[slices.Index(cols, "flaps")]
	}
	a, b := "ESI "+esiA+" / 192.0.2.97", "ESI "+esiB+" / 192.0.2.97"
	if len(flaps) != 2 || flaps[a] != "0" || flaps[b] != "0" {
		t.Errorf("flaps by route %v, want %q and %q at 0 each", flaps, a, b)
	}
}
