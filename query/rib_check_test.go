package query

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"
)

// TestEveryRIBEntryPointRejectsAnUnknownRIB holds every function that puts a
// caller's rib into a statement to checkRIB, and needs no server to do it.
//
// The Q has no connection at all, so an entry point that skips the check
// reaches for the database and panics; the recover below turns that into a
// failure naming the entry point. An entry point that checks something else
// first and fails on that instead is caught by the message check: the error
// must be checkRIB's own, not merely some ErrBadFilter. That is why the
// filters carry nothing but the rib (and, for the walks, the router and peer
// they refuse to start without): checkRIB runs first everywhere, so nothing
// else in an otherwise empty filter gets the chance to answer.
//
// TestRoutesRejectsARibThatIsNotAnEnumMember and its history counterpart ask
// the same question of a live server with a matching row in place; this test
// is the one that covers every entry point and runs in `make check`.
func TestEveryRIBEntryPointRejectsAnUnknownRIB(t *testing.T) {
	const bad = "in_pre_but_misspelled"
	ctx := context.Background()
	q := &Q{db: "vantage"}
	router := netip.MustParseAddr("192.0.2.1")
	peer := netip.MustParseAddr("192.0.2.2")

	calls := map[string]func() error{
		"Routes": func() error { _, err := q.Routes(ctx, RouteFilter{RIB: bad}); return err },
		"CountRoutes": func() error {
			_, err := q.CountRoutes(ctx, RouteFilter{RIB: bad})
			return err
		},
		"TopologyUnicast": func() error {
			_, err := q.TopologyUnicast(ctx, RouteFilter{RIB: bad})
			return err
		},
		"VPNRoutes": func() error { _, err := q.VPNRoutes(ctx, VPNRouteFilter{RIB: bad}); return err },
		"CountVPNRoutes": func() error {
			_, err := q.CountVPNRoutes(ctx, VPNRouteFilter{RIB: bad})
			return err
		},
		"TopologyVPN": func() error {
			_, err := q.TopologyVPN(ctx, VPNRouteFilter{RIB: bad})
			return err
		},
		"EVPNRoutes": func() error { _, err := q.EVPNRoutes(ctx, EVPNRouteFilter{RIB: bad}); return err },
		"CountEVPNRoutes": func() error {
			_, err := q.CountEVPNRoutes(ctx, EVPNRouteFilter{RIB: bad})
			return err
		},
		"TopologyEVPN": func() error {
			_, err := q.TopologyEVPN(ctx, EVPNRouteFilter{RIB: bad})
			return err
		},
		"RouteHistory": func() error {
			_, err := q.RouteHistory(ctx, HistoryFilter{RIB: bad})
			return err
		},
		"PeerEventsPage": func() error {
			_, _, err := q.PeerEventsPage(ctx, PeerEventFilter{RIB: bad})
			return err
		},
		"FleetEvents": func() error {
			_, err := q.FleetEvents(ctx, FleetEventFilter{RIB: bad})
			return err
		},
		"CountFleetEvents": func() error {
			_, err := q.CountFleetEvents(ctx, FleetEventFilter{RIB: bad})
			return err
		},
		"Peers": func() error { _, err := q.Peers(ctx, PeerFilter{RIB: bad}); return err },
		"RIBStart": func() error {
			_, err := q.RIBStart(ctx, RIBScope{Router: router, Peer: peer, RIB: bad}, defaultFixtureCollector)
			return err
		},
		"RIBPageUnicast": func() error {
			_, _, err := q.RIBPageUnicast(ctx, RIBScope{Router: router, Peer: peer, RIB: bad}, nil, 10)
			return err
		},
		"RIBPageVPN": func() error {
			_, _, err := q.RIBPageVPN(ctx, RIBScope{Router: router, Peer: peer, RIB: bad}, nil, 10)
			return err
		},
		"RIBPageEVPN": func() error {
			_, _, err := q.RIBPageEVPN(ctx, RIBScope{Router: router, Peer: peer, RIB: bad}, nil, 10)
			return err
		},
		"LSNodes": func() error { _, err := q.LSNodes(ctx, LSNodeFilter{RIB: bad}); return err },
		"CountLSNodes": func() error {
			_, err := q.CountLSNodes(ctx, LSNodeFilter{RIB: bad})
			return err
		},
		"LSNodesPage": func() error {
			_, _, err := q.LSNodesPage(ctx, LSNodeFilter{Router: router, Peer: peer, RIB: bad})
			return err
		},
		"LSPrefixes": func() error {
			_, err := q.LSPrefixes(ctx, LSPrefixFilter{RIB: bad})
			return err
		},
		"CountLSPrefixes": func() error {
			_, err := q.CountLSPrefixes(ctx, LSPrefixFilter{RIB: bad})
			return err
		},
		"LSPrefixesPage": func() error {
			_, _, err := q.LSPrefixesPage(ctx, LSPrefixFilter{Router: router, Peer: peer, RIB: bad})
			return err
		},
		"LSLinks": func() error { _, err := q.LSLinks(ctx, LSLinkFilter{RIB: bad}); return err },
		"CountLSLinks": func() error {
			_, err := q.CountLSLinks(ctx, LSLinkFilter{RIB: bad})
			return err
		},
		"LSLinksPage": func() error {
			_, _, err := q.LSLinksPage(ctx, LSLinkFilter{Router: router, Peer: peer, RIB: bad})
			return err
		},
	}

	want := fmt.Sprintf("rib %q is not one of", bad)
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			err := func() (err error) {
				defer func() {
					if r := recover(); r != nil {
						err = fmt.Errorf("reached for the database instead of refusing the rib: %v", r)
					}
				}()
				return call()
			}()
			if !errors.Is(err, ErrBadFilter) || !strings.Contains(err.Error(), want) {
				t.Errorf("%s with rib %q: error = %v, want checkRIB's ErrBadFilter (%q)",
					name, bad, err, want)
			}
		})
	}
}

// TestCheckRIBAcceptsEveryMemberAndTheEmptyRIB is the other half: the check
// must not refuse a rib the column holds, nor the empty rib that means "not
// asked for".
func TestCheckRIBAcceptsEveryMemberAndTheEmptyRIB(t *testing.T) {
	for _, rib := range append(RIBNames(), "") {
		if err := checkRIB(rib); err != nil {
			t.Errorf("checkRIB(%q) = %v, want nil", rib, err)
		}
	}
}
