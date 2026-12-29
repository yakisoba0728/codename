//go:build integration

package postgres_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/codename-dev/codename/internal/testkit"
)

func TestOIDCMigration(t *testing.T) {
	ctx, dsn := testkit.Postgres(t)
	admin := connect(t, ctx, dsn)
	dsns := provision(t, ctx, admin, dsn)
	root, err := filepath.Abs("../../..")
	require(t, err)
	version := migrationVersion(t, root, "_oidc_login.sql")
	env := migrationEnv(t, dsns["migrator"], "codename_migrator")
	change := func(action string, target int64) {
		t.Helper()
		run(t, ctx, os.Getenv("CN_TEST_GOOSE"), "-env", env, "-dir", filepath.Join(root, "db/migrations"),
			"-table", "codename_migrations.goose_db_version", action, strconv.FormatInt(target, 10))
	}
	change("up-to", version-1)
	runSQLFixture(t, ctx, admin, dsns, "seed.sql")
	execute(t, ctx, admin, `
INSERT INTO codename.human_sessions (id,user_id,session_mac,credential_generation,trust_generation,authenticated_at,recent_mfa_at,last_seen_at,expires_at)
SELECT gen_random_uuid(),id,decode(repeat('ab',32),'hex'),1,1,now(),now(),now(),now()+interval '1 hour'
FROM codename.users WHERE account_name='bob';
INSERT INTO codename.mfa_challenges (id,installation_id,user_id,purpose,challenge_mac,expires_at,credential_generation,trust_generation)
SELECT gen_random_uuid(),installation_id,id,'login',decode(repeat('cd',32),'hex'),now()+interval '2 minutes',1,1
FROM codename.users WHERE account_name='bob';`)
	change("up-to", version)
	check := func(query string) {
		t.Helper()
		var ok bool
		require(t, admin.QueryRow(ctx, query).Scan(&ok))
		if !ok {
			t.Fatal("OIDC migration failed to preserve authentication boundaries")
		}
	}
	check(`SELECT EXISTS (SELECT FROM codename.human_sessions s, codename.installations i
 WHERE s.session_mac=decode(repeat('ab',32),'hex') AND s.revoked_at IS NULL AND i.login_generation=s.login_generation)
 AND NOT EXISTS (SELECT FROM codename.oidc_settings)
 AND (SELECT count(*)=4 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='codename' AND c.relname IN ('oidc_settings','oidc_links','oidc_pending','oidc_emergency_notices')
 AND c.relrowsecurity AND c.relforcerowsecurity)`)
	execute(t, ctx, admin, `UPDATE codename.installations SET login_generation=1;
UPDATE codename.installations SET login_generation=1;`)
	check(`SELECT login_generation=3 FROM codename.installations`)
	change("down-to", version-1)
	check(`SELECT NOT EXISTS (SELECT FROM codename.human_sessions WHERE revoked_at IS NULL)
 AND NOT EXISTS (SELECT FROM codename.mfa_challenges WHERE expires_at>now())
 AND to_regclass('codename.oidc_settings') IS NULL
 AND NOT EXISTS (SELECT FROM pg_policy WHERE polname='oidc_rollback')`)
	change("up-to", version)
	check(`SELECT NOT EXISTS (SELECT FROM codename.human_sessions WHERE revoked_at IS NULL)
 AND NOT EXISTS (SELECT FROM codename.oidc_links)`)
}
