package postgres

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"time"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const logSourceAuthorizedSQL = `SELECT EXISTS (
	SELECT FROM agents a CROSS JOIN installations i
	JOIN applications app ON app.org_id=a.org_id AND app.id=$5
	WHERE i.id=$1 AND a.org_id=$2 AND a.id=$3 AND app.archived_at IS NULL
	AND a.revoked_at IS NULL AND a.approved_at IS NOT NULL AND i.trust_generation=$4
	AND a.trust_generation=$4 AND a.enrollment_generation=$6
	AND NOT (i.restore_locked OR i.upgrade_failed_locked OR i.issuance_locked)
	AND ($7::uuid IS NULL OR EXISTS (
		SELECT FROM services s WHERE s.org_id=app.org_id AND s.application_id=app.id AND s.id=$7))
	AND ($8::uuid IS NULL OR EXISTS (
		SELECT FROM operations op WHERE op.org_id=app.org_id AND op.project_id=app.project_id
		AND op.environment_id=app.environment_id AND op.id=$8 AND op.trust_generation=$4
		AND ((op.subject_kind='application' AND op.subject_id=app.id) OR EXISTS (
			SELECT FROM releases r WHERE r.org_id=app.org_id AND r.id=op.release_id AND r.application_id=app.id))))
)`

func (store *Store) logGrantTx(ctx context.Context, session ports.LogSession, source ports.LogSource,
	run func(pgx.Tx) error) error {
	if (store.role != Worker && store.role != Signer) || !source.Valid() || source.Organization != session.Organization ||
		source.Agent != session.Session.AgentID || session.Installation == (ports.ID{}) ||
		session.Session.SessionID == (ports.ID{}) || session.Session.TrustGeneration == 0 || session.Session.EnrollmentGeneration == 0 {
		return errcode.AGENT003
	}
	return store.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := sqlgen.New(tx)
		installation := postgresID(session.Installation)
		if err := q.BindInstallation(ctx, installation); err != nil {
			return err
		}
		if err := q.BindIdentityOrganization(ctx, postgresID(session.Organization)); err != nil {
			return err
		}
		if err := q.ShareTrustLock(ctx, installation); err != nil {
			return err
		}
		if err := lockNodeRevocation(ctx, tx, session.Organization, false); err != nil {
			return err
		}
		var allowed bool
		err := tx.QueryRow(ctx, logSourceAuthorizedSQL, installation, postgresID(source.Organization), postgresID(source.Agent),
			session.Session.TrustGeneration, postgresID(source.Application), session.Session.EnrollmentGeneration,
			postgresID(source.Service), postgresID(source.Operation)).Scan(&allowed)
		if err != nil || !allowed {
			return errors.Join(errcode.AGENT003, err)
		}
		return run(tx)
	})
}

func (store *Store) LogCursor(ctx context.Context, session ports.LogSession, source ports.LogSource) (uint64, error) {
	var offset uint64
	err := store.logGrantTx(ctx, session, source, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT coalesce((SELECT next_offset FROM log_spool_offsets
			WHERE org_id=$1 AND agent_id=$2 AND spool_epoch=$3),0)`,
			postgresID(source.Organization), postgresID(source.Agent), postgresID(source.Epoch)).Scan(&offset)
	})
	return offset, err
}

func (store *Store) LogGrantKey(ctx context.Context, session ports.LogSession, name string, from, to time.Time) (ed25519.PublicKey, error) {
	if store.role != Worker || session.Installation != store.installation || name == "" {
		return nil, errcode.AGENT003
	}
	var public []byte
	err := store.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		installation := postgresID(session.Installation)
		if err := sqlgen.New(tx).BindInstallation(ctx, installation); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT public_key FROM trust_keys WHERE installation_id=$1 AND key_id=$2
			AND purpose='work-signing' AND trust_generation=$3 AND not_before<=$4 AND expires_at>=$5 AND revoked_at IS NULL`,
			installation, name, session.Session.TrustGeneration, from, to).Scan(&public)
	})
	if err != nil || len(public) != ed25519.PublicKeySize {
		return nil, errors.Join(errcode.AGENT003, err)
	}
	return ed25519.PublicKey(public), nil
}

func (store *Store) SignLogGrant(ctx context.Context, grant ports.LogGrantSigning, public [32]byte,
	sign func(string) ([]byte, error)) ([]byte, error) {
	now := time.Now()
	if store.role != Signer || grant.Stream == (ports.ID{}) || sign == nil ||
		grant.IssuedAt.After(now) || !grant.ExpiresAt.After(now) || grant.ExpiresAt.Sub(grant.IssuedAt) > time.Minute {
		return nil, errcode.AGENT003
	}
	var body []byte
	err := store.logGrantTx(ctx, grant.Session, grant.Source, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `SELECT key_id FROM trust_keys WHERE installation_id=$1 AND public_key=$2
			AND purpose='work-signing' AND trust_generation=$3 AND not_before<=$4 AND expires_at>=$5 AND revoked_at IS NULL
			ORDER BY not_before DESC,key_id LIMIT 1`, postgresID(grant.Session.Installation), public[:],
			grant.Session.Session.TrustGeneration, grant.IssuedAt, grant.ExpiresAt).Scan(&name)
		if err != nil {
			return errors.Join(errcode.AGENT003, err)
		}
		body, err = sign(name)
		return err
	})
	return body, err
}

// placedLogSourcesSQL lists the applications and services that have a live
// assignment on the agent's target whose EnsureRevision completed.
const placedLogSourcesSQL = `SELECT DISTINCT a.application_id, p.service_id FROM assignments a
	JOIN placements p ON p.org_id=a.org_id AND p.id=a.placement_id AND p.application_id=a.application_id
	JOIN targets t ON t.org_id=a.org_id AND t.id=a.target_id AND t.runtime='docker'
	JOIN agents ag ON ag.org_id=a.org_id AND ag.target_id=a.target_id AND ag.approved_roles=ARRAY['workload']::agent_role[]
	JOIN applications app ON app.org_id=a.org_id AND app.id=a.application_id AND app.archived_at IS NULL
	WHERE a.org_id=$1 AND ag.id=$2 AND a.retired_at IS NULL AND ag.revoked_at IS NULL AND EXISTS (
		SELECT FROM release_target_states s WHERE s.org_id=a.org_id AND s.application_id=a.application_id
		AND s.placement_id=a.placement_id AND s.target_id=a.target_id AND s.serving_revision_id IS NOT NULL)
	ORDER BY 1, 2 LIMIT 256`

// PlacedLogSources is the Docker workload log source of every application and
// service placed on the session's agent. The node and the CP derive the same
// spool epoch, so no table maps epochs to scopes (D-022 해석 2026-12-08).
func (store *Store) PlacedLogSources(ctx context.Context, session ports.LogSession) ([]ports.LogSource, error) {
	if store.role != Worker || session.Installation != store.installation || session.Organization == (ports.ID{}) ||
		session.Session.AgentID == (ports.ID{}) {
		return nil, errcode.AGENT003
	}
	var sources []ports.LogSource
	err := store.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := sqlgen.New(tx)
		if err := q.BindInstallation(ctx, postgresID(session.Installation)); err != nil {
			return err
		}
		if err := q.BindIdentityOrganization(ctx, postgresID(session.Organization)); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, placedLogSourcesSQL, postgresID(session.Organization), postgresID(session.Session.AgentID))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var application, service pgtype.UUID
			if err := rows.Scan(&application, &service); err != nil {
				return err
			}
			agent := session.Session.AgentID
			sources = append(sources, ports.LogSource{Organization: session.Organization, Agent: agent,
				Epoch: work.WorkloadLogEpoch(agent, application.Bytes, service.Bytes), Application: application.Bytes,
				Service: service.Bytes, Kind: "runtime"})
		}
		return rows.Err()
	})
	return sources, err
}

// logSessionAuthoritySQL reads the node key of the agent's active operations
// session the way receipt verification does: the session must be the one the
// last checkpoint recorded, under the current trust and enrollment generation.
const logSessionAuthoritySQL = `SELECT c.certificate_chain_der, a.public_key_fingerprint::bytea, a.target_id
FROM agents AS a
JOIN agent_progress_checkpoints AS p ON (p.org_id, p.agent_id) = (a.org_id, a.id)
JOIN organizations AS o ON o.id = a.org_id
JOIN installations AS installation ON installation.id = o.installation_id
JOIN agent_certificates AS c ON (c.org_id, c.agent_id) = (a.org_id, a.id) AND c.activated_at IS NOT NULL
WHERE a.org_id = $1 AND a.id = $2 AND p.active_session_id = $3
  AND p.trust_generation = $4 AND p.enrollment_generation = $5
  AND a.approved_at IS NOT NULL AND a.revoked_at IS NULL
  AND a.trust_generation = $4 AND a.enrollment_generation = $5
  AND c.trust_generation = $4 AND c.enrollment_generation = $5
  AND c.revoked_at IS NULL AND c.issued_at <= statement_timestamp() AND c.expires_at > statement_timestamp()
  AND installation.id = $6 AND installation.trust_generation = $4
  AND NOT (installation.restore_locked OR installation.upgrade_failed_locked OR installation.issuance_locked)
ORDER BY c.issued_at DESC, c.serial DESC LIMIT 1`

// LogSessionAuthority is the node key and challenge that sign the log frames of
// the agent's active session. The worker reads it from the database, so the log
// path needs no gateway session lookup.
func (store *Store) LogSessionAuthority(ctx context.Context, session ports.LogSession) (ports.RouteReportSession, error) {
	ref := session.Session
	if store.role != Worker || session.Installation != store.installation || session.Organization == (ports.ID{}) ||
		ref.AgentID == (ports.ID{}) || ref.SessionID == (ports.ID{}) || ref.TrustGeneration == 0 || ref.EnrollmentGeneration == 0 {
		return ports.RouteReportSession{}, errcode.AGENT003
	}
	var der, fingerprint []byte
	var target pgtype.UUID
	err := store.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := sqlgen.New(tx)
		if err := q.BindInstallation(ctx, postgresID(session.Installation)); err != nil {
			return err
		}
		if err := q.BindIdentityOrganization(ctx, postgresID(session.Organization)); err != nil {
			return err
		}
		return tx.QueryRow(ctx, logSessionAuthoritySQL, postgresID(session.Organization), postgresID(ref.AgentID),
			postgresID(ref.SessionID), ref.TrustGeneration, ref.EnrollmentGeneration, postgresID(session.Installation)).
			Scan(&der, &fingerprint, &target)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.RouteReportSession{}, errcode.AGENT003
	}
	if err != nil {
		return ports.RouteReportSession{}, err
	}
	public, digest, err := certifiedIdentityKey(der, fingerprint)
	if err != nil {
		return ports.RouteReportSession{}, err
	}
	return ports.RouteReportSession{Ref: ref, Target: target.Bytes, KeyID: hex.EncodeToString(digest[:]),
		Challenge: work.SessionChallenge(ref.SessionID), PublicKey: public[:]}, nil
}
