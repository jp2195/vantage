package query

import (
	"strings"
	"testing"
)

// TestUnicastStateViewColumns pins the columns of route_unicast_state that
// readers outside this repository select: flowsvc's RIB feed
// (deploy/clickhouse/feeds/rib_vantage.sql there) names its flows' prefixes
// and origin ASes from them. Renaming or retyping one breaks that feed, which
// then keeps its last table and says so only in system.view_refreshes. Adding
// columns is fine.
func TestUnicastStateViewColumns(t *testing.T) {
	ctx := t.Context()
	q := requireQuery(t, ctx)
	rows, err := q.conn.Query(ctx, "SELECT name, type FROM system.columns WHERE database = ? AND table = 'route_unicast_state'", q.db)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			t.Fatal(err)
		}
		got[name] = typ
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"collector_id": "LowCardinality(String)",
		"router_ip":    "IPv6",
		"peer_rd":      "LowCardinality(String)",
		"rib":          "Enum8(",
		"prefix":       "String",
		"path_id":      "UInt32",
		"seq":          "UInt64",
		"as_path":      "Array(UInt32)",
		"communities":  "Array(UInt32)",
		"is_live":      "UInt8",
		"last_beat":    "DateTime64(3",
	} {
		if typ := got[name]; !strings.HasPrefix(typ, want) {
			t.Errorf("%s is %q, want %s", name, typ, want)
		}
	}
	if !strings.Contains(got["rib"], "'loc_rib'") {
		t.Errorf("rib is %q, want it to have 'loc_rib'", got["rib"])
	}
}
