package query

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// The schema's route state views (route_unicast_state and its siblings) say
// which routes a router holds now to readers that do not go through this
// package: the Grafana dashboards, and anything else that reads the archive
// with SQL. This package says the same to the API, the CLI and the UI. This
// test holds the two to one answer, over fixtures that hold flapped peers,
// superseded sessions, lost views, two collectors, withdrawals and routes
// whose attributes changed.
func TestRouteStateViewsAgreeWithTheAPI(t *testing.T) {
	ctx := t.Context()
	q := requireQuery(t, ctx)
	insertRouteFixture(t, ctx, q)
	insertFlappedPeerFixture(t, ctx, q)
	insertTwoCollectorFixture(t, ctx, q)
	insertDuplicateRouteFixture(t, ctx, q)
	insertPostPolicyRouteFixture(t, ctx, q)
	insertRepathedFixture(t, ctx, q)
	insertViewLostFixture(t, ctx, q)
	insertServingFixture(t, ctx, q)
	insertVPNRouteFixture(t, ctx, q)
	insertEVPNRouteFixture(t, ctx, q)
	insertEVPNFilterFixture(t, ctx, q)

	row := func(collector string, router, peer netip.Addr, peerRD, rib string, nextHop netip.Addr, path []uint32, rest ...any) string {
		hop := ""
		if nextHop.IsValid() {
			hop = nextHop.Unmap().String()
		}
		out := fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s", collector, router.Unmap(), peer.Unmap(), peerRD, rib, hop,
			strings.Trim(fmt.Sprint(path), "[]"))
		for _, v := range rest {
			out += fmt.Sprintf("|%v", v)
		}
		return out
	}

	var unicast, vpn, evpn []string
	// Routes answers for one prefix, so this is its statement with no filter.
	rows, err := q.conn.Query(ctx, fmt.Sprintf(routesSQL+routesOrder, q.db, "", ""))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	routes, err := scanRoutes(rows)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range routes {
		unicast = append(unicast, row(r.Collector, r.RouterIP, r.PeerIP, r.PeerRD, r.RIB, r.NextHop, r.ASPath,
			r.Family, r.Prefix, r.PathID))
	}
	// VPNRoutes and EVPNRoutes refuse to be asked for everything.
	var vpnRoutes []VPNRoute
	var evpnRoutes []EVPNRoute
	for _, router := range routersHolding(t, q, "route_vpn_current", "route_evpn_current") {
		v, err := q.VPNRoutes(ctx, VPNRouteFilter{Router: router})
		if err != nil {
			t.Fatal(err)
		}
		vpnRoutes = append(vpnRoutes, v...)
		e, err := q.EVPNRoutes(ctx, EVPNRouteFilter{Router: router})
		if err != nil {
			t.Fatal(err)
		}
		evpnRoutes = append(evpnRoutes, e...)
	}
	for _, r := range vpnRoutes {
		vpn = append(vpn, row(r.Collector, r.RouterIP, r.PeerIP, r.PeerRD, r.RIB, r.NextHop, r.ASPath,
			r.Family, r.RD, r.Prefix, r.PathID))
	}
	for _, r := range evpnRoutes {
		evpn = append(evpn, row(r.Collector, r.RouterIP, r.PeerIP, r.PeerRD, r.RIB, r.NextHop, r.ASPath,
			r.RouteType, r.RD, r.Prefix, r.MAC, r.IP, r.EthernetTag, r.ESI, r.PathID))
	}

	for _, tc := range []struct {
		view, columns string
		api           []string
	}{
		{"route_unicast_state", "toString(family), prefix, toString(path_id)", unicast},
		{"route_vpn_state", "toString(family), rd, prefix, toString(path_id)", vpn},
		{"route_evpn_state", "toString(route_type), rd, prefix, mac, ip, toString(ethernet_tag), esi, toString(path_id)", evpn},
	} {
		t.Run(tc.view, func(t *testing.T) {
			rows, err := q.conn.Query(ctx, fmt.Sprintf(`
				SELECT arrayStringConcat([toString(collector_id),
				           replaceOne(IPv6NumToString(router_ip), '::ffff:', ''),
				           replaceOne(IPv6NumToString(peer_ip), '::ffff:', ''),
				           toString(peer_rd), toString(rib),
				           replaceOne(next_hop, '::ffff:', ''),
				           arrayStringConcat(arrayMap(a -> toString(a), as_path), ' '), %s], '|')
				FROM %s.%s WHERE is_live`, tc.columns, q.db, tc.view))
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var view []string
			for rows.Next() {
				var s string
				if err := rows.Scan(&s); err != nil {
					t.Fatal(err)
				}
				view = append(view, s)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if len(tc.api) == 0 {
				t.Fatal("the API serves no route of this family, so there is nothing to compare")
			}
			slices.Sort(view)
			slices.Sort(tc.api)
			for _, s := range tc.api {
				if _, ok := slices.BinarySearch(view, s); !ok {
					t.Errorf("the API serves %s and the view does not hold it live", s)
				}
			}
			for _, s := range view {
				if _, ok := slices.BinarySearch(tc.api, s); !ok {
					t.Errorf("the view holds %s live and the API does not serve it", s)
				}
			}
			if len(view) != len(tc.api) {
				t.Errorf("the view holds %d live rows and the API serves %d routes", len(view), len(tc.api))
			}
		})
	}
}

// routersHolding lists every router with a row in any of the given tables.
func routersHolding(t *testing.T, q *Q, tables ...string) []netip.Addr {
	t.Helper()
	arms := make([]string, len(tables))
	for i, table := range tables {
		arms[i] = "SELECT router_ip FROM " + q.db + "." + table
	}
	rows, err := q.conn.Query(t.Context(), "SELECT DISTINCT router_ip FROM ("+strings.Join(arms, " UNION ALL ")+")")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []netip.Addr
	for rows.Next() {
		var a netip.Addr
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		out = append(out, a.Unmap())
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
