package journal

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/codename-dev/codename/internal/workcodec"
)

// Docker publishes an ensured instance before verification. Keep the previous
// instance in the same transaction so discarding a candidate survives a crash.
func rememberDockerPredecessor(ctx context.Context, tx *sql.Tx, envelope *workcodec.SignedEnvelope, revision, ordinal string) error {
	_, err := tx.ExecContext(ctx, `
INSERT INTO docker_predecessor (id, operation, revision, ordinal)
SELECT id, ?, revision, ordinal FROM applied_resource
WHERE id = ? AND revision <> '' AND (revision, ordinal) <> (?, ?)
ON CONFLICT(id) DO UPDATE SET operation=excluded.operation, revision=excluded.revision, ordinal=excluded.ordinal`,
		envelope.OperationId, envelope.ResourceId, revision, ordinal)
	return err
}

func retireApplied(ctx context.Context, tx *sql.Tx, envelope *workcodec.SignedEnvelope) error {
	input := envelope.Input.GetRetireRevision()
	revision, ordinal := input.GetRevisionId(), strconv.FormatUint(input.GetRestartOrdinal(), 10)
	// Only the operation that installed the candidate may restore its predecessor.
	// The receipt and generation always advance, including when the old slot drains.
	var previous, instance string
	err := tx.QueryRowContext(ctx, `
SELECT p.revision, p.ordinal FROM docker_predecessor p
JOIN applied_resource a ON a.id=p.id AND a.operation=p.operation
WHERE p.id=? AND p.operation=?`, envelope.ResourceId, envelope.OperationId).Scan(&previous, &instance)
	if errors.Is(err, sql.ErrNoRows) {
		previous, instance = "", "0"
	} else if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO applied_resource (id, revision, generation, operation, step, digest) VALUES (?, '', ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET revision=CASE WHEN revision = ? AND ordinal = ? THEN ? ELSE revision END,
 ordinal=CASE WHEN revision = ? AND ordinal = ? THEN ? ELSE ordinal END,
 generation=excluded.generation, operation=excluded.operation, step=excluded.step, digest=excluded.digest`,
		envelope.ResourceId, envelope.ResourceGeneration, envelope.OperationId, envelope.Step, envelope.WorkDigest,
		revision, ordinal, previous, revision, ordinal, instance)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM docker_predecessor WHERE id=?", envelope.ResourceId)
	return err
}
