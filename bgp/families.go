package bgp

import (
	"bytes"
	"slices"

	"google.golang.org/protobuf/proto"

	vantagev1 "github.com/jp2195/vantage/schema/vantage/v1"
)

// mergeFamilies gathers what one UPDATE said about each address family into
// one Update per family, the first returned and the others in its Rest.
//
// An UPDATE has three places for NLRI, each with its own family: the classic
// IPv4 unicast fields (held in u, along with the attributes every family
// shares), MP_REACH_NLRI and MP_UNREACH_NLRI. RFC 4760 requires none of them
// to agree. Either MP part may be nil, or carry no family at all when its
// attribute was too short to name one.
func mergeFamilies(u, reach, unreach *Update) *Update {
	var parts []*Update
	if len(u.Announced) > 0 || len(u.Withdrawn) > 0 {
		parts = append(parts, &Update{
			Family: FamilyIPv4U, Attrs: &vantagev1.PathAttributes{},
			Announced: u.Announced, Withdrawn: u.Withdrawn,
		})
	}
	for _, p := range []*Update{reach, unreach} {
		if p == nil || p.Family == (Family{}) {
			continue
		}
		if i := slices.IndexFunc(parts, func(q *Update) bool { return q.Family == p.Family }); i >= 0 {
			parts[i].absorb(p)
		} else {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return u
	}
	for _, p := range parts {
		// NEXT_HOP is the classic fields' next hop. An MP_REACH_NLRI brings
		// its own.
		nextHop := p.Attrs.NextHop
		if nextHop == "" && (p.Family == FamilyIPv4U || len(parts) == 1) {
			nextHop = u.Attrs.NextHop
		}
		p.Attrs = u.Attrs
		if len(parts) > 1 {
			p.Attrs = proto.CloneOf(u.Attrs)
		}
		p.Attrs.NextHop = nextHop
		p.LsAttrs = u.LsAttrs
		p.EndOfRIB = u.EndOfRIB
		p.TreatAsWithdraw = u.TreatAsWithdraw
		flags := p.Flags
		p.Flags = slices.Clone(u.Flags)
		for _, f := range flags {
			p.flag(f)
		}
		if !p.TreatAsWithdraw {
			p.dropReannounced()
		}
	}
	parts[0].Rest = parts[1:]
	return parts[0]
}

// absorb adds p's NLRI to u's. Both are of one family.
func (u *Update) absorb(p *Update) {
	u.Announced = append(u.Announced, p.Announced...)
	u.Withdrawn = append(u.Withdrawn, p.Withdrawn...)
	u.VpnAnnounced = append(u.VpnAnnounced, p.VpnAnnounced...)
	u.VpnWithdrawn = append(u.VpnWithdrawn, p.VpnWithdrawn...)
	u.EvpnAnnounced = append(u.EvpnAnnounced, p.EvpnAnnounced...)
	u.EvpnWithdrawn = append(u.EvpnWithdrawn, p.EvpnWithdrawn...)
	u.LsNodes = append(u.LsNodes, p.LsNodes...)
	u.LsNodesWithdrawn = append(u.LsNodesWithdrawn, p.LsNodesWithdrawn...)
	u.LsLinks = append(u.LsLinks, p.LsLinks...)
	u.LsLinksWithdrawn = append(u.LsLinksWithdrawn, p.LsLinksWithdrawn...)
	u.LsPrefixes = append(u.LsPrefixes, p.LsPrefixes...)
	u.LsPrefixesWithdrawn = append(u.LsPrefixesWithdrawn, p.LsPrefixesWithdrawn...)
	if p.RawReach != nil {
		u.RawReach = p.RawReach
	}
	if p.RawUnreach != nil {
		u.RawUnreach = p.RawUnreach
	}
	if p.Attrs.NextHop != "" {
		u.Attrs.NextHop = p.Attrs.NextHop
	}
	for _, f := range p.Flags {
		u.flag(f)
	}
}

// dropReannounced removes from the withdrawn lists every route the same
// UPDATE also announces. RFC 4271 4.3: such an UPDATE is treated "as though
// the WITHDRAWN ROUTES do not contain the address prefix". Kept, the pair
// would reach the archive as two rows with one sequence number, and nothing
// after this could tell which of them came last.
func (u *Update) dropReannounced() {
	u.Withdrawn = without(u.Withdrawn, u.Announced, func(a, b Prefix) bool { return a == b })
	u.VpnWithdrawn = without(u.VpnWithdrawn, u.VpnAnnounced, func(a, b VpnPrefix) bool {
		return a.Prefix == b.Prefix && a.PathID == b.PathID && a.RD == b.RD
	})
	u.EvpnWithdrawn = without(u.EvpnWithdrawn, u.EvpnAnnounced, sameEvpnRoute)
	u.LsNodesWithdrawn = without(u.LsNodesWithdrawn, u.LsNodes, func(a, b LsNodeNLRI) bool {
		return a.Protocol == b.Protocol && a.Identifier == b.Identifier &&
			sameLsNode(a.Local, b.Local) && sameTLVs(a.Unknown, b.Unknown)
	})
	u.LsLinksWithdrawn = without(u.LsLinksWithdrawn, u.LsLinks, func(a, b LsLinkNLRI) bool {
		return a.Protocol == b.Protocol && a.Identifier == b.Identifier &&
			sameLsNode(a.Local, b.Local) && sameLsNode(a.Remote, b.Remote) &&
			a.LocalIfAddr == b.LocalIfAddr && a.RemoteIfAddr == b.RemoteIfAddr &&
			a.LinkLocalID == b.LinkLocalID && a.LinkRemoteID == b.LinkRemoteID &&
			sameTLVs(a.Unknown, b.Unknown)
	})
	u.LsPrefixesWithdrawn = without(u.LsPrefixesWithdrawn, u.LsPrefixes, func(a, b LsPrefixNLRI) bool {
		return a.Protocol == b.Protocol && a.Identifier == b.Identifier &&
			sameLsNode(a.Local, b.Local) && a.Prefix == b.Prefix &&
			a.OSPFRouteType == b.OSPFRouteType && sameTLVs(a.Unknown, b.Unknown)
	})
}

// without returns withdrawn less every entry same matches in announced. Both
// lists are bounded by one BGP message and are almost never both present.
func without[T any](withdrawn, announced []T, same func(a, b T) bool) []T {
	if len(withdrawn) == 0 || len(announced) == 0 {
		return withdrawn
	}
	return slices.DeleteFunc(withdrawn, func(w T) bool {
		return slices.ContainsFunc(announced, func(a T) bool { return same(w, a) })
	})
}

// sameEvpnRoute compares two EVPN routes on the fields RFC 7432 7 and RFC
// 9136 3.1 make part of the route key. The Ethernet Segment Identifier is one
// only in types 1 and 4: in a MAC/IP or IP prefix route it is an attribute,
// and a host that moves to another segment is the same route readvertised.
func sameEvpnRoute(a, b EvpnRoute) bool {
	if (a.RouteType == 1 || a.RouteType == 4) && a.ESI != b.ESI {
		return false
	}
	return a.RouteType == b.RouteType && a.RD == b.RD && a.PathID == b.PathID &&
		a.MAC == b.MAC && a.IP == b.IP && a.OriginatingIP == b.OriginatingIP &&
		a.Prefix == b.Prefix && a.EthernetTag == b.EthernetTag && bytes.Equal(a.Raw, b.Raw)
}

func sameLsNode(a, b LsNodeDescriptor) bool {
	return a.ASN == b.ASN && a.BGPLSID == b.BGPLSID && a.Area == b.Area && bytes.Equal(a.RouterID, b.RouterID)
}

func sameTLVs(a, b map[uint16][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || !bytes.Equal(v, w) {
			return false
		}
	}
	return true
}
