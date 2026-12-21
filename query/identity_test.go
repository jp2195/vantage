package query

import (
	"bytes"
	"net/netip"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jp2195/netkit/secret"
	"github.com/jp2195/vantage/bgp"
	"github.com/jp2195/vantage/bmp"
	"github.com/jp2195/vantage/bmp/bmptest"
	"github.com/jp2195/vantage/chtest"
	"github.com/jp2195/vantage/collector"
	"github.com/jp2195/vantage/sink"
)

// The tests in this file run BMP messages through the collector's session and
// the writer's rows into ClickHouse and ask this package what is current: what
// makes two peers or two routes the same one is agreed between all three, and
// a test of any one of them alone cannot see the other two disagree.

// bmpFeed returns a function that archives BMP messages from one router.
func bmpFeed(t *testing.T, router netip.Addr) func(msgs ...[]byte) {
	t.Helper()
	return bmpFeedAt(t, router, time.Now)
}

// bmpFeedAt is bmpFeed with the collector's clock.
func bmpFeedAt(t *testing.T, router netip.Addr, now func() time.Time) func(msgs ...[]byte) {
	t.Helper()
	requireQuery(t, t.Context())
	ch, err := sink.NewClickHouse(t.Context(), secret.NewClickHouseDSN(chtest.DSN(testDB)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ch.Close() })
	s := collector.NewSession(router, "identity-test", uint64(now().UnixNano()), now, collector.Overrides{})
	stream := uint64(0)
	return func(msgs ...[]byte) {
		t.Helper()
		for _, raw := range msgs {
			for r := bytes.NewReader(raw); r.Len() > 0; {
				m, err := bmp.ReadMsg(r)
				if err != nil {
					t.Fatal(err)
				}
				for _, ev := range s.Handle(m) {
					stream++
					rows, err := sink.RowsFor(ev.Env, stream)
					if err != nil {
						t.Fatal(err)
					}
					if err := ch.Insert(t.Context(), rows); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
}

func identityCaps(families ...bgp.Family) bgp.Caps {
	c := bgp.Caps{FourByteAS: true, MP: map[bgp.Family]bool{}}
	for _, f := range families {
		c.MP[f] = true
	}
	return c
}

func identityPeerUp(ph bmp.PeerHeader, remotePort uint16, families ...bgp.Family) []byte {
	c := identityCaps(families...)
	return bmptest.PeerUp(ph, netip.MustParseAddr("192.0.2.1"), 179, remotePort, c, c, 65000, ph.AS)
}

func identityAnnounce(ph bmp.PeerHeader, prefixes ...string) []byte {
	u := bgp.BuildUpdate{NextHop: ph.Addr, ASPath: []uint32{ph.AS}, FourByteAS: true}
	for _, p := range prefixes {
		u.Announced = append(u.Announced, bgp.Prefix{Prefix: netip.MustParsePrefix(p)})
	}
	return bmptest.RouteMonitoring(ph, u)
}

// Two VRFs of one router may each have a peer at the same address. They are
// two peers with two tables.
func TestPeersInTwoVRFsWithOneAddressAreTwoPeers(t *testing.T) {
	q := requireQuery(t, t.Context())
	router := netip.MustParseAddr("192.0.2.101")
	feed := bmpFeed(t, router)

	global := bmp.PeerHeader{Addr: netip.MustParseAddr("192.0.2.2"), AS: 64496, BGPID: "192.0.2.2", Timestamp: time.Now()}
	vrf := global
	vrf.Type = bmp.PeerTypeRD
	vrf.Distinguisher = 65000<<32 | 10

	type route struct{ peerRD, prefix string }
	live := func(f RouteFilter) []route {
		t.Helper()
		f.Router, f.OriginASN = router, global.AS
		rows, err := q.Routes(t.Context(), f)
		if err != nil {
			t.Fatal(err)
		}
		var out []route
		for _, r := range rows {
			out = append(out, route{r.PeerRD, r.Prefix})
		}
		slices.SortFunc(out, func(a, b route) int {
			return slices.Compare([]string{a.peerRD, a.prefix}, []string{b.peerRD, b.prefix})
		})
		return out
	}
	check := func(when string, got []route, want ...route) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: live routes are %v, want %v", when, got, want)
		}
	}

	feed(
		identityPeerUp(global, 40001, bgp.FamilyIPv4U), identityPeerUp(vrf, 40002, bgp.FamilyIPv4U),
		identityAnnounce(global, "198.51.100.0/24"), identityAnnounce(vrf, "198.51.100.0/24", "203.0.113.0/24"),
	)
	check("both up", live(RouteFilter{}),
		route{"", "198.51.100.0/24"}, route{"65000:10", "198.51.100.0/24"}, route{"65000:10", "203.0.113.0/24"})
	check("peer_rd=65000:10", live(RouteFilter{Peer: vrf.Addr, PeerRD: "65000:10"}),
		route{"65000:10", "198.51.100.0/24"}, route{"65000:10", "203.0.113.0/24"})
	check("peer_rd=0:0", live(RouteFilter{Peer: global.Addr, PeerRD: GlobalPeerRD}), route{"", "198.51.100.0/24"})

	feed(bmptest.RouteMonitoring(vrf, bgp.BuildUpdate{Withdrawn: []bgp.Prefix{{Prefix: netip.MustParsePrefix("198.51.100.0/24")}}}))
	check("withdrawn in the VRF only", live(RouteFilter{}), route{"", "198.51.100.0/24"}, route{"65000:10", "203.0.113.0/24"})

	feed(bmptest.PeerDown(vrf, 2, nil))
	check("VRF peer down", live(RouteFilter{}), route{"", "198.51.100.0/24"})

	peers, err := q.Peers(t.Context(), PeerFilter{Router: router})
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, p := range peers {
		states[p.PeerRD] = p.State
	}
	if len(peers) != 2 || states[""] != "up" || states["65000:10"] != "down" {
		t.Errorf("peers are %+v, want the global one up and 65000:10 down", peers)
	}
}

// BMP sends no withdrawals when a peer goes down. A route the peer does not
// send again in its next session is gone, though the BMP session that carried
// both is still the same one.
func TestAPeersRoutesEndWithItsSession(t *testing.T) {
	q := requireQuery(t, t.Context())
	router := netip.MustParseAddr("192.0.2.102")
	feed := bmpFeed(t, router)

	pre := bmp.PeerHeader{Addr: netip.MustParseAddr("192.0.2.2"), AS: 64496, BGPID: "192.0.2.2", Timestamp: time.Now()}
	// FRR mirrors the post-policy view without a Peer Up of its own.
	post := pre
	post.Flags = 0x40

	live := func() []string {
		t.Helper()
		rows, err := q.Routes(t.Context(), RouteFilter{Router: router, OriginASN: pre.AS})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rows {
			out = append(out, r.RIB+" "+r.Prefix)
		}
		slices.Sort(out)
		return out
	}
	check := func(when string, want ...string) {
		t.Helper()
		if got := live(); !slices.Equal(got, want) {
			t.Errorf("%s: live routes are %v, want %v", when, got, want)
		}
	}

	feed(identityPeerUp(pre, 40001, bgp.FamilyIPv4U),
		identityAnnounce(pre, "198.51.100.0/24", "203.0.113.0/24"), identityAnnounce(post, "198.51.100.0/24", "203.0.113.0/24"))
	check("first session", "in_post 198.51.100.0/24", "in_post 203.0.113.0/24", "in_pre 198.51.100.0/24", "in_pre 203.0.113.0/24")

	feed(bmptest.PeerDown(pre, 2, nil))
	check("peer down")

	feed(identityPeerUp(pre, 40002, bgp.FamilyIPv4U), identityAnnounce(pre, "198.51.100.0/24"), identityAnnounce(post, "198.51.100.0/24"))
	check("second session", "in_post 198.51.100.0/24", "in_pre 198.51.100.0/24")

	// The router repeating a Peer Up it already sent changes nothing; one with
	// new ports is a session whose predecessor's Peer Down never came.
	feed(identityPeerUp(pre, 40002, bgp.FamilyIPv4U))
	check("repeated Peer Up", "in_post 198.51.100.0/24", "in_pre 198.51.100.0/24")
	feed(identityPeerUp(pre, 40003, bgp.FamilyIPv4U), identityAnnounce(pre, "203.0.113.0/24"))
	check("Peer Up with new ports", "in_pre 203.0.113.0/24")
}

func TestEVPNRoutesKeepTheIdentityTheirTypeGivesThem(t *testing.T) {
	q := requireQuery(t, t.Context())
	router := netip.MustParseAddr("192.0.2.103")
	feed := bmpFeed(t, router)
	ph := bmp.PeerHeader{Addr: netip.MustParseAddr("192.0.2.2"), AS: 64496, BGPID: "192.0.2.2", Timestamp: time.Now()}

	send := func(withdraw bool, routes ...bgp.EvpnRoute) {
		t.Helper()
		mp := &bgp.BuildMP{Family: bgp.FamilyEVPN, NextHop: ph.Addr}
		if withdraw {
			mp.EvpnWithdrawn = routes
		} else {
			mp.EvpnAnnounced = routes
		}
		feed(bmptest.RouteMonitoring(ph, bgp.BuildUpdate{ASPath: []uint32{ph.AS}, FourByteAS: true, MP: mp}))
	}
	live := func(routeType uint8) []EVPNRoute {
		t.Helper()
		rows, err := q.EVPNRoutes(t.Context(), EVPNRouteFilter{Router: router, RouteType: routeType})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	const rd, segment1, segment2 = "65000:10", "00112233445566778899", "00112233445566778800"
	feed(identityPeerUp(ph, 40001, bgp.FamilyEVPN))

	// One Inclusive Multicast route per router in the EVPN instance, alike in
	// everything but the router.
	send(false,
		bgp.EvpnRoute{RouteType: 3, RD: rd, OriginatingIP: "192.0.2.11"},
		bgp.EvpnRoute{RouteType: 3, RD: rd, OriginatingIP: "192.0.2.12"})
	if got := live(3); len(got) != 2 || got[0].IP == got[1].IP {
		t.Errorf("two routers' multicast routes are %+v, want both, each with its router's address", got)
	}

	// A host that moves between segments is one route, and a withdrawal need
	// not repeat the segment.
	host := bgp.EvpnRoute{RouteType: 2, RD: rd, MAC: "00:00:5e:00:53:01", ESI: segment1, Labels: []uint32{100}}
	send(false, host)
	host.ESI = segment2
	send(false, host)
	if got := live(2); len(got) != 1 || got[0].ESI != segment2 {
		t.Errorf("after the host moved its routes are %+v, want one on %s", got, segment2)
	}
	host.ESI = ""
	send(true, host)
	if got := live(2); len(got) != 0 {
		t.Errorf("after the withdrawal the host's routes are %+v, want none", got)
	}

	// An Ethernet A-D route is about the segment.
	send(false,
		bgp.EvpnRoute{RouteType: 1, RD: rd, ESI: segment1, Labels: []uint32{0}},
		bgp.EvpnRoute{RouteType: 1, RD: rd, ESI: segment2, Labels: []uint32{0}})
	if got := live(1); len(got) != 2 {
		t.Errorf("two segments' A-D routes are %+v, want both", got)
	}
}

// NX-OS puts a link's ids in the BGP-LS Attribute, which a withdrawal does not
// carry. With them in the link's identity a withdrawn link stayed current.
func TestAWithdrawnLinkLeavesCurrentState(t *testing.T) {
	q := requireQuery(t, t.Context())
	router := netip.MustParseAddr("192.0.2.104")
	feed := bmpFeed(t, router)
	raw, err := os.ReadFile("../bgp/testdata/corpus/nxos/n9kv-10.6.2-p3-ls-withdraw.bmpcap")
	if err != nil {
		t.Fatal(err)
	}
	ph, _, err := bmp.ParsePeerHeader(raw[6:])
	if err != nil {
		t.Fatal(err)
	}
	feed(identityPeerUp(ph, 40001, bgp.FamilyBGPLS))

	links := func() []LSLink {
		t.Helper()
		rows, err := q.LSLinks(t.Context(), LSLinkFilter{Router: router})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	// The capture withdraws each of two links and announces it again, with the
	// ids and without, and ends with both announced.
	var counts []int
	withID := false
	for r := bytes.NewReader(raw); r.Len() > 0; {
		start := len(raw) - r.Len()
		if _, err := bmp.ReadMsg(r); err != nil {
			t.Fatal(err)
		}
		feed(raw[start : len(raw)-r.Len()])
		now := links()
		counts = append(counts, len(now))
		for _, l := range now {
			withID = withID || l.Local.InterfaceID != 0
		}
	}
	if got, want := slices.Compact(counts), []int{0, 1, 0, 1, 0, 1, 2}; !slices.Equal(got, want) {
		t.Errorf("the number of live links went %v, want %v", got, want)
	}
	if !withID {
		t.Error("no link reported the interface id its attribute carries")
	}
}

// A route is part of a table dump until the dump ends, at the End-of-RIB
// marker or ten minutes after a Peer Up without one. Being the first the
// window holds of its route does not make a row part of a dump.
func TestAChangeIsNotADumpWhateverTheWindow(t *testing.T) {
	q := requireQuery(t, t.Context())
	router := netip.MustParseAddr("192.0.2.105")
	start := time.Now().Add(-6 * time.Hour).Truncate(time.Second)
	clock := start
	feed := bmpFeedAt(t, router, func() time.Time { return clock })

	marked := bmp.PeerHeader{Addr: netip.MustParseAddr("192.0.2.2"), AS: 64496, BGPID: "192.0.2.2", Timestamp: start}
	unmarked := bmp.PeerHeader{Addr: netip.MustParseAddr("192.0.2.3"), AS: 64497, BGPID: "192.0.2.3", Timestamp: start}
	endOfRIB := bmptest.RouteMonitoring(marked, bgp.BuildUpdate{})

	feed(identityPeerUp(marked, 40001, bgp.FamilyIPv4U), identityPeerUp(unmarked, 40002, bgp.FamilyIPv4U))
	clock = start.Add(time.Minute)
	feed(
		identityAnnounce(marked, "198.51.100.0/25"), identityAnnounce(marked, "198.51.100.128/25"), endOfRIB,
		identityAnnounce(marked, "203.0.113.0/25"), // new, after the marker
		identityAnnounce(unmarked, "198.51.100.0/25"),
	)
	changes := start.Add(3 * time.Hour)
	clock = changes
	feed(
		identityAnnounce(marked, "198.51.100.0/25"),
		identityAnnounce(unmarked, "198.51.100.0/25"),
		identityAnnounce(unmarked, "203.0.113.128/25"), // new, long after the Peer Up
	)
	flap := start.Add(4 * time.Hour)
	clock = flap
	feed(
		bmptest.PeerDown(marked, 2, nil), identityPeerUp(marked, 40003, bgp.FamilyIPv4U),
		identityAnnounce(marked, "198.51.100.0/25"), identityAnnounce(marked, "198.51.100.128/25"), endOfRIB,
	)

	type counts struct{ dump, readvertise uint64 }
	for _, tc := range []struct {
		name             string
		since            time.Time
		marked, unmarked counts
	}{
		{"from the start", start, counts{4, 2}, counts{1, 2}},
		{"after the first dumps", changes, counts{2, 1}, counts{0, 2}},
		{"the flap only", flap, counts{2, 0}, counts{}},
	} {
		peers, err := q.ChurnByPeer(t.Context(), ChurnFilter{Router: router, Since: tc.since})
		if err != nil {
			t.Fatal(err)
		}
		got := map[netip.Addr]counts{}
		for _, p := range peers {
			got[p.PeerIP] = counts{p.Dump, p.Readvertise}
		}
		if got[marked.Addr] != tc.marked || got[unmarked.Addr] != tc.unmarked {
			t.Errorf("%s: dumps and changes are %+v with a marker and %+v without, want %+v and %+v",
				tc.name, got[marked.Addr], got[unmarked.Addr], tc.marked, tc.unmarked)
		}
		rows, _, err := q.DumpCounts(t.Context(), CollectionFilter{Router: router, Since: tc.since})
		if err != nil || len(rows) != 1 {
			t.Fatalf("%s: DumpCounts: %d rows, %v", tc.name, len(rows), err)
		}
		if want := tc.marked.dump + tc.unmarked.dump; rows[0].Dumps != want {
			t.Errorf("%s: DumpCounts says %d dumps, want %d", tc.name, rows[0].Dumps, want)
		}
	}
}
