package postgres

import (
	"context"
	"errors"
	"math"
	"strings"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// CommitLogPage advances the cursor in the same transaction as the page.
// A fully committed prefix can be acknowledged again after losing its ACK.
func (store *Store) CommitLogPage(ctx context.Context, page ports.LogPage) error {
	if !validLogPage(page) {
		return errcode.REQ006
	}
	return store.inWorkerTx(ctx, page.Organization, func(tx pgx.Tx, q *sqlgen.Queries) error {
		if err := q.ShareTrustLock(ctx, postgresID(store.installation)); err != nil {
			return databaseError("could not lock log trust", err)
		}
		var generation int64
		err := tx.QueryRow(ctx, `SELECT i.trust_generation::bigint
			FROM installations i JOIN organizations o ON o.installation_id = i.id
			WHERE i.id = $1 AND o.id = $2
				AND NOT (i.restore_locked OR i.upgrade_failed_locked
					OR i.issuance_lock_reason IS NOT DISTINCT FROM 'cp-history-regressed')`,
			postgresID(store.installation), postgresID(page.Organization)).Scan(&generation)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && generation != signedStepGeneration(uint64(page.TrustGeneration))) {
			return errcode.AGENT003
		}
		if err != nil {
			return databaseError("could not read log trust", err)
		}
		return commitLogPage(ctx, tx, page)
	})
}

func lockLogOffset(ctx context.Context, tx pgx.Tx, org, agent, epoch pgtype.UUID) (int64, error) {
	const lock = `SELECT next_offset FROM log_spool_offsets
		WHERE org_id = $1 AND agent_id = $2 AND spool_epoch = $3 FOR UPDATE`
	var current int64
	err := tx.QueryRow(ctx, lock, org, agent, epoch).Scan(&current)
	if !errors.Is(err, pgx.ErrNoRows) {
		return current, databaseError("could not lock spool offset", err)
	}
	// Only the first page of an epoch needs to create the cursor. A concurrent
	// first writer can win the insert, in which case lock its committed offset.
	tag, err := tx.Exec(ctx, `INSERT INTO log_spool_offsets (org_id, agent_id, spool_epoch, next_offset)
		VALUES ($1, $2, $3, 0) ON CONFLICT DO NOTHING`, org, agent, epoch)
	if err != nil {
		return 0, databaseError("could not initialize spool offset", err)
	}
	if tag.RowsAffected() == 0 {
		err = tx.QueryRow(ctx, lock, org, agent, epoch).Scan(&current)
	}
	return current, databaseError("could not lock spool offset", err)
}

func commitLogPage(ctx context.Context, tx pgx.Tx, page ports.LogPage) error {
	org, agent, epoch := postgresID(page.Organization), postgresID(page.Agent), postgresID(page.Epoch)
	current, err := lockLogOffset(ctx, tx, org, agent, epoch)
	if err != nil {
		return err
	}
	if page.End <= current {
		return nil
	}
	if page.Start > current {
		return errcode.REQ006
	}
	if len(page.Entries) == 0 {
		// The spool can evict more entries while a gap is in flight. Keep
		// consecutive losses together so the history reader can associate
		// the gap with the logs immediately before and after it. The offset
		// row above serializes commits for this epoch.
		_, err = tx.Exec(ctx, `WITH extended AS (
			UPDATE log_gaps SET end_offset=$5, observed_at=now()
			WHERE org_id=$1 AND agent_id=$2 AND spool_epoch=$3 AND end_offset=$4 AND reason=$6
			RETURNING 1
		) INSERT INTO log_gaps
			(org_id, agent_id, spool_epoch, start_offset, end_offset, reason, observed_at)
			SELECT $1, $2, $3, $4, $5, $6, now() WHERE NOT EXISTS (SELECT FROM extended)`,
			org, agent, epoch, current, page.End, page.GapReason)
	} else {
		err = insertLogLines(ctx, tx, page, current)
	}
	if err != nil {
		return databaseError("could not insert verified log page", err)
	}
	_, err = tx.Exec(ctx, `UPDATE log_spool_offsets SET next_offset = $4, updated_at = now()
		WHERE org_id = $1 AND agent_id = $2 AND spool_epoch = $3`, org, agent, epoch, page.End)
	return databaseError("could not advance spool offset", err)
}

func insertLogLines(ctx context.Context, tx pgx.Tx, page ports.LogPage, current int64) error {
	// The stream trigger follows insertion order. Keep the spool order even
	// when the planner chooses a hash join for a page spanning several apps.
	const insert = `INSERT INTO logs
		(org_id, agent_id, spool_epoch, spool_offset, application_id, service_id, operation_id,
		 project_id, environment_id, stream_type, observed_at, safe_text)
		SELECT a.org_id, $2, $3, $4::bigint + l.ord - 1, a.id, l.service_id, l.operation_id,
		       a.project_id, a.environment_id, l.stream_type, l.observed_at, l.safe_text
		FROM unnest($5::uuid[], $6::uuid[], $7::uuid[], $8::text[], $9::timestamptz[], $10::text[])
		    WITH ORDINALITY AS l(application_id, service_id, operation_id, stream_type, observed_at, safe_text, ord)
		JOIN applications a ON a.org_id = $1 AND a.id = l.application_id
		WHERE l.operation_id IS NULL OR EXISTS (
			SELECT FROM operations o WHERE o.org_id = a.org_id AND o.id = l.operation_id
			AND o.project_id = a.project_id AND o.environment_id = a.environment_id)
		ORDER BY l.ord`
	lines := page.Entries[current-page.Start:]
	n := len(lines)
	apps, services, operations := make([]pgtype.UUID, n), make([]pgtype.UUID, n), make([]pgtype.UUID, n)
	kinds, times, texts := make([]string, n), make([]pgtype.Timestamptz, n), make([]string, n)
	for i, line := range lines {
		apps[i], services[i], operations[i] = postgresID(line.Application), postgresID(line.Service), postgresID(line.Operation)
		kinds[i], times[i], texts[i] = line.Kind, timestamp(line.ObservedAt), line.SafeText
	}
	tag, err := tx.Exec(ctx, insert, postgresID(page.Organization), postgresID(page.Agent), postgresID(page.Epoch), current,
		apps, services, operations, kinds, times, texts)
	if err == nil && tag.RowsAffected() != int64(n) {
		// A failed scope check on any line must roll back the entire page.
		return ErrNotFound
	}
	return err
}

func validLogPage(page ports.LogPage) bool {
	if page.Organization == (ports.ID{}) || page.Agent == (ports.ID{}) || page.Epoch == (ports.ID{}) ||
		page.TrustGeneration == 0 || page.TrustGeneration > math.MaxInt64 || page.Start < 0 || page.End <= page.Start {
		return false
	}
	if len(page.Entries) == 0 {
		switch page.GapReason {
		case "spool-limit", "retention", "storage-failure":
			return true
		default:
			return false
		}
	}
	if len(page.Entries) > ports.MaxLogPageEntries || int64(len(page.Entries)) != page.End-page.Start || page.GapReason != "" {
		return false
	}
	for _, line := range page.Entries {
		if line.Application == (ports.ID{}) || line.ObservedAt.IsZero() || len(line.SafeText) > ports.MaxLogTextBytes ||
			strings.ContainsRune(line.SafeText, 0) || (line.Kind != "build" && line.Kind != "runtime") {
			return false
		}
	}
	return true
}
