package postgres

import "testing"

// The first approved target is in slot 2. Both the worker and the signer must
// keep review order when mapping the four commands of each Docker target.
func TestRestartCommandsFollowTargetInsteadOfSlotRank(t *testing.T) {
	ctx, _ := openWorkFixture(t)
	admin := connectFixtureAdmin(t, ctx)
	const fixture = `WITH
	operations AS (SELECT 1 AS org_id,2 AS id,3 AS plan_id,4 AS plan_digest,5 AS subject_id,
		'planAppRestart' AS action,NULL::int AS release_id),
	placements AS (SELECT 1 AS org_id,6 AS id,5 AS application_id,7 AS group_id,2 AS desired_replicas),
	placement_groups AS (SELECT 1 AS org_id,7 AS id,'docker' AS runtime),
	assignments(org_id,placement_id,active_group_id,target_id,slot) AS (VALUES
		(1,6,7,9,1),(1,6,CASE WHEN $1::boolean THEN 7 ELSE NULL::int END,8,2),(1,6,NULL::int,8,1)),
	approved_restart_steps(org_id,plan_id,plan_digest,placement_id,target_id,step_no) AS (VALUES (1,3,4,6,8,0),(1,3,4,6,9,1)),
	change_plans AS (SELECT '[{"Changes":[{"Placement":"6","Target":"8"},{"Placement":"6","Target":"9"}]}]'::jsonb AS sanitized_diff),
	release_placements(org_id,placement_id,release_id) AS (SELECT 1,6,2 WHERE false),
	approved_docker_route_shifts(org_id,operation_id,extra_step_no,logical_step_no,placement_id,route_ordinal)
		AS (SELECT 1,2,8,2,6,1 WHERE false)
	SELECT stage.target_index,stage.slot,stage.phase FROM operations o CROSS JOIN change_plans p `
	for _, binding := range []string{plannedRestartTargets, approvedRestartTargets} {
		query := fixture + dockerStageSQL("$2", binding)
		for step := 0; step < 8; step++ {
			var index, slot, phase int
			requireOK(t, admin.QueryRow(ctx, query, true, step).Scan(&index, &slot, &phase))
			if index != step/4 || slot != 2-index || phase != step%4 {
				t.Fatalf("step %d selected target %d, slot %d, phase %d", step, index, slot, phase)
			}
		}
		var index, slot, phase int
		requireOK(t, admin.QueryRow(ctx, query, false, 0).Scan(&index, &slot, &phase))
		if slot != 0 {
			t.Fatalf("retired target was assigned to slot %d", slot)
		}
	}
}
