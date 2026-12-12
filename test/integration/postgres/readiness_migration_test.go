//go:build integration

package postgres_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/codename-dev/codename/internal/testkit"
)

// The migrator must discard obsolete readiness samples from every organization
// when crossing the signed-report boundary in either direction.
func TestSignedReadinessMigrationWithEvidence(t *testing.T) {
	ctx, dsn := testkit.Postgres(t)
	admin := connect(t, ctx, dsn)
	root, err := filepath.Abs("../../..")
	require(t, err)
	dsns := provision(t, ctx, admin, dsn)
	version := migrationVersion(t, root, "_rollout_signed_readiness.sql")
	env := migrationEnv(t, dsns["migrator"], "codename_migrator")
	migrate := func(action string, to int64) {
		t.Helper()
		run(t, ctx, os.Getenv("CN_TEST_GOOSE"), "-env", env, "-dir", filepath.Join(root, "db/migrations"),
			"-table", "codename_migrations.goose_db_version", action, strconv.FormatInt(to, 10))
	}
	checkRows := func(want int) {
		t.Helper()
		var count int
		require(t, admin.QueryRow(ctx, "SELECT count(*) FROM codename.rollout_workload_evidence").Scan(&count))
		if count != want {
			t.Fatalf("readiness evidence count = %d, want %d", count, want)
		}
	}
	migrate("up-to", version-1)
	runSQLFixture(t, ctx, admin, dsns, "seed.sql")
	execute(t, ctx, admin, `SET search_path = codename, pg_catalog;
INSERT INTO change_plans(org_id,id,actor_id,actor_kind,action,subject_kind,subject_id,input_digest,diff_digest,
    plan_digest,typed_input,sanitized_diff,base_generation,base_policy_generation,trust_generation,risk_level,impact,change_count,phase,expires_at)
SELECT org_id,gen_random_uuid(),user_id,'human','planAppDeploy','Organization',org_id,sha256('in'),sha256('diff'),
    sha256('plan'),'{}','[]',1,1,1,'change','rolling',1,'Applied',now()+interval '15 minutes' FROM memberships;
INSERT INTO operations(org_id,id,plan_id,plan_digest,actor_id,subject_kind,subject_id,action,scope_kind,authority,authority_ref,trust_generation,policy_generation)
SELECT org_id,gen_random_uuid(),id,plan_digest,actor_id,subject_kind,subject_id,action,'organization','managed',actor_id,1,1
FROM change_plans WHERE phase='Applied';
INSERT INTO operation_steps(org_id,operation_id,step_no,work_digest,target_id,agent_id)
SELECT o.org_id,o.id,1,sha256('work'),a.target_id,a.id FROM operations o JOIN agents a USING (org_id);
INSERT INTO rollout_workload_evidence(org_id,operation_id,step_no,target_id,agent_id,session_id,report_sequence,observed_at,work_digest,report_digest,restart_ordinal)
SELECT org_id,operation_id,step_no,target_id,agent_id,gen_random_uuid(),1,now(),work_digest,sha256('sample'),0 FROM operation_steps;`)
	checkRows(2)
	migrate("up-to", version)
	checkRows(0)
	// Two samples per step no longer fit the older primary key.
	execute(t, ctx, admin, `INSERT INTO codename.rollout_workload_evidence(org_id,operation_id,step_no,target_id,agent_id,session_id,
    report_sequence,observed_at,work_digest,report_digest,restart_ordinal,report_signing_bytes,report_signature)
SELECT org_id,operation_id,step_no,target_id,agent_id,gen_random_uuid(),seq,now(),work_digest,sha256('sample'),0,'sample',decode(repeat('00',64),'hex')
FROM codename.operation_steps CROSS JOIN generate_series(1,2) seq`)
	checkRows(4)
	migrate("down-to", version-1)
	checkRows(0)
	migrate("up-to", version)
	checkRows(0)
}
