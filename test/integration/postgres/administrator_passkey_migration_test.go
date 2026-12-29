//go:build integration

package postgres_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/codename-dev/codename/internal/testkit"
)

func TestAdministratorPasskeyMigration(t *testing.T) {
	ctx, dsn := testkit.Postgres(t)
	admin := connect(t, ctx, dsn)
	dsns := provision(t, ctx, admin, dsn)
	root, err := filepath.Abs("../../..")
	require(t, err)
	version := migrationVersion(t, root, "_administrator_passkeys.sql")
	env := migrationEnv(t, dsns["migrator"], "codename_migrator")
	migrate := func(action string, target int64) {
		t.Helper()
		run(t, ctx, os.Getenv("CN_TEST_GOOSE"), "-env", env, "-dir", filepath.Join(root, "db/migrations"),
			"-table", "codename_migrations.goose_db_version", action, strconv.FormatInt(target, 10))
	}
	migrate("up-to", version-1)
	runSQLFixture(t, ctx, admin, dsns, "seed.sql")
	execute(t, ctx, admin, `
INSERT INTO codename.human_sessions (id, user_id, session_mac, credential_generation, trust_generation,
    authenticated_at, recent_mfa_at, last_seen_at, expires_at)
SELECT gen_random_uuid(), id, decode(repeat('ab',32),'hex'), 1, 1, now(), now(), now(), now()+interval '1 hour'
FROM codename.users WHERE account_name='bob';
INSERT INTO codename.mfa_challenges (id, installation_id, user_id, purpose, challenge_mac, expires_at,
    credential_generation, trust_generation)
SELECT gen_random_uuid(), installation_id, id, 'login', decode(repeat('cd',32),'hex'), now()+interval '2 minutes', 1, 1
FROM codename.users WHERE account_name='bob';`)
	migrate("up-to", version)
	var preserved bool
	require(t, admin.QueryRow(ctx, `SELECT s.revoked_at IS NULL AND s.management_generation=i.management_generation
        AND c.management_generation=i.management_generation AND c.expires_at > now()
        FROM codename.human_sessions s, codename.installations i, codename.mfa_challenges c`).Scan(&preserved))
	if !preserved {
		t.Fatal("upgrade invalidated sessions on an unchanged installation")
	}

	execute(t, ctx, admin, `
UPDATE codename.installations SET management_origin='https://admin.example.test:7443';
UPDATE codename.installations SET management_origin='https://admin.example.test';
INSERT INTO codename.human_sessions (id, user_id, session_mac, credential_generation, trust_generation,
    authenticated_at, recent_mfa_at, last_seen_at, expires_at, management_generation)
SELECT gen_random_uuid(), u.id, decode(repeat(CASE WHEN u.account_name='alice' THEN 'ef' ELSE 'aa' END,32),'hex'),
    1, 1, now(), now(), now(), now()+interval '1 hour', i.management_generation
FROM codename.users u JOIN codename.installations i ON i.id=u.installation_id;
INSERT INTO codename.administrator_passkeys (id,user_id,label,credential_hash,credential,
    management_generation,trust_generation,credential_generation)
SELECT gen_random_uuid(),u.id,'Test',decode(repeat('ba',32),'hex'),decode('ab','hex'),i.management_generation,1,1
FROM codename.users u JOIN codename.installations i ON i.id=u.installation_id WHERE u.account_name='alice';
INSERT INTO codename.step_up_challenges (id, session_id, operation_id, request_digest, challenge_expires_at, webauthn_session)
SELECT gen_random_uuid(), id, 'bound-intent', decode(repeat('dc',32),'hex'), now()+interval '2 minutes', decode('ab','hex')
FROM codename.human_sessions WHERE session_mac=decode(repeat('aa',32),'hex');`)
	migrate("down-to", version-1)
	var revoked, live int
	require(t, admin.QueryRow(ctx, `SELECT count(*) FILTER (WHERE revoked_at IS NOT NULL),
        count(*) FILTER (WHERE revoked_at IS NULL AND session_mac=decode(repeat('aa',32),'hex'))
        FROM codename.human_sessions`).Scan(&revoked, &live))
	if revoked != 2 || live != 1 {
		t.Fatal("downgrade left a stale session live or ended an unrelated one")
	}
	var safe bool
	require(t, admin.QueryRow(ctx, `SELECT (SELECT expires_at <= now() FROM codename.mfa_challenges)
        AND (SELECT challenge_expires_at <= now() FROM codename.step_up_challenges)
        AND to_regclass('codename.administrator_passkeys') IS NULL
        AND NOT EXISTS (SELECT FROM pg_policy WHERE polname='passkey_rollback')`).Scan(&safe))
	if !safe {
		t.Fatal("downgrade left live evidence or a temporary migration policy")
	}
	migrate("up-to", version)
	require(t, admin.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM codename.administrator_passkeys)
        AND NOT EXISTS (SELECT FROM codename.human_sessions WHERE revoked_at IS NULL
            AND session_mac<>decode(repeat('aa',32),'hex'))`).Scan(&safe))
	if !safe {
		t.Fatal("upgrading a second time restored old credentials")
	}
}
