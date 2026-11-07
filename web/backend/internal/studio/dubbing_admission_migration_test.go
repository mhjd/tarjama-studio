package studio

import (
	"context"
	"net/url"
	"os"
	"testing"
)

func TestAdmissionMigrationsOnPrivateCopy(t *testing.T) {
	if os.Getenv("TARJAMA_MIGRATION_COPY_TEST") != "loopback-qualification" {
		t.Skip("explicit disposable DB required")
	}
	dsn, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil || dsn.Path != "/qualification" || (dsn.Hostname() != "127.0.0.1" && dsn.Hostname() != "localhost") {
		t.Fatal("refusing non-qualification database")
	}
	entries, err := schema.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"019_dubbing_memory_retries.sql", "020_dubbing_memory_wait.sql", "021_dubbing_capacity_wait.sql"}
	pos := 0
	for _, f := range entries {
		if pos < len(want) && f.Name() == want[pos] {
			pos++
		}
	}
	if pos != len(want) {
		t.Fatal("migration order invalid")
	}
	s := testStore(t)
	ctx := context.Background()
	var db string
	if err = s.DB.QueryRow(ctx, `SELECT current_database()`).Scan(&db); err != nil || db != "qualification" {
		t.Fatal("wrong DB")
	}
	var n int
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE name=ANY($1)`, want).Scan(&n); err != nil || n != 3 {
		t.Fatal("migrations missing", err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal("second migration", err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE name=ANY($1)`, want).Scan(&n); err != nil || n != 3 {
		t.Fatal("replay changed migrations", err)
	}
}
