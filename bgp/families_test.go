package bgp

import (
	"net/netip"
	"slices"
	"testing"
)

// TestParseUpdateSplitsFamilies: an UPDATE may name a different family in each
// of its three NLRI places, and each family's routes must come back under
// that family with its own next hop.
func TestParseUpdateSplitsFamilies(t *testing.T) {
	v6 := netip.MustParsePrefix("2001:db8:1::/48")
	v4 := netip.MustParsePrefix("192.0.2.0/24")
	gone := netip.MustParsePrefix("198.51.100.0/24")
	body := AppendUpdate(nil, BuildUpdate{
		Announced: []Prefix{{Prefix: v4}}, Withdrawn: []Prefix{{Prefix: gone}},
		ASPath: []uint32{64500}, FourByteAS: true, NextHop: netip.MustParseAddr("10.0.0.9"),
		MP: &BuildMP{Family: FamilyIPv6U, NextHop: netip.MustParseAddr("2001:db8::9"),
			PlainAnnounced: []Prefix{{Prefix: v6}}},
	})[19:]
	// A withdrawal of a third family in the same message.
	vpn := []VpnPrefix{{Prefix: v4, RD: "65000:1", Labels: []uint32{withdrawLabel >> 4}}}
	attr := buildAttr(0x80, attrMPUnreach, mpUnreachVal(FamilyVPNv4, appendLabeledNLRI(nil, vpn, false, true)))
	wl := int(body[0])<<8 | int(body[1])
	al := int(body[2+wl])<<8 | int(body[3+wl])
	attrs := append(slices.Clone(body[4+wl:4+wl+al]), attr...)
	body = buildBody(body[2:2+wl], attrs, body[4+wl+al:])

	u, err := ParseUpdate(body, capsV4(false))
	if err != nil {
		t.Fatal(err)
	}
	parts := append([]*Update{u}, u.Rest...)
	if len(parts) != 3 {
		t.Fatalf("got %d families, want 3: %+v", len(parts), parts)
	}
	c, six, l3 := parts[0], parts[1], parts[2]
	if c.Family != FamilyIPv4U || len(c.Announced) != 1 || c.Announced[0].Prefix != v4 ||
		len(c.Withdrawn) != 1 || c.Withdrawn[0].Prefix != gone || c.Attrs.NextHop != "10.0.0.9" {
		t.Errorf("ipv4 part = %+v", c)
	}
	if six.Family != FamilyIPv6U || len(six.Announced) != 1 || six.Announced[0].Prefix != v6 ||
		len(six.Withdrawn) != 0 || six.Attrs.NextHop != "2001:db8::9" {
		t.Errorf("ipv6 part = %+v", six)
	}
	if l3.Family != FamilyVPNv4 || len(l3.VpnWithdrawn) != 1 || l3.Attrs.NextHop != "" {
		t.Errorf("vpnv4 part = %+v", l3)
	}
	for _, p := range parts {
		if len(p.Attrs.AsPath) != 1 {
			t.Errorf("%v lost the shared attributes: %v", p.Family, p.Attrs)
		}
	}
}

// TestParseUpdateReannouncedIsNotWithdrawn holds RFC 4271 4.3's rule for a
// route in both halves of one UPDATE, and its limits: another path of the
// same prefix, or the same prefix under another RD, is a different route.
func TestParseUpdateReannouncedIsNotWithdrawn(t *testing.T) {
	p := netip.MustParsePrefix("192.0.2.0/24")
	t.Run("ipv4", func(t *testing.T) {
		u, err := ParseUpdate(AppendUpdate(nil, BuildUpdate{
			AddPath:   true,
			Announced: []Prefix{{Prefix: p, PathID: 1}},
			Withdrawn: []Prefix{{Prefix: p, PathID: 1}, {Prefix: p, PathID: 2}},
			ASPath:    []uint32{64500}, FourByteAS: true, NextHop: netip.MustParseAddr("10.0.0.9"),
		})[19:], capsV4(true))
		if err != nil {
			t.Fatal(err)
		}
		if len(u.Announced) != 1 || len(u.Withdrawn) != 1 || u.Withdrawn[0].PathID != 2 {
			t.Errorf("announced %v, withdrawn %v; want path 1 announced and only path 2 withdrawn", u.Announced, u.Withdrawn)
		}
	})
	t.Run("vpnv4", func(t *testing.T) {
		u, err := ParseUpdate(AppendUpdate(nil, BuildUpdate{
			ASPath: []uint32{64500}, FourByteAS: true,
			MP: &BuildMP{Family: FamilyVPNv4, NextHop: netip.MustParseAddr("10.0.0.9"),
				Announced: []VpnPrefix{{Prefix: p, RD: "65000:1", Labels: []uint32{100}}},
				Withdrawn: []VpnPrefix{
					{Prefix: p, RD: "65000:1", Labels: []uint32{200}},
					{Prefix: p, RD: "65000:2", Labels: []uint32{200}},
				}},
		})[19:], capsV4(false))
		if err != nil {
			t.Fatal(err)
		}
		if len(u.VpnAnnounced) != 1 || len(u.VpnWithdrawn) != 1 || u.VpnWithdrawn[0].RD != "65000:2" {
			t.Errorf("announced %v, withdrawn %v; want only 65000:2 withdrawn", u.VpnAnnounced, u.VpnWithdrawn)
		}
	})
	t.Run("evpn host moved to another segment", func(t *testing.T) {
		host := EvpnRoute{RouteType: 2, RD: "65000:1", MAC: "52:31:d4:03:1b:08", Labels: []uint32{10010}}
		moved := host
		moved.ESI = "03aabbccddeeff000001"
		seg := EvpnRoute{RouteType: 1, RD: "65000:1", ESI: "03aabbccddeeff000001", Labels: []uint32{0}}
		other := seg
		other.ESI = "03aabbccddeeff000002"
		u, err := ParseUpdate(AppendUpdate(nil, BuildUpdate{
			ASPath: []uint32{64500}, FourByteAS: true,
			MP: &BuildMP{Family: FamilyEVPN, NextHop: netip.MustParseAddr("10.0.0.9"),
				EvpnAnnounced: []EvpnRoute{moved, seg}, EvpnWithdrawn: []EvpnRoute{host, other}},
		})[19:], capsV4(false))
		if err != nil {
			t.Fatal(err)
		}
		if len(u.EvpnAnnounced) != 2 || len(u.EvpnWithdrawn) != 1 || u.EvpnWithdrawn[0].RouteType != 1 {
			t.Errorf("announced %v, withdrawn %v; want only the other segment withdrawn", u.EvpnAnnounced, u.EvpnWithdrawn)
		}
	})
}

// TestDecodeLsLinkIPv6Addresses: an IPv6-only link is identified by its IPv6
// addresses, and a link with both keeps the IPv6 ones as undecoded TLVs.
func TestDecodeLsLinkIPv6Addresses(t *testing.T) {
	desc := func(typ uint16, last byte) []byte {
		return lsTLVBytes(nil, typ, lsTLVBytes(nil, 515, []byte{10, 255, 0, last}))
	}
	a, b := netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("2001:db8::2")
	link := func(extra ...[]byte) LsLinkNLRI {
		t.Helper()
		v := append([]byte{3, 0, 0, 0, 0, 0, 0, 0, 0}, desc(256, 1)...)
		v = append(v, desc(257, 2)...)
		v = append(v, slices.Concat(extra...)...)
		_, links, _, _, err := DecodeLsNLRI(lsTLVBytes(nil, 2, v))
		if err != nil || len(links) != 1 {
			t.Fatalf("links %v, err %v", links, err)
		}
		return links[0]
	}
	six := slices.Concat(lsTLVBytes(nil, 261, a.AsSlice()), lsTLVBytes(nil, 262, b.AsSlice()))
	if l := link(six); l.LocalIfAddr != a || l.RemoteIfAddr != b || len(l.Unknown) != 0 {
		t.Errorf("IPv6-only link = %+v", l)
	}
	l := link(lsTLVBytes(nil, 259, []byte{10, 1, 0, 2}), lsTLVBytes(nil, 260, []byte{10, 1, 0, 3}), six)
	if l.LocalIfAddr != netip.MustParseAddr("10.1.0.2") || l.RemoteIfAddr != netip.MustParseAddr("10.1.0.3") || len(l.Unknown) != 2 {
		t.Errorf("dual-stack link = %+v", l)
	}
}

// TestDecodeLsLinkNestedIPv6TLV: a node descriptor's undecoded sub-TLVs share
// LsLinkNLRI.Unknown with the link's own. One numbered like the link's IPv6
// address TLV must not be taken for it, whatever its length.
func TestDecodeLsLinkNestedIPv6TLV(t *testing.T) {
	for _, n := range []int{0, 3, 16} {
		local := append(lsTLVBytes(nil, 515, []byte{10, 255, 0, 1}), lsTLVBytes(nil, 261, make([]byte, n))...)
		v := append([]byte{3, 0, 0, 0, 0, 0, 0, 0, 0}, lsTLVBytes(nil, 256, local)...)
		v = append(v, lsTLVBytes(nil, 257, lsTLVBytes(nil, 515, []byte{10, 255, 0, 2}))...)
		_, links, _, _, err := DecodeLsNLRI(lsTLVBytes(nil, 2, v))
		if err != nil || len(links) != 1 {
			t.Fatalf("%d bytes: links %v, err %v", n, links, err)
		}
		if links[0].LocalIfAddr.IsValid() {
			t.Errorf("%d bytes: a node sub-TLV became the link's address %v", n, links[0].LocalIfAddr)
		}
	}
}
