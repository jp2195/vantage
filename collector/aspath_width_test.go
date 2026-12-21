package collector

import (
	"net/netip"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jp2195/vantage/bgp"
	"github.com/jp2195/vantage/bmp"
	"github.com/jp2195/vantage/bmp/bmptest"
	vantagev1 "github.com/jp2195/vantage/schema/vantage/v1"
)

// TestSessionASPathWidthComesFromTheMessage holds AS_PATH's AS number width
// to the per-peer header's A flag, whatever the peer negotiated and whether
// or not its Peer Up was seen, and the negotiated width to a second reading
// that is flagged.
func TestSessionASPathWidthComesFromTheMessage(t *testing.T) {
	const aFlag = 0x20
	const (
		noPeerUp = iota
		twoByte
		fourByte
	)
	const widthFlag = vantagev1.ParseFlag_PARSE_FLAG_AS_PATH_WIDTH_FALLBACK
	path := []uint32{65001, 64500, 64496}
	for _, tc := range []struct {
		name         string
		peerType     uint8
		flags        uint8
		negotiated   int
		fourByteWire bool
		withdrawn    bool // the wire is malformed at every width there is evidence for
		fellBack     bool
	}{
		// FRR and IOS-XE, for a peer that declined 4-byte AS numbers.
		{name: "A clear, peer negotiated 2-byte", negotiated: twoByte, fourByteWire: true},
		{name: "A clear, no Peer Up", negotiated: noPeerUp, fourByteWire: true},
		{name: "A clear, peer negotiated 4-byte", negotiated: fourByte, fourByteWire: true},
		// NX-OS and IOS-XR, for the same peer.
		{name: "A set, peer negotiated 2-byte", flags: aFlag, negotiated: twoByte},
		{name: "A set, no Peer Up", flags: aFlag, negotiated: noPeerUp},
		{name: "A set, peer negotiated 4-byte", flags: aFlag, negotiated: fourByte},
		// A Loc-RIB peer's flags byte has no A flag; the bit is reserved.
		{name: "Loc-RIB with the reserved bit set", peerType: bmp.PeerTypeLocRIB, flags: aFlag,
			negotiated: fourByte, fourByteWire: true},
		// Routers that state the wrong width.
		{name: "A clear, 2-byte path, negotiated 2-byte", negotiated: twoByte, fellBack: true},
		{name: "A set, 4-byte path, negotiated 4-byte", flags: aFlag, negotiated: fourByte,
			fourByteWire: true, fellBack: true},
		{name: "A clear, 2-byte path, nothing negotiated says so", negotiated: fourByte, withdrawn: true},
		{name: "A clear, 2-byte path, no Peer Up", negotiated: noPeerUp, fellBack: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestSession()
			ph := peerHdr()
			ph.Type, ph.Flags = tc.peerType, tc.flags
			if tc.negotiated != noPeerUp {
				c := fullCaps()
				c.FourByteAS = tc.negotiated == fourByte
				s.Handle(mustMsg(t, bmptest.PeerUp(ph, netip.MustParseAddr("10.0.0.1"), 179, 33001, c, c, 65000, 65001)))
			}
			ev := mustOne(t, s.Handle(mustMsg(t, bmptest.RouteMonitoring(ph, bgp.BuildUpdate{
				Announced: []bgp.Prefix{{Prefix: netip.MustParsePrefix("192.0.2.0/24")}},
				ASPath:    path, FourByteAS: tc.fourByteWire,
				NextHop: netip.MustParseAddr("10.0.0.9"),
			}))))
			r := ev.Env.GetRoute()
			if got := hasFlag(ev.Env, widthFlag); got != tc.fellBack {
				t.Errorf("width fallback flagged = %v, want %v (flags %v)", got, tc.fellBack, ev.Env.ParseFlags)
			}
			if tc.withdrawn {
				if len(r.GetAnnounced()) != 0 || len(r.GetWithdrawn()) != 1 {
					t.Errorf("announced %v, withdrawn %v; want the route withdrawn", r.GetAnnounced(), r.GetWithdrawn())
				}
				return
			}
			if len(r.GetAnnounced()) != 1 || len(r.GetWithdrawn()) != 0 {
				t.Fatalf("announced %v, withdrawn %v; want the route announced (flags %v)",
					r.GetAnnounced(), r.GetWithdrawn(), ev.Env.ParseFlags)
			}
			var got []uint32
			for _, seg := range r.GetAttrs().GetAsPath() {
				got = append(got, seg.GetAsns()...)
			}
			if !slices.Equal(got, path) {
				t.Errorf("AS path %v, want %v", got, path)
			}
		})
	}
}

// TestCorpusHasNoTreatAsWithdraw: every UPDATE in the captures came from a
// working router, so a route read as withdrawn for a malformed attribute is
// this parser's mistake. Several of the captures begin after the Peer Up,
// which is what makes them read AS_PATH's width off the message.
func TestCorpusHasNoTreatAsWithdraw(t *testing.T) {
	files, err := filepath.Glob("../bgp/testdata/corpus/*/*.bmpcap")
	if err != nil || len(files) == 0 {
		t.Fatalf("no captures found: %v", err)
	}
	for _, f := range files {
		for i, ev := range replayCorpus(t, f) {
			for _, bad := range []vantagev1.ParseFlag{
				vantagev1.ParseFlag_PARSE_FLAG_TREAT_AS_WITHDRAW_7606,
				vantagev1.ParseFlag_PARSE_FLAG_AS_PATH_WIDTH_FALLBACK,
			} {
				if hasFlag(ev.Env, bad) {
					t.Errorf("%s: event %d carries %v", filepath.Base(f), i, bad)
				}
			}
		}
	}
}

// TestSessionMixedFamilyUpdateBecomesOneEventPerFamily: a subject and an
// envelope each name one family, so IPv4 routes that share an UPDATE with
// IPv6 ones must not be published as IPv6.
func TestSessionMixedFamilyUpdateBecomesOneEventPerFamily(t *testing.T) {
	s := newTestSession()
	c := fullCaps()
	s.Handle(mustMsg(t, bmptest.PeerUp(peerHdr(), netip.MustParseAddr("10.0.0.1"), 179, 33001, c, c, 65000, 65001)))
	evs := s.Handle(mustMsg(t, bmptest.RouteMonitoring(peerHdr(), bgp.BuildUpdate{
		Withdrawn: []bgp.Prefix{{Prefix: netip.MustParsePrefix("192.0.2.0/24")}},
		ASPath:    []uint32{65001}, FourByteAS: true,
		MP: &bgp.BuildMP{Family: bgp.FamilyIPv6U, NextHop: netip.MustParseAddr("2001:db8::9"),
			PlainAnnounced: []bgp.Prefix{{Prefix: netip.MustParsePrefix("2001:db8:1::/48")}}},
	})))
	if len(evs) != 2 {
		t.Fatalf("got %d events, want one per family: %+v", len(evs), evs)
	}
	v4, v6 := evs[0], evs[1]
	if r := v4.Env.GetRoute(); r.GetFamily().GetAfi() != 1 || len(r.GetWithdrawn()) != 1 || len(r.GetAnnounced()) != 0 {
		t.Errorf("ipv4 event = %+v", r)
	}
	if r := v6.Env.GetRoute(); r.GetFamily().GetAfi() != 2 || len(r.GetAnnounced()) != 1 || len(r.GetWithdrawn()) != 0 {
		t.Errorf("ipv6 event = %+v", r)
	}
	if v4.Subject == v6.Subject || v4.MsgID == v6.MsgID || v6.Env.Seq != v4.Env.Seq+1 {
		t.Errorf("events are not distinct messages: %q %q, %q %q, seq %d then %d",
			v4.Subject, v6.Subject, v4.MsgID, v6.MsgID, v4.Env.Seq, v6.Env.Seq)
	}
}
