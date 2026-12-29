package postgres

import (
	"context"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

// ConfirmServerNetworkMetrics binds the extra counters to the capabilities
// of this signed handshake. A legacy writer opening a new session cannot
// accidentally inherit this opt-in.
func (tx *AgentTx) ConfirmServerNetworkMetrics(ctx context.Context, session work.ID) error {
	tag, err := tx.tx.Exec(ctx, `
UPDATE agent_progress_checkpoints SET server_network_for=active_session_id
WHERE (org_id,agent_id,active_session_id)=($1,$2,$3)`,
		postgresID(tx.scope.Org), postgresID(tx.scope.Agent), postgresID(session))
	if err != nil {
		return databaseError("could not confirm server network metrics", err)
	}
	if tag.RowsAffected() != 1 {
		return errcode.AGENT003
	}
	return nil
}

// The same statement advances the signed heartbeat and replaces at most one
// fixed slot. Its row count always describes the checkpoint, including for a
// connector, a duplicate gauge or a legacy server without any telemetry.
// Bucket selection uses PostgreSQL receipt time, never a node-supplied clock.
// Preserve an earlier good snapshot together with any gaps in its minute.
const recordHeartbeat = `
WITH prior AS MATERIALIZED (
    SELECT org_id, agent_id, active_session_id, session_live_until, session_heartbeat_at,
           server_metric_floor_at, server_metric_floor_session, server_network_for,
           greatest(CASE WHEN server_metric_floor_session = active_session_id THEN server_metric_floor_at END,
                    CASE WHEN server_metrics_received_at = session_heartbeat_at THEN server_metrics_observed_at END) AS floor_at
    FROM agent_progress_checkpoints
    WHERE (org_id, agent_id, active_session_id)=($1,$2,$3) AND observation_heartbeat_sequence < $4
    FOR UPDATE
), checked AS (
    SELECT p.*, statement_timestamp() AS received,
           (p.session_live_until IS NOT NULL
            AND $6::timestamptz > statement_timestamp() - interval '30 seconds'
            AND $6 <= statement_timestamp() + interval '5 seconds'
            AND (p.session_heartbeat_at IS NULL OR p.session_heartbeat_at <= statement_timestamp())
            AND (p.floor_at IS NULL OR p.floor_at <= $6)
            AND num_nonnulls($7::bigint,$8::bigint,$9::bigint) > 0) IS TRUE AS accepted
    FROM prior p
), beat AS (
    UPDATE agent_progress_checkpoints cp
    SET observation_heartbeat_sequence=$4, observation_lease_until=$5,
        (server_metrics_received_at, server_metrics_observed_at, server_cpu_millicores, server_memory_bytes, server_disk_bytes) =
          (SELECT c.received, $6, $7, $8, $9 WHERE c.accepted),
        server_metric_floor_session=CASE WHEN c.accepted OR c.floor_at IS NOT NULL THEN c.active_session_id ELSE c.server_metric_floor_session END,
        server_metric_floor_at=CASE WHEN c.accepted THEN $6 ELSE coalesce(c.floor_at,c.server_metric_floor_at) END,
        session_lease_acknowledged=c.session_heartbeat_at IS NOT NULL,
        session_heartbeat_at=CASE WHEN c.session_live_until IS NOT NULL THEN c.received END,
        session_live_until=CASE WHEN c.session_live_until IS NOT NULL THEN c.received + interval '30 seconds' END
    FROM checked c
    WHERE (cp.org_id, cp.agent_id, cp.active_session_id)=(c.org_id,c.agent_id,c.active_session_id)
      AND cp.observation_heartbeat_sequence < $4
    RETURNING cp.org_id, cp.agent_id, cp.active_session_id, cp.enrollment_generation, cp.trust_generation,
              cp.session_heartbeat_at AS received, c.session_heartbeat_at AS previous_beat,
              c.floor_at, c.server_metric_floor_session AS last_session,
              (c.server_network_for = cp.active_session_id AND
               $10::bigint BETWEEN 0 AND 9007199254740991 AND $11::bigint BETWEEN 0 AND 9007199254740991) IS TRUE AS network,
              c.accepted
), reading AS (
    SELECT b.*, a.target_id, t.server_id, date_trunc('minute', b.received, 'UTC') AS minute_at,
           extract(minute FROM b.received AT TIME ZONE 'UTC')::smallint AS slot
    FROM beat b
    JOIN agents a ON (a.org_id,a.id,a.enrollment_generation,a.trust_generation)=
                     (b.org_id,b.agent_id,b.enrollment_generation,b.trust_generation)
    JOIN targets t ON (t.org_id,t.id)=(a.org_id,a.target_id)
    WHERE b.received IS NOT NULL AND t.server_id IS NOT NULL AND a.approved_at IS NOT NULL AND a.revoked_at IS NULL
      AND ($6 IS NOT NULL OR $12::boolean OR b.last_session IS NOT NULL OR b.floor_at IS NOT NULL)
      AND (NOT b.accepted OR b.floor_at IS DISTINCT FROM $6)
), captured AS (
    INSERT INTO server_metric_minutes AS current_slot
        (org_id,server_id,slot,minute_at,received_at,target_id,agent_id,enrollment_generation,trust_generation,
         session_id,observed_at,cpu_millicores,memory_bytes,disk_bytes,network_rx_bytes,network_tx_bytes,
         had_gap,clock_anomaly,session_changed)
    SELECT r.org_id,r.server_id,r.slot,r.minute_at,r.received,r.target_id,r.agent_id,r.enrollment_generation,r.trust_generation,
           CASE WHEN r.accepted THEN r.active_session_id ELSE coalesce(old.session_id,r.active_session_id) END,
           CASE WHEN r.accepted THEN $6 ELSE old.observed_at END,
           CASE WHEN r.accepted THEN $7 ELSE old.cpu_millicores END,
           CASE WHEN r.accepted THEN $8 ELSE old.memory_bytes END,
           CASE WHEN r.accepted THEN $9 ELSE old.disk_bytes END,
           CASE WHEN r.accepted THEN CASE WHEN r.network THEN $10::bigint END ELSE old.network_rx_bytes END,
           CASE WHEN r.accepted THEN CASE WHEN r.network THEN $11::bigint END ELSE old.network_tx_bytes END,
           (old.had_gap IS TRUE OR NOT r.accepted OR (r.received - r.previous_beat >= interval '30 seconds') IS TRUE),
           (old.clock_anomaly IS TRUE OR $12 OR ($6 IS NOT NULL AND NOT r.accepted)
               OR (r.previous_beat > r.received) IS TRUE),
           (old.session_changed IS TRUE OR (r.previous_beat IS NULL AND r.last_session <> r.active_session_id) IS TRUE
               OR (old.session_id <> r.active_session_id) IS TRUE)
    FROM reading r
    LEFT JOIN server_metric_minutes old ON
        (old.org_id,old.server_id,old.slot,old.minute_at,old.agent_id,old.enrollment_generation,old.trust_generation)=
        (r.org_id,r.server_id,r.slot,r.minute_at,r.agent_id,r.enrollment_generation,r.trust_generation)
    ON CONFLICT (org_id,server_id,slot) DO UPDATE SET
        (minute_at,received_at,target_id,agent_id,enrollment_generation,trust_generation,session_id,
         observed_at,cpu_millicores,memory_bytes,disk_bytes,network_rx_bytes,network_tx_bytes,had_gap,clock_anomaly,session_changed) =
        (excluded.minute_at,excluded.received_at,excluded.target_id,excluded.agent_id,excluded.enrollment_generation,
         excluded.trust_generation,excluded.session_id,excluded.observed_at,excluded.cpu_millicores,
         excluded.memory_bytes,excluded.disk_bytes,excluded.network_rx_bytes,excluded.network_tx_bytes,
         excluded.had_gap,excluded.clock_anomaly,excluded.session_changed)
    WHERE current_slot.received_at <= excluded.received_at
      AND (current_slot.minute_at <> excluded.minute_at OR current_slot.agent_id = excluded.agent_id
           OR excluded.observed_at IS NOT NULL OR current_slot.observed_at IS NULL)
      -- A burst of empty heartbeats only needs to record the first gap or
      -- change in a minute. It still advances the signed lease above.
      AND (current_slot.minute_at,current_slot.agent_id,current_slot.enrollment_generation,current_slot.trust_generation,
           current_slot.session_id,current_slot.observed_at,current_slot.had_gap,current_slot.clock_anomaly,current_slot.session_changed)
          IS DISTINCT FROM
          (excluded.minute_at,excluded.agent_id,excluded.enrollment_generation,excluded.trust_generation,
           excluded.session_id,excluded.observed_at,excluded.had_gap,excluded.clock_anomaly,excluded.session_changed)
)
SELECT 1 FROM beat`
