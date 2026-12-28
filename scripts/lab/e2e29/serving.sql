-- Bind the actual operation, release, approved artifact, registered agents and signed edge receipt.
SELECT to_json(EXISTS (
  SELECT FROM codename.operations o
  JOIN codename.releases r ON (r.org_id,r.id)=(o.org_id,o.release_id)
  JOIN codename.release_target_states t ON (t.org_id,t.release_id)=(r.org_id,r.id)
  JOIN codename.revision_artifacts ra ON (ra.org_id,ra.revision_id)=(r.org_id,r.revision_id)
  JOIN codename.artifact_submissions a ON (a.org_id,a.id)=(ra.org_id,ra.artifact_id)
  JOIN codename.routes rt ON (rt.org_id,rt.application_id)=(r.org_id,r.application_id)
  WHERE o.org_id=:'org' AND o.project_id=:'project' AND o.environment_id=:'environment'
    AND o.id=:'operation' AND o.plan_id=:'plan' AND o.action='planAppDeploy' AND o.phase='Succeeded'
    AND o.subject_id=:'oci_app' AND r.application_id=:'oci_app'
    AND r.revision_id=:'revision' AND r.active_revision_id=r.revision_id
    AND t.target_id=:'workload' AND t.serving_revision_id=r.revision_id AND t.phase='Ready'
    AND 'sha256:' || encode(a.digest,'hex')=:'digest'
    AND rt.host=:'host' AND rt.route_generation>1 AND rt.exposure_mode='edge'
    AND EXISTS (
      SELECT FROM codename.step_signing_intents i
      JOIN codename.signed_envelopes e USING(org_id,operation_id,step_no,sequence_no)
      JOIN codename.work_receipts w USING(org_id,operation_id,step_no,sequence_no)
      WHERE i.org_id=o.org_id AND i.operation_id=o.id AND i.authorized_action='ApplyRoute'
        AND i.resource_id=rt.id AND w.phase='Completed' AND coalesce(w.result_code,'')='')
    AND NOT EXISTS (
      SELECT FROM (VALUES (:'workload'::uuid,'workload'),(:'edge'::uuid,'edge')) expected(id,role)
      WHERE NOT EXISTS (
        SELECT FROM codename.agents agent WHERE agent.org_id=o.org_id AND agent.target_id=expected.id
          AND expected.role=ANY(agent.approved_roles::text[]) AND agent.approved_at IS NOT NULL
          AND agent.revoked_at IS NULL))
));
