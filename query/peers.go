package query

import (
	"context"
	"fmt"
	"time"
)

// peersSQL selects peer_state (see peerStateCTE) at
// (collector, router, peer, rib) granularity and left-joins dump_map -- the
// per-family dump progress built from eor_events and the three route tables
// -- to decide DumpStates. It also joins peer_up (see peerUpCTE) to decide
// whether the route count reaches the output at all.
//
// dump_families is the family universe: every family this (router, peer,
// rib, session) has any evidence for at all, from a marker in eor_events or
// from a route row in route_unicast, route_vpn or route_evpn. A family with
// no evidence in any of the four is ABSENT from the resulting map rather
// than present as "unknown" -- there is no dump to be part-way through, so
// there is nothing to report. api/openapi.yaml's dump_states schema is the
// contract this shape answers to ("A family appears once its session has
// carried any route or end-of-RIB marker for it").
//
// KNOWN GAP -- BGP-LS. dump_families' first branch filters eor_current down
// to family != 'ls' before the family-universe union runs, so 'ls' still
// never appears in a Peer.DumpStates map -- the same answer this statement
// has always given, and it disagrees with api/openapi.yaml's dump_states
// schema: "A family appears once its session has carried any route or
// end-of-RIB marker for it."
//
// The filter is deliberate, not a leftover. eor_current merges eor_events'
// six families with link-state End-of-RIB markers filed as family 'ls' (see
// eorCTE's and lsEorCTE's own doc comments), so admitting that family here
// costs nothing to wire up -- but dump_families has no OTHER branch that can
// see link-state activity, the way route_unicast, route_vpn and route_evpn
// let the other three families read "dumping" before their own marker
// arrives. Removing the filter would let a peer report 'ls: complete' the
// moment its End-of-RIB lands, yet never once report 'ls: dumping' before
// that -- a family that can only ever be "complete" or absent, not the
// three-state contract dump_states documents for every other family. That
// is a worse answer than the current gap, not a better one.
//
// TRIGGER: dump_families gains a branch that can report link-state rows in
// progress, the way the three route branches already do for their own
// families -- only then does removing this filter make 'ls' answer the same
// question the other four already do, rather than a narrower one wearing
// their shape.
//
// route_evpn contributes the literal 'evpn' because it has no family column
// at all: an EVPN table holds exactly one family, so the column would be a
// constant on every row (see deploy/clickhouse/schema.sql). eor_events'
// own EVPN markers already spell it 'evpn' (see subjects' AFI/SAFI table,
// which sink shares), so the literal and the marker meet on the same key.
// Every branch CASTs family to String so the UNION ALL has one key type and
// the Map this feeds is Map(String, String) rather than a
// LowCardinality-keyed variant whose scan behavior would depend on the
// driver.
//
// is_marker is 1 on the eor_events branch and 0 on the three route
// branches, and dump_families collapses it with max(), not count(): the
// question is "did a marker arrive for this family", never "how many
// arrived". eor_events is a plain MergeTree with NO deduplication (see its
// own schema.sql comment on why that is the right engine for it), so a
// JetStream redelivery leaves a second, permanent marker row for the same
// (router, peer, rib, session, family). max() over a 0/1 flag is a boolean
// OR: it lands on the same answer whether the table holds one marker or
// five. A count() here -- in the very table split out of route_unicast to
// stop queries counting collection artifacts as facts about the network --
// would be this project's most recurring defect reintroduced at the one
// place built to end it.
//
// dump_families' branches each carry the same (router, rib) predicate
// peer_state is filtered by below, spliced in at %[2]s, so a request for one
// router reads one router's routes. Those four insertion points are pure
// narrowing: the join to peer_state decides what is returned, so removing one
// changes how much is read and nothing about the answer. No test on a result
// can catch that; TestPeersStatementBindsEveryPlaceholder counts them instead.
//
// dump_map is the second aggregation level: one row per (collector, router,
// peer, rib, session) whose states column is already the Map(String, String)
// Peer's own field scans into. It is built here rather than zipped from two
// parallel arrays in Go because the map IS the answer -- an intermediate
// pair of arrays would be a shape only the scan loop understood, and a
// caller reading Peers' own SELECT list could not see what it produced.
//
// DumpStates is not simply "the families with markers": a peer's current
// session can carry a complete marker from earlier in the session and
// then go down, and a peer that is down is not "still dumping" no matter
// what its route rows say. dumpStatesExpr (see its own doc
// comment for why it is a shared const rather than inlined here) checks
// peer_state.state FIRST, before any family logic, for exactly that reason,
// and reports an empty map for a down peer. See
// TestPeersReportsDumpStateForADownPeerWithACompleteDump, which exists
// because a query that consults family state before peer_state reports
// dump progress for a peer that is not connected.
//
// Both LEFT JOIN reads inside dumpStatesExpr are coalesced --
// peer_state.state's and dump_map.states' -- though only the first of the
// two can actually go null: ClickHouse cannot put a Map inside a Nullable,
// so dump_map.states is Map(String, String) whatever join_use_nulls is set
// to. See dumpStatesExpr's own doc comment for what was measured and why
// the guard is there anyway. An unmatched row yields 'unspecified' and the
// empty map respectively, which are the right answers for a peer whose
// session carried no route and no marker for any family.
//
// Every CTE here carries collector_id through its own GROUP BY and joins
// to peer_state on it, for the reason peerStateCTE's doc comment gives:
// session identity is (collector, router), so a dump_families family and a
// dump_map entry each belong to the collector that observed them. Threading it through the aggregations rather than only
// through the final join is what keeps that true -- a dump_map keyed on
// (router, peer, rib, session) alone would merge two collectors' family
// evidence into one map before any join could tell them apart.
//
// Peer.Routes is dump_map.routes: how many unicast routes this (router, peer,
// rib)'s current session is advertising. It is counted in dump_families'
// unicast branch, on the same pass that finds which families have routes, and
// stays unicast-only because Peer.Routes is documented as a unicast count.
//
// That branch reads route_unicast_current FINAL, the one route table read in
// this package that does. The count needs exactly one row per route, the
// newest, and ReplacingMergeTree(seq) on this table's key is that definition:
// FINAL gives it whether or not the background merge has run, so a
// redelivered envelope counts once (see
// TestRouteCountsAreCorrectWithUnmergedDuplicatesPresent) and a withdrawn
// route counts zero. Resolving it in the query instead, with argMax grouped
// by route, holds every route of the fleet in memory at once: 1.6 GiB for a
// million routes, on a call the UI polls, against under 100 MiB for FINAL,
// which merges rows already in key order. See docs/measurements.md, "Peers
// cost".
//
// A peer that is down reports no routes, though the rows it advertised are
// still in the table under this same session: servedGate, on peer_up rather
// than peer_state, decides that, for the reason routesSQL and vpnRoutesSQL
// gate on it (see peerUpCTE). peer_up is INNER-joined because it always
// matches: it and peer_state are both derived from the same peer_current rows
// through the same cur, at different granularities.
//
// Every branch reads its collector and router's current session only
// (inCurrentSession), a prefix of each current table's primary key, so
// sessions that ended and were not purged cost nothing.
//
// dump_families' first branch reads eor_current, not eor_events: eor_current
// has no TTL, so a session's dump-completion markers stay resolvable here
// after eor_events' own retention window would have expired them. It reads
// from a nested `family != 'ls'` scan of eor_current, not eor_current
// directly, so this branch's own KNOWN GAP paragraph (above) stays true
// regardless of what %[2]s renders to.
const peersSQL = "WITH " + peerStateCTE + peerUpCTE + `,
dump_families AS (
    SELECT collector_id, router_ip, peer_ip, peer_rd, rib, session_id, peer_session, fam,
           max(is_marker) AS marked,
           sum(is_live)   AS live
    FROM (
        SELECT collector_id, router_ip, peer_ip, peer_rd, rib, session_id, peer_session,
               CAST(family AS String) AS fam, 1 AS is_marker, 0 AS is_live
        FROM (SELECT * FROM %[1]s.eor_current WHERE family != 'ls') eor_no_ls
        WHERE ` + inCurrentSession + `%[2]s
        UNION ALL
        SELECT collector_id, router_ip, peer_ip, peer_rd, rib, session_id, peer_session,
               CAST(family AS String) AS fam, 0 AS is_marker, toUInt64(is_withdraw = 0) AS is_live
        FROM %[1]s.route_unicast_current FINAL
        WHERE ` + inCurrentSession + `%[2]s
        UNION ALL
        SELECT collector_id, router_ip, peer_ip, peer_rd, rib, session_id, peer_session,
               CAST(family AS String) AS fam, 0 AS is_marker, 0 AS is_live
        FROM %[1]s.route_vpn_current
        WHERE ` + inCurrentSession + `%[2]s
        UNION ALL
        SELECT collector_id, router_ip, peer_ip, peer_rd, rib, session_id, peer_session,
               'evpn' AS fam, 0 AS is_marker, 0 AS is_live
        FROM %[1]s.route_evpn_current
        WHERE ` + inCurrentSession + `%[2]s
    )
    GROUP BY collector_id, router_ip, peer_ip, peer_rd, rib, session_id, peer_session, fam
),
dump_map AS (
    SELECT collector_id, router_ip, peer_ip, peer_rd, rib, session_id, peer_session,
           mapFromArrays(
               groupArray(fam),
               groupArray(if(marked = 1, 'complete', 'dumping'))
           )         AS states,
           sum(live) AS routes
    FROM dump_families
    GROUP BY collector_id, router_ip, peer_ip, peer_rd, rib, session_id, peer_session
)
SELECT
    peer_state.router_ip    AS router_ip,
    peer_state.peer_ip      AS peer_ip,
    peer_state.peer_rd      AS peer_rd,
    peer_state.collector_id AS collector_id,
    peer_state.rib          AS rib,
    peer_state.sid          AS session_id,
    peer_state.state        AS state,
    peer_state.asn          AS peer_asn,
    ` + dumpStatesExpr + ` AS dump_states,
    if(` + servedGate + `, coalesce(dump_map.routes, 0), 0) AS routes,
    peer_state.hold_time        AS hold_time,
    peer_state.hold_time_seen   AS hold_time_seen,
    peer_state.mp_families      AS mp_families,
    peer_state.addpath_families AS addpath_families,
    peer_state.sys_descr        AS sys_descr,
    peer_state.up_since         AS up_since,
    peer_state.up_seen          AS up_seen
FROM peer_state
INNER JOIN peer_up
    ON peer_up.collector_id = peer_state.collector_id
   AND peer_up.router_ip = peer_state.router_ip
   AND peer_up.peer_ip   = peer_state.peer_ip
   AND peer_up.peer_rd   = peer_state.peer_rd
   AND peer_up.sid       = peer_state.sid
LEFT JOIN dump_map
    ON dump_map.collector_id = peer_state.collector_id
   AND dump_map.router_ip = peer_state.router_ip
   AND dump_map.peer_ip = peer_state.peer_ip
   AND dump_map.peer_rd = peer_state.peer_rd
   AND dump_map.rib = peer_state.rib
   AND dump_map.session_id = peer_state.sid
   AND dump_map.peer_session = peer_up.peer_session
%[3]s
ORDER BY peer_state.router_ip, peer_state.peer_ip, peer_state.peer_rd, peer_state.rib,
         peer_state.collector_id`

// peersStatement renders peersSQL for one PeerFilter and returns it with the
// values its placeholders bind, in the order the driver binds them.
//
// It is split out of Peers so a test can hold it to the invariant this whole
// builder exists for: one `?`, one value. That test is not the best guard on
// this statement -- it is the ONLY one, because both layers that would
// ordinarily catch a dropped insertion point are disabled by the shape of
// this particular statement:
//
//   - clickhouse-go raises when a statement has MORE placeholders than
//     arguments, but a SURPLUS argument is silently discarded. Its
//     bindPositional (v2.48.0) checks only for too few.
//   - fmt normally reports a surplus argument as %!(EXTRA ...), but it
//     suppresses that check for any format string that uses indexed verbs.
//     peersSQL uses %[1]s through %[3]s throughout, so it is exempt.
//     Verified directly: fmt.Sprintf("x %[1]s y %[3]s", "db", "unused",
//     "outer") returns "x db y outer" with no EXTRA, while the same surplus
//     against a non-indexed "x %s" returns "x db%!(EXTRA string=surplus)".
//
// So deleting one %[2]s from peersSQL while leaving its entry in the list
// below would run, with every later value bound one place early: an address
// where a rib is expected. TestPeersStatementBindsEveryPlaceholder fails
// first.
//
// Two optional predicates, five insertion points, two renderings: the columns
// are qualified differently in the branches and in the final SELECT. An unset
// field renders to nothing, which is what makes "every router" an absent
// predicate rather than a comparison against a sentinel -- see eqAddr's own
// doc comment for what that costs when it is not.
//
// Router before rib in every rendering, because that is the order the
// builder emits them in and therefore the order the driver binds them; the
// two are the same three-line function precisely so they cannot disagree.
func peersStatement(db string, pf PeerFilter) (string, []any) {
	render := func(routerCol, ribCol string) *filters {
		var f filters
		f.eqAddr(routerCol, pf.Router)
		f.eqNonEmpty(ribCol, pf.RIB)
		return &f
	}
	tbl := render("router_ip", "rib")
	// The final WHERE, the only one of the five that decides what Peers
	// returns rather than how much of the archive it reads.
	outer := render("peer_state.router_ip", "peer_state.rib")

	sql := fmt.Sprintf(peersSQL, db, tbl.where(), outer.clause())

	// The driver binds placeholders strictly left to right, so args follows
	// the order the predicates appear in the finished statement. Naming each
	// insertion point rather than multiplying a count makes a sixth one an
	// edit that has to be made in two places; the test named above fails when
	// the second is forgotten.
	var args []any
	for _, f := range []*filters{
		tbl,   // dump_families: eor_current
		tbl,   // dump_families: route_unicast_current
		tbl,   // dump_families: route_vpn_current
		tbl,   // dump_families: route_evpn_current
		outer, // the final WHERE
	} {
		args = append(args, f.values()...)
	}
	return sql, args
}

// Peers reports one row per (collector, router, peer, rib), as of each
// (collector, router)'s current BMP session (see peerStateCTE's doc comment
// for what "current" means, and Peer.Collector for why the collector is
// part of the key): the state that session ended in, not whether the peer
// was ever down during it, and how far along each address family's initial
// table dump is (see Peer.DumpStates).
//
// f's two fields are the ?router= and ?rib= api/openapi.yaml documents on
// /v1/peers, and both are optional: a zero Router reports every router, an
// empty RIB every rib. Narrowing by rib does not change the grain of the
// answer -- one row per (collector, router, peer, rib) either way -- it
// drops the rows for the other ribs, which is what a caller asking "what
// does loc_rib look like" wants and what a caller asking "how many peers
// are there" must not do. An RIB that is not one of the enum's members is
// refused with ErrBadFilter before any statement runs (see checkRIB).
func (q *Q) Peers(ctx context.Context, f PeerFilter) ([]Peer, error) {
	if err := checkRIB(f.RIB); err != nil {
		return nil, err
	}
	sql, args := peersStatement(q.db, f)
	rows, err := q.conn.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query peers: %w", err)
	}
	defer rows.Close()

	var out []Peer
	for rows.Next() {
		var p Peer
		// routes is UInt64 (what sum() returns) -- clickhouse-go's UInt64 column scans only into
		// *uint64, with no narrowing case for *int (see routers.go's own
		// up/down scan for the same rule applied to countIf). Peer.Routes
		// stays a plain int, the natural Go type for a route count, by
		// scanning through this local and narrowing here instead of at
		// every caller of Peers.
		var routes uint64
		// holdSeen scans the UInt8 column and narrows to the bool the type
		// exposes: a caller asking "was an OPEN observed" should not have to
		// know the column is a number, and `!= 0` written at every call site
		// is how that column's meaning would eventually get read as a count.
		var holdSeen uint8
		// upSince and upSeen are scanned together and only the pair is
		// meaningful: ClickHouse returns the zero instant for a session with
		// no up at all, and handing that to a caller as a time would report
		// every never-up session as having come up in 1970. The Peer field
		// stays unset in that case, so `IsZero` answers "no up was observed"
		// rather than "came up at the epoch".
		var upSince time.Time
		var upSeen uint8
		if err := rows.Scan(
			&p.RouterIP, &p.PeerIP, &p.PeerRD, &p.Collector, &p.RIB, &p.SessionID,
			&p.State, &p.ASN, &p.DumpStates, &routes,
			&p.HoldTime, &holdSeen, &p.MPFamilies, &p.AddPathFamilies, &p.SysDescr,
			&upSince, &upSeen,
		); err != nil {
			return nil, fmt.Errorf("scan peer: %w", err)
		}
		p.Routes = int(routes)
		p.HoldTimeSeen = holdSeen != 0
		if upSeen != 0 {
			p.UpSince = upSince
		}
		// Non-nil, always. An empty ClickHouse Array scans into a nil slice,
		// and nil and []string{} are the same thing to %+v and different
		// things to reflect.DeepEqual -- which is how this surfaced: the CLI's
		// direct-vs-API parity test reported "peers disagree" above two
		// printed structs that were character-for-character identical.
		//
		// []string{} is also the honest value: the answer is "this session
		// negotiated no families of that kind", which is an empty list rather
		// than an absent one, and it is what the JSON path already produces.
		if p.MPFamilies == nil {
			p.MPFamilies = []string{}
		}
		if p.AddPathFamilies == nil {
			p.AddPathFamilies = []string{}
		}
		// router_ip and peer_ip are IPv6-typed and clickhouse-go's scan
		// never unmaps an IPv4-mapped address -- see unmapAll's own doc
		// comment.
		unmapAll(&p.RouterIP, &p.PeerIP)
		out = append(out, p)
	}
	return out, rows.Err()
}

// inCurrentSession keeps a scan of a current table to each collector and
// router's current session. It names the first three columns of every current
// table's primary key, so ClickHouse skips the superseded sessions the writer
// has not pruned yet instead of reading them for the join to discard.
const inCurrentSession = "(collector_id, router_ip, session_id) IN (SELECT collector_id, router_ip, sid FROM cur)"
