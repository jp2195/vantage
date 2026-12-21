package sink

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/jp2195/netkit/secret"

	"github.com/jp2195/vantage/chtest"
)

// A reader connects with a login that can write and with one that may not even
// change a setting, reads with both, and writes with neither.
func TestReaderNeverWrites(t *testing.T) {
	ctx := t.Context()
	admin := requireClickHouse(t, ctx)
	defer admin.Close()
	for _, stmt := range []string{
		"CREATE USER OR REPLACE vantage_test_reader IDENTIFIED BY 'reader' SETTINGS readonly = 1",
		"GRANT SELECT, INSERT, dictGet ON " + admin.db + ".* TO vantage_test_reader",
	} {
		if err := admin.conn.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	defer admin.conn.Exec(ctx, "DROP USER IF EXISTS vantage_test_reader")

	dsn := chtest.DSN(admin.db)
	lim := ReadLimits{Time: 30 * time.Second, Memory: 1 << 30, Concurrent: 3}
	for name, tc := range map[string]struct {
		dsn    string
		memory uint64
	}{
		"a login that can write":  {dsn, 1 << 30},
		"a login with readonly=1": {strings.Replace(dsn, "vantage:vantage@", "vantage_test_reader:reader@", 1), 0},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := NewClickHouseReader(ctx, secret.NewClickHouseDSN(tc.dsn), lim)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			var memory uint64
			if err := c.conn.QueryRow(ctx, "SELECT toUInt64(getSetting('max_memory_usage'))").Scan(&memory); err != nil {
				t.Fatal(err)
			}
			if memory != tc.memory {
				t.Errorf("max_memory_usage is %d, want %d", memory, tc.memory)
			}
			err = c.conn.Exec(ctx, "INSERT INTO "+c.db+".schema_version (version) VALUES (1)")
			var ex *clickhouse.Exception
			if !errors.As(err, &ex) || ex.Code != 164 { // READONLY
				t.Errorf("an INSERT answered %v, want ClickHouse's READONLY error", err)
			}
		})
	}
}
