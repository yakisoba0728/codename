-- name: ReadOperationReclaims :many
-- The checkpoint before settlement still names the creator, even if the
-- following checkpoint removes the candidate or starts the next Prepare.
-- Use the step and the application event index rather than the latest rollout.
SELECT s.step_no, s.attempt, s.completed_at, issued.occurred_at,
       EXISTS (SELECT FROM signed_envelopes se
               WHERE (se.org_id,se.operation_id,se.step_no)=(s.org_id,s.operation_id,s.step_no)) AS signed,
       (issued.payload #> '{Run,Current}')::jsonb AS command,
       (issued.payload #> ARRAY['Placements', issued.payload #>> '{Run,Current,PlacementID}',
           'Targets', s.target_id::text, 'Retained'])::jsonb AS retained,
       (settled.payload #> '{Run,Results,-1}')::jsonb AS result,
       (settled.payload #> '{Run,Reclaimed,-1}')::jsonb AS handled
FROM operation_steps s
JOIN operations o ON (o.org_id,o.id)=(s.org_id,s.operation_id)
JOIN LATERAL (
    SELECT e.payload,e.occurred_at FROM domain_events e
    WHERE (e.org_id,e.project_id,e.environment_id)=(o.org_id,o.project_id,o.environment_id)
      AND e.event_type='example.codename.release.checkpoint'
      AND e.source='application/' || sqlc.arg(application_id)::uuid::text
      AND e.occurred_at BETWEEN o.created_at AND coalesce(s.completed_at, 'infinity'::timestamptz)
      AND e.payload #>> '{Run,Plan,OperationID}'=o.id::text
      AND e.payload #>> '{Run,Current,Token,Sequence}'=(s.step_no+1)::text
      AND e.payload #>> '{Run,Current,Token,Target,TargetID}'=s.target_id::text
      AND e.payload #>> '{Run,Current,Reclaim}'='true'
    ORDER BY e.occurred_at DESC,e.id DESC LIMIT 1
) issued ON true
LEFT JOIN LATERAL (
    SELECT e.payload FROM domain_events e
    WHERE (e.org_id,e.project_id,e.environment_id)=(o.org_id,o.project_id,o.environment_id)
      AND e.event_type='example.codename.release.checkpoint'
      AND e.source='application/' || sqlc.arg(application_id)::uuid::text
      AND e.occurred_at>=s.completed_at
      AND e.payload #>> '{Run,Plan,OperationID}'=o.id::text
    ORDER BY e.occurred_at,e.id LIMIT 1
) settled ON true
WHERE s.org_id=sqlc.arg(org_id) AND s.operation_id=sqlc.arg(operation_id)
  AND s.step_no>=sqlc.arg(first_step)::integer AND s.step_no<sqlc.arg(step_limit)::integer
ORDER BY s.step_no;
