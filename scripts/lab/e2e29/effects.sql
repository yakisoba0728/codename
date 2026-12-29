-- Dedicated, disposable DB. An unrelated Git build must not be running here either.
SELECT json_build_object(
  -- Evaluation rejects a successful lookup BEFORE recording head_sha. A failed
  -- provider lookup, on the other hand, finishes and clears lookup_expires_at.
  'git_lookup', EXISTS (
    SELECT FROM codename.applications a
    JOIN codename.source_connections s ON (s.org_id,s.id)=(a.org_id,a.source_id)
    JOIN codename.trigger_observation_heads h ON (h.org_id,h.source_id)=(s.org_id,s.id)
    WHERE a.org_id=:'org' AND a.project_id=:'project' AND a.environment_id=:'environment'
      AND a.id=:'git_app' AND a.archived_at IS NULL AND h.head_sha IS NULL
      AND h.lookup_fence_no>0 AND h.lookup_expires_at IS NOT NULL
      AND s.repository_id=:'repository_id' AND h.source_ref=:'ref'
      AND EXISTS (SELECT FROM codename_queue.river_job j WHERE j.kind='github.poll'
                  AND j.attempt>0 AND j.attempted_at>=a.created_at
                  AND j.state IN ('completed','retryable','discarded'))
      AND h.source_ref = CASE WHEN left(s.approved_branch,11)='refs/heads/' THEN s.approved_branch
                              ELSE 'refs/heads/' || s.approved_branch END),
  'pool', EXISTS (SELECT FROM codename.build_pool_members WHERE org_id=:'org' AND pool_id=:'build_pool'),
  'plans', (SELECT count(*) FROM codename.change_plans WHERE org_id=:'org' AND subject_id=:'git_app'
            AND action='planAppDeploy'),
  'operations', (SELECT count(*) FROM codename.operations WHERE org_id=:'org' AND subject_id=:'git_app'
                 AND action='planAppDeploy'),
  'run_build', (SELECT count(*) FROM codename.step_signing_intents WHERE authorized_action='RunBuild')
);
