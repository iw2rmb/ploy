package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/iw2rmb/ploy/internal/domain/types"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRunMigrationsTernStates(t *testing.T) {
	dsn := os.Getenv("PLOY_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PLOY_TEST_DB_DSN not set; skipping migration test")
	}
	ctx := context.Background()

	tests := []struct {
		name    string
		setup   func(t *testing.T, ctx context.Context, pool *pgxpool.Pool)
		wantErr error
		assert  func(t *testing.T, ctx context.Context, pool *pgxpool.Pool)
	}{
		{
			name:  "fresh empty database applies full Tern chain and is idempotent",
			setup: resetPloySchema,
			assert: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
				assertTernVersion(t, ctx, pool, TargetSchemaVersion)
				assertTableAbsent(t, ctx, pool, "schema_version")
				assertColumnAbsent(t, ctx, pool, "specs", "updated_by")
				assertColumnAbsent(t, ctx, pool, "specs", "archived_at")
				assertTableAbsent(t, ctx, pool, "specs_named_source_sha_name_idx")
				assertConstraintAbsent(t, ctx, pool, "bootstrap_tokens", "bootstrap_tokens_node_id_fkey")

				if err := RunMigrations(ctx, pool); err != nil {
					t.Fatalf("RunMigrations second run: %v", err)
				}
				assertTernVersion(t, ctx, pool, TargetSchemaVersion)
			},
		},
		{
			name:  "known current legacy database is baselined then cleaned up",
			setup: setupKnownCurrentLegacySchema,
			assert: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
				assertTernVersion(t, ctx, pool, TargetSchemaVersion)
				assertTableAbsent(t, ctx, pool, "schema_version")
				assertColumnAbsent(t, ctx, pool, "api_tokens", "cluster_id")
				assertColumnAbsent(t, ctx, pool, "bootstrap_tokens", "cluster_id")
				assertColumnAbsent(t, ctx, pool, "mig_repos", "target_ref")
				assertColumnAbsent(t, ctx, pool, "specs", "updated_by")
				assertColumnAbsent(t, ctx, pool, "specs", "archived_at")
				assertTableAbsent(t, ctx, pool, "specs_named_source_sha_name_idx")
				assertConstraintAbsent(t, ctx, pool, "bootstrap_tokens", "bootstrap_tokens_node_id_fkey")
				assertNoObsoleteNodeUpdaterRows(t, ctx, pool)
			},
		},
		{
			name:  "version 4 database with stale bootstrap token node foreign key is repaired",
			setup: setupTernVersion4WithStaleBootstrapTokenFK,
			assert: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
				assertTernVersion(t, ctx, pool, TargetSchemaVersion)
				assertConstraintAbsent(t, ctx, pool, "bootstrap_tokens", "bootstrap_tokens_node_id_fkey")
			},
		},
		{
			name: "version 11 preserves existing drains without assigning cleanup ownership",
			setup: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
				setupTernSchemaVersion(t, ctx, pool, 11)
				if _, err := pool.Exec(ctx, `INSERT INTO ploy.nodes (id, name, ip_address, drained, drain_revision)
VALUES ('legacy-drained', 'legacy-drained', '127.0.0.11', true, 17),
       ('legacy-enabled', 'legacy-enabled', '127.0.0.12', false, 18)`); err != nil {
					t.Fatal(err)
				}
			},
			assert: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
				assertTernVersion(t, ctx, pool, TargetSchemaVersion)
				var preserved bool
				if err := pool.QueryRow(ctx, `SELECT COUNT(*) = 2 AND bool_and(drain_owner IS NULL)
AND bool_and(CASE id WHEN 'legacy-drained' THEN drained AND drain_revision = 17
                    ELSE NOT drained AND drain_revision = 18 END) FROM ploy.nodes`).Scan(&preserved); err != nil {
					t.Fatal(err)
				}
				if !preserved {
					t.Fatal("migration changed legacy drain state or assigned cleanup ownership")
				}
			},
		},
		{
			name: "version 12 preserves API tokens and queued jobs",
			setup: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
				setupTernSchemaVersion(t, ctx, pool, 12)
				seedLegacyRun(t, ctx, pool)
				if _, err := pool.Exec(ctx, `INSERT INTO ploy.api_tokens(token_hash,token_id,role)
VALUES ('existing-hash','existing-id','worker')`); err != nil {
					t.Fatal(err)
				}
			},
			assert: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
				var preserved bool
				if err := pool.QueryRow(ctx, `SELECT job_id IS NULL AND role='worker'
FROM ploy.api_tokens WHERE token_id='existing-id'`).Scan(&preserved); err != nil || !preserved {
					t.Fatalf("existing token preserved = %t, %v", preserved, err)
				}
				db := &PgStore{pool: pool, Queries: New(pool)}
				run, err := db.GetRun(ctx, "run")
				if err != nil || run.BuildDir != "." {
					t.Fatalf("legacy build_dir=%q err=%v", run.BuildDir, err)
				}
				node := createTestNode(t, ctx, db)
				job, err := db.ClaimJob(ctx, node.ID)
				if err != nil || job.Name != "queued-before-upgrade" {
					t.Fatalf("claim pre-upgrade job: %q, %v", job.Name, err)
				}
			},
		},
		{
			name: "version 13 preserves unattributed SBOM packages",
			setup: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
				setupTernSchemaVersion(t, ctx, pool, 13)
				seedLegacyRun(t, ctx, pool)
				if _, err := pool.Exec(ctx, `INSERT INTO ploy.sboms(job_id,repo_id,lib,ver) VALUES('legacy-job','repo','g:existing','1')`); err != nil {
					t.Fatal(err)
				}
			},
			assert: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
				var count int
				if err := pool.QueryRow(ctx, `SELECT count(*) FROM ploy.sboms WHERE lib='g:existing' AND ver='1' AND module_id IS NULL`).Scan(&count); err != nil || count != 1 {
					t.Fatalf("preserved legacy count=%d, err=%v", count, err)
				}
			},
		},
		{
			name:    "unsupported existing database fails clearly",
			setup:   setupUnsupportedExistingSchema,
			wantErr: ErrUnsupportedSchema,
			assert: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
				assertTernVersion(t, ctx, pool, 0)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := newIsolatedMigrationTestStore(t, ctx, dsn)

			tt.setup(t, ctx, st.Pool())
			err := RunMigrations(ctx, st.Pool())
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("RunMigrations error = %v, want %v", err, tt.wantErr)
				}
			} else if err != nil {
				t.Fatalf("RunMigrations: %v", err)
			}
			tt.assert(t, ctx, st.Pool())
		})
	}
}

// These rows use only columns present before migration 15.
func seedLegacyRun(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(ctx, `
INSERT INTO ploy.specs(id,spec) VALUES('spec','{}');
INSERT INTO ploy.migs(id,name,spec_id) VALUES('mig','migration','spec');
INSERT INTO ploy.repos(id,url) VALUES('repo','https://github.com/test/migration');
INSERT INTO ploy.mig_repos(id,mig_id,repo_id,base_ref) VALUES('membership','mig','repo','main');
INSERT INTO ploy.waves(id,mig_id,spec_id) VALUES('wave','mig','spec');
INSERT INTO ploy.runs(id,wave_id,mig_id,spec_id,repo_id,repo_base_ref,status) VALUES('run','wave','mig','spec','repo','main','Running');
INSERT INTO ploy.jobs(id,run_id,repo_id,repo_base_ref,attempt,status,job_type,name)
VALUES('legacy-job','run','repo','main',1,'Queued','mig','queued-before-upgrade');`)
	if err != nil {
		t.Fatal(err)
	}
}

func setupTernVersion4WithStaleBootstrapTokenFK(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	setupTernSchemaVersion(t, ctx, pool, 4)
	if _, err := pool.Exec(ctx, `
ALTER TABLE ploy.bootstrap_tokens
  ADD CONSTRAINT bootstrap_tokens_node_id_fkey
  FOREIGN KEY (node_id) REFERENCES ploy.nodes(id) ON DELETE CASCADE
`); err != nil {
		t.Fatalf("restore bootstrap token node foreign key: %v", err)
	}
	assertTernVersion(t, ctx, pool, 4)
}

func setupTernSchemaVersion(t *testing.T, ctx context.Context, pool *pgxpool.Pool, version int32) {
	t.Helper()
	resetPloySchema(t, ctx, pool)
	if _, err := pool.Exec(ctx, `CREATE SCHEMA ploy`); err != nil {
		t.Fatal(err)
	}
	acquired, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire migration connection: %v", err)
	}
	defer acquired.Release()
	migrator, err := newTernMigrator(ctx, acquired.Conn())
	if err != nil {
		t.Fatalf("new Tern migrator: %v", err)
	}
	if err := migrator.MigrateTo(ctx, version); err != nil {
		t.Fatalf("create Tern version %d: %v", version, err)
	}
}

func newIsolatedMigrationTestStore(t *testing.T, ctx context.Context, baseDSN string) Store {
	t.Helper()

	adminPool, err := pgxpool.New(ctx, baseDSN)
	if err != nil {
		t.Fatalf("connect admin database: %v", err)
	}

	dbName := fmt.Sprintf("ploy_migration_%d_%d", os.Getpid(), time.Now().UnixNano())
	dbIdent := pgx.Identifier{dbName}.Sanitize()
	if _, err := adminPool.Exec(ctx, `CREATE DATABASE `+dbIdent); err != nil {
		adminPool.Close()
		t.Skipf("create isolated migration database: %v", err)
	}

	cfg, err := pgxpool.ParseConfig(baseDSN)
	if err != nil {
		adminPool.Close()
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.ConnConfig.Database = dbName
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = make(map[string]string)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "ploy, public"

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		_, _ = adminPool.Exec(ctx, `DROP DATABASE IF EXISTS `+dbIdent+` WITH (FORCE)`)
		adminPool.Close()
		t.Fatalf("connect isolated database: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		_, _ = adminPool.Exec(ctx, `DROP DATABASE IF EXISTS `+dbIdent+` WITH (FORCE)`)
		adminPool.Close()
		t.Fatalf("ping isolated database: %v", err)
	}
	st := &PgStore{pool: pool, Queries: New(pool)}

	t.Cleanup(func() {
		st.Close()
		if _, err := adminPool.Exec(ctx, `DROP DATABASE IF EXISTS `+dbIdent+` WITH (FORCE)`); err != nil {
			t.Fatalf("drop isolated migration database %s: %v", dbName, err)
		}
		adminPool.Close()
	})

	return st
}

func resetPloySchema(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(ctx, `DROP SCHEMA IF EXISTS ploy CASCADE`); err != nil {
		t.Fatalf("drop ploy schema: %v", err)
	}
}

func setupKnownCurrentLegacySchema(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	setupTernSchemaVersion(t, ctx, pool, 1)

	nodeID := types.NodeID(types.NewNodeKey())
	if _, err := pool.Exec(ctx, `
INSERT INTO ploy.nodes (id, name, ip_address, concurrency)
VALUES ($1, $2, $3, 1)
`, nodeID.String(), nodeNameForTest(nodeID), nodeAddrForTest(nodeID)); err != nil {
		t.Fatalf("insert node fixture: %v", err)
	}

	setupStatements := []struct {
		name string
		sql  string
		args []any
	}{
		{name: "remove tern state", sql: `DROP TABLE ploy.tern_schema_version`},
		{name: "create legacy version table", sql: `CREATE TABLE ploy.schema_version (version BIGINT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL)`},
		{name: "insert legacy current version", sql: `INSERT INTO ploy.schema_version (version, applied_at) VALUES ($1, now())`, args: []any{legacyCurrentSchemaVersion}},
		{name: "restore api token cluster column", sql: `ALTER TABLE ploy.api_tokens ADD COLUMN cluster_id TEXT`},
		{name: "restore bootstrap token cluster column", sql: `ALTER TABLE ploy.bootstrap_tokens ADD COLUMN cluster_id TEXT`},
		{name: "restore bootstrap token node foreign key", sql: `ALTER TABLE ploy.bootstrap_tokens ADD CONSTRAINT bootstrap_tokens_node_id_fkey FOREIGN KEY (node_id) REFERENCES ploy.nodes(id) ON DELETE CASCADE`},
		{name: "restore target ref column", sql: `ALTER TABLE ploy.mig_repos ADD COLUMN target_ref TEXT`},
		{name: "drop diagnostics constraint", sql: `ALTER TABLE ploy.node_diagnostics DROP CONSTRAINT IF EXISTS node_diagnostics_component_check`},
		{name: "allow old diagnostics component", sql: `ALTER TABLE ploy.node_diagnostics ADD CONSTRAINT node_diagnostics_component_check CHECK (component IN ('node', 'node-updater'))`},
		{name: "drop logs constraint", sql: `ALTER TABLE ploy.node_daemon_logs DROP CONSTRAINT IF EXISTS node_daemon_logs_component_check`},
		{name: "allow old logs component", sql: `ALTER TABLE ploy.node_daemon_logs ADD CONSTRAINT node_daemon_logs_component_check CHECK (component IN ('node', 'node-updater'))`},
		{name: "insert obsolete diagnostic", sql: `INSERT INTO ploy.node_diagnostics (node_id, component, status, details) VALUES ($1, 'node-updater', 'ok', '{}'::jsonb)`, args: []any{nodeID.String()}},
		{name: "insert obsolete daemon log", sql: `INSERT INTO ploy.node_daemon_logs (node_id, component, stream, message) VALUES ($1, 'node-updater', 'system', 'old updater row')`, args: []any{nodeID.String()}},
	}
	for _, stmt := range setupStatements {
		if _, err := pool.Exec(ctx, stmt.sql, stmt.args...); err != nil {
			t.Fatalf("%s: %v", stmt.name, err)
		}
	}
}

func setupUnsupportedExistingSchema(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	resetPloySchema(t, ctx, pool)
	if _, err := pool.Exec(ctx, `
CREATE SCHEMA ploy;
CREATE TABLE ploy.nodes (id TEXT PRIMARY KEY);
`); err != nil {
		t.Fatalf("create unsupported schema fixture: %v", err)
	}
}

func assertTernVersion(t *testing.T, ctx context.Context, pool *pgxpool.Pool, want int32) {
	t.Helper()
	got, err := CurrentSchemaVersion(ctx, pool)
	if err != nil {
		t.Fatalf("CurrentSchemaVersion: %v", err)
	}
	if got != want {
		t.Fatalf("CurrentSchemaVersion = %d, want %d", got, want)
	}
}

func assertTableAbsent(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table string) {
	t.Helper()
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('ploy.' || $1) IS NOT NULL`, table).Scan(&exists); err != nil {
		t.Fatalf("check table %s: %v", table, err)
	}
	if exists {
		t.Fatalf("table ploy.%s exists, want absent", table)
	}
}

func assertColumnAbsent(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table, column string) {
	t.Helper()
	var exists bool
	err := pool.QueryRow(ctx, `
SELECT EXISTS (
  SELECT 1
  FROM information_schema.columns
  WHERE table_schema = 'ploy' AND table_name = $1 AND column_name = $2
)
`, table, column).Scan(&exists)
	if err != nil {
		t.Fatalf("check column %s.%s: %v", table, column, err)
	}
	if exists {
		t.Fatalf("column ploy.%s.%s exists, want absent", table, column)
	}
}

func assertConstraintAbsent(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table, constraint string) {
	t.Helper()
	var exists bool
	err := pool.QueryRow(ctx, `
SELECT EXISTS (
  SELECT 1
  FROM information_schema.table_constraints
  WHERE table_schema = 'ploy' AND table_name = $1 AND constraint_name = $2
)
`, table, constraint).Scan(&exists)
	if err != nil {
		t.Fatalf("check constraint %s.%s: %v", table, constraint, err)
	}
	if exists {
		t.Fatalf("constraint ploy.%s.%s exists, want absent", table, constraint)
	}
}

func assertNoObsoleteNodeUpdaterRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var diagCount, logCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ploy.node_diagnostics WHERE component = 'node-updater'`).Scan(&diagCount); err != nil {
		t.Fatalf("count obsolete diagnostics: %v", err)
	}
	if diagCount != 0 {
		t.Fatalf("obsolete diagnostics count = %d, want 0", diagCount)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ploy.node_daemon_logs WHERE component = 'node-updater'`).Scan(&logCount); err != nil {
		t.Fatalf("count obsolete daemon logs: %v", err)
	}
	if logCount != 0 {
		t.Fatalf("obsolete daemon logs count = %d, want 0", logCount)
	}

	var nodeID string
	if err := pool.QueryRow(ctx, `SELECT id FROM ploy.nodes LIMIT 1`).Scan(&nodeID); err != nil {
		t.Fatalf("select node fixture: %v", err)
	}
	_, err := pool.Exec(ctx, `
INSERT INTO ploy.node_diagnostics (node_id, component, status, details)
VALUES ($1, 'node-updater', 'ok', '{}'::jsonb)
`, nodeID)
	if err == nil {
		t.Fatal("expected node_diagnostics node-updater insert to fail")
	}
}
