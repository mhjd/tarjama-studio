package studio

import (
	"context"
	"os"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Upgrade a synthetic pre-dubbing schema; never connects to the public database.
func TestDubbingMigrationPreservesExistingProjectsAndExports(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := "test_" + id()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(ctx, "DROP SCHEMA "+name+" CASCADE")
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(ctx, `CREATE TABLE schema_migrations(name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	entries, err := schema.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range entries {
		if f.Name() >= "007" {
			break
		}
		raw, e := schema.ReadFile("migrations/" + f.Name())
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec(ctx, string(raw)); e != nil {
			t.Fatal(f.Name(), e)
		}
		if _, e = db.Exec(ctx, `INSERT INTO schema_migrations(name) VALUES($1)`, f.Name()); e != nil {
			t.Fatal(e)
		}
	}
	store := &Store{db}
	owner, p := fixture(t, store)
	if _, err = db.Exec(ctx, `INSERT INTO jobs(id,project_id,owner_id,kind,source_version,generation,input,state) VALUES($1,$2,$3,'export_fr_low',1,1,'{}','succeeded')`, id(), p.ID, owner); err != nil {
		t.Fatal(err)
	}
	before, err := store.Get(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = store.Migrate(ctx); err != nil {
			t.Fatal("migration", i, err)
		}
	}
	after, err := store.Get(ctx, owner, p.ID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("project changed", err)
	}
	var count int
	var state string
	if err = db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&count); err != nil || count != len(entries) {
		t.Fatal("migration count", count, err)
	}
	if err = db.QueryRow(ctx, `SELECT state FROM jobs WHERE project_id=$1 AND kind='export_fr_low'`, p.ID).Scan(&state); err != nil || state != "succeeded" {
		t.Fatal("export changed", state, err)
	}
	if err = store.Ready(ctx); err != nil {
		t.Fatal("database not ready", err)
	}
}

func TestReadinessRejectsMissingLatestDubbingMigration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if err := s.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, `DELETE FROM schema_migrations WHERE name='028_dubbing_private_assembly_foundation.sql'`); err != nil {
		t.Fatal(err)
	}
	if err := s.Ready(ctx); err == nil {
		t.Fatal("ready despite missing latest migration")
	}
	if _, err := s.DB.Exec(ctx, `INSERT INTO schema_migrations(name) VALUES('028_dubbing_private_assembly_foundation.sql')`); err != nil {
		t.Fatal(err)
	}
	if err := s.Ready(ctx); err != nil {
		t.Fatal("readiness not restored", err)
	}
}
