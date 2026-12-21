package sink

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jp2195/vantage/chtest"
)

// migrationTestDB is this test's own database. The test drops a table and
// rewinds schema_version, which no other test may see.
const migrationTestDB = "vantage_sink_migration_test"

// TestMigration001MatchesAFreshSchema moves a version 1 database to version 2
// with 001-collector-beats.sql and requires the result to be what schema.sql
// creates fresh: the same collector_beats columns, types and defaults, the
// same engine and sort key, and schema_version 2. It then applies the file a
// second time and requires nothing to change, because the Helm schema Job
// applies every migration on every upgrade.
//
// A fresh database and a migrated one reporting the same version while
// holding different shapes is the failure schema_version exists to prevent,
// and neither TestExpectedSchemaVersion nor the Helm mirror test looks at the
// migration's DDL at all.
func TestMigration001MatchesAFreshSchema(t *testing.T) {
	ctx := t.Context()
	conn := chtest.Require(t, ctx, migrationTestDB)

	type shape struct{ columns, engine string }
	read := func() shape {
		t.Helper()
		var s shape
		if err := conn.QueryRow(ctx, `
			SELECT arrayStringConcat(groupArray(concat(name, ' ', type, ' ', default_kind, ' ', default_expression)), ', ')
			FROM (SELECT name, type, default_kind, default_expression FROM system.columns
			      WHERE database = ? AND table = 'collector_beats' ORDER BY position)`,
			migrationTestDB).Scan(&s.columns); err != nil {
			t.Fatalf("read columns: %v", err)
		}
		if err := conn.QueryRow(ctx,
			"SELECT engine_full FROM system.tables WHERE database = ? AND name = 'collector_beats'",
			migrationTestDB).Scan(&s.engine); err != nil {
			t.Fatalf("read engine: %v", err)
		}
		return s
	}
	version := func() (max uint32, rows uint64) {
		t.Helper()
		if err := conn.QueryRow(ctx, "SELECT max(version), count() FROM "+migrationTestDB+".schema_version").
			Scan(&max, &rows); err != nil {
			t.Fatalf("read schema_version: %v", err)
		}
		return max, rows
	}

	fresh := read()
	if fresh.columns == "" {
		t.Fatal("schema.sql created no collector_beats; this test compares nothing")
	}

	// Back to version 1: the table gone and the version rewound -- exactly what
	// a database the version 1 schema.sql created holds.
	for _, stmt := range []string{
		"DROP TABLE " + migrationTestDB + ".collector_beats",
		"TRUNCATE TABLE " + migrationTestDB + ".schema_version",
		"INSERT INTO " + migrationTestDB + ".schema_version (version) VALUES (1)",
	} {
		if err := conn.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	body, err := os.ReadFile(filepath.Join("..", "deploy", "clickhouse", "migrations", "001-collector-beats.sql"))
	if err != nil {
		t.Fatal(err)
	}
	apply := func() {
		t.Helper()
		for _, stmt := range chtest.SchemaStatements(string(body), migrationTestDB) {
			if err := conn.Exec(ctx, stmt); err != nil {
				t.Fatalf("apply migration: %v", err)
			}
		}
	}

	apply()
	if got := read(); got != fresh {
		t.Errorf("migrated collector_beats differs from a fresh one:\nmigrated: %+v\nfresh:    %+v", got, fresh)
	}
	if v, n := version(); v != 2 || n != 2 {
		t.Errorf("after one application: max(version) = %d over %d rows, want 2 over 2 (1, then 2)", v, n)
	}

	apply()
	if v, n := version(); v != 2 || n != 2 {
		t.Errorf("after a second application: max(version) = %d over %d rows, want 2 over 2 -- "+
			"the version INSERT must be conditional", v, n)
	}
}

// TestMigration002MatchesAFreshSchema applies 002-route-identity.sql to a
// version 2 database (testdata/schema-v2.sql, the schema.sql of that version)
// holding a row, and requires every table to end up with the columns, engine
// and keys of a fresh one, the row to survive, and a second application to
// change nothing. It then writes through the materialized views, whose column
// list is fixed when a view is created: a view the migration left alone would
// drop the new columns on their way to the current tables.
func TestMigration002MatchesAFreshSchema(t *testing.T) {
	const db = "vantage_sink_migration2_test"
	ctx := t.Context()
	conn := chtest.Require(t, ctx, db)

	apply := func(path string) {
		t.Helper()
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, stmt := range chtest.SchemaStatements(string(body), db) {
			if err := conn.Exec(ctx, stmt); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
		}
	}
	shape := func() []string {
		t.Helper()
		var out []string
		for _, sql := range []string{
			`SELECT concat(table, ' ', toString(position), ' ', name, ' ', type, ' ', default_kind, ' ', default_expression)
			 FROM system.columns WHERE database = ? AND table NOT LIKE '%\\_mv' ORDER BY table, position`,
			`SELECT concat(name, ' ', engine_full, ' PRIMARY ', primary_key, ' SORT ', sorting_key, ' ', as_select)
			 FROM system.tables WHERE database = ? AND name NOT LIKE 'test_%' ORDER BY name`,
		} {
			var part []string
			if err := conn.QueryRow(ctx, "SELECT groupArray(*) FROM ("+sql+")", db).Scan(&part); err != nil {
				t.Fatal(err)
			}
			out = append(out, part...)
		}
		return out
	}
	diff := func(got, want []string) string {
		var b strings.Builder
		for _, l := range got {
			if !slices.Contains(want, l) {
				b.WriteString("\n  migrated: " + l)
			}
		}
		for _, l := range want {
			if !slices.Contains(got, l) {
				b.WriteString("\n  fresh:    " + l)
			}
		}
		return b.String()
	}
	scalar := func(sql string) string {
		t.Helper()
		var s string
		if err := conn.QueryRow(ctx, "SELECT toString(("+strings.ReplaceAll(sql, "vantage.", db+".")+"))").Scan(&s); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return s
	}

	fresh := shape()
	if err := conn.Exec(ctx, "DROP DATABASE "+db+" SYNC"); err != nil {
		t.Fatal(err)
	}
	if err := conn.Exec(ctx, "CREATE DATABASE "+db); err != nil {
		t.Fatal(err)
	}
	apply(filepath.Join("testdata", "schema-v2.sql"))
	if v := scalar("SELECT max(version) FROM vantage.schema_version"); v != "2" {
		t.Fatalf("testdata/schema-v2.sql is version %s", v)
	}
	old := shape()
	if diff(old, fresh) == "" {
		t.Fatal("version 2 already has the shape of a fresh schema; this test compares nothing")
	}
	insert := func(columns, values string) {
		t.Helper()
		if err := conn.Exec(ctx, "INSERT INTO "+db+".route_evpn (router_ip, peer_ip, ts_router, ts_collector, mac"+columns+
			") VALUES ('192.0.2.1', '192.0.2.2', now64(6), now64(6), '00:00:5e:00:53:01'"+values+")"); err != nil {
			t.Fatal(err)
		}
	}
	insert("", "")

	migration := filepath.Join("..", "deploy", "clickhouse", "migrations", "002-route-identity.sql")
	for _, pass := range []string{"first", "second"} {
		apply(migration)
		if d := diff(shape(), fresh); d != "" {
			t.Errorf("after the %s application the schema differs from a fresh one:%s", pass, d)
		}
		if v := scalar("SELECT groupArray(version) FROM (SELECT version FROM vantage.schema_version ORDER BY version)"); v != "[2,3]" {
			t.Errorf("after the %s application schema_version holds %s, want [2,3]", pass, v)
		}
	}
	insert(", peer_rd, peer_session, nlri_hash", ", '65000:1', 2, 7")
	for _, table := range []string{"route_evpn", "route_evpn_current"} {
		if got := scalar("SELECT arraySort(groupArray((peer_rd, peer_session, nlri_hash))) FROM vantage." + table); got != "[('',0,0),('65000:1',2,7)]" {
			t.Errorf("%s holds %s", table, got)
		}
	}
}
