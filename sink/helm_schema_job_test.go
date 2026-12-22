package sink

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jp2195/vantage/chtest"
)

// TestSchemaJobMovesEveryDatabaseToTheCurrentVersion runs the schema step of
// the chart's Job, as rendered and in the Job's own image, against each
// database it can meet: a new one, one the version 2 schema.sql created, and
// one already current. Each must end at the current version with the views of
// a fresh schema.
//
// The migration tests apply one file to a database of the version before it.
// This is about the order the Job applies them all in: schema.sql before the
// migrations fails on an older database, because ClickHouse resolves the
// query of a CREATE VIEW IF NOT EXISTS against the tables that are there.
func TestSchemaJobMovesEveryDatabaseToTheCurrentVersion(t *testing.T) {
	const db = "vantage_sink_schema_job_test"
	ctx := t.Context()
	conn := chtest.Require(t, ctx, db)
	image, script := renderJobStep(t, ctx, "# BEGIN schema", "# END schema")

	// The files name the `vantage` database outright, so the step gets copies
	// that name this one.
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil { // the Job's user is not this one
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join("..", "deploy", "helm", "vantage", "files", "schema", "*.sql"))
	if err != nil || len(files) < 2 {
		t.Fatalf("the chart's schema files: %v, %v", files, err)
	}
	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		sql := strings.Join(chtest.SchemaStatements(string(body), db), ";\n") + ";\n"
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(f)), []byte(sql), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	exec := func(sql string) {
		t.Helper()
		if err := conn.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	tables := func() (names []string) {
		t.Helper()
		if err := conn.QueryRow(ctx, "SELECT arraySort(groupArray(name)) FROM system.tables WHERE database = ? AND name NOT LIKE 'test_%'", db).Scan(&names); err != nil {
			t.Fatal(err)
		}
		return names
	}
	want := tables()

	v2, err := os.ReadFile(filepath.Join("testdata", "schema-v2.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		start []string // nil keeps the database the case before left
	}{
		{"new", []string{}},
		{"current", nil},
		{"version 2", chtest.SchemaStatements(string(v2), db)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.start != nil {
				exec("DROP DATABASE " + db + " SYNC")
				exec("CREATE DATABASE " + db)
				for _, sql := range tc.start {
					exec(sql)
				}
			}
			out := runJobStep(t, ctx, image, script, db, dir+":/schema:ro")
			if got := strings.Contains(out, "migrating from schema version"); got != (tc.name == "version 2") {
				t.Errorf("the step migrated first: %v\n%s", got, out)
			}
			var version uint32
			if err := conn.QueryRow(ctx, "SELECT max(version) FROM "+db+".schema_version").Scan(&version); err != nil {
				t.Fatal(err)
			}
			if version != ExpectedSchemaVersion {
				t.Errorf("the database is at version %d, want %d", version, ExpectedSchemaVersion)
			}
			if got := tables(); !slices.Equal(got, want) {
				t.Errorf("tables %v, want %v", got, want)
			}
		})
	}
}
