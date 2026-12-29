package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"time"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func validPreviewChange(c ports.PreviewAccessChange, proof bool) bool {
	ref := c.Scope.Ref()
	ref.ProjectID = c.Project
	if c.Intent.Resource.Scope != ref || c.Intent.Resource.Resource.ID != c.Edge.Group || c.Intent.Digest == (work.Digest{}) ||
		c.IdempotencyKey == "" || c.Number < 1 || c.Number > math.MaxInt32 || c.Generation < 1 || len(c.Head) != 40 && len(c.Head) != 64 {
		return false
	}
	switch string(c.Intent.Action) {
	case "openPreview":
		return c.Link == (work.ID{}) && c.TTL == 0
	case "sharePreview":
		return proof && c.Link == (work.ID{}) && c.TTL > 0 && c.TTL <= previewaccess.ShareTTL && c.TTL%time.Second == 0
	case "revokePreview":
		return proof && c.Link != (work.ID{}) && c.TTL == 0
	}
	return false
}

func (s *IdentityStore) ChangePreviewAccess(ctx context.Context, c ports.PreviewAccessChange, verify func(context.Context, ports.TenantTx) error) (out ports.PreviewAccessDecision, err error) {
	if !s.validPreviewScope(c.PreviewAccessQuery) || !validPreviewChange(c, verify != nil) {
		return out, errcode.AUTH002
	}
	data, err := json.Marshal(c.Intent)
	if err != nil {
		return out, err
	}
	digest := sha256.Sum256(data)
	revoke := c.Intent.Action == "revokePreview"
	opts := pgx.TxOptions{AccessMode: pgx.ReadWrite}
	projectScope, err := model.NewTenantScope(c.Scope.Subject(), work.ScopeProject, c.Intent.Resource.Scope)
	if err != nil {
		return out, errcode.AUTH002
	}
	err = s.store.inScopedTx(ctx, projectScope, opts, revoke, func(ctx context.Context, transaction ports.TenantTx) error {
		return s.changePreviewInTx(ctx, transaction.(*tenantTx), c, digest, verify, &out)
	})
	return out, err
}

func (s *IdentityStore) changePreviewInTx(ctx context.Context, tx *tenantTx, c ports.PreviewAccessChange, digest [sha256.Size]byte, verify func(context.Context, ports.TenantTx) error, out *ports.PreviewAccessDecision) error {
	action := string(c.Intent.Action)
	revoke := action == "revokePreview"
	trust, err := tx.previewWriteAuthority(ctx, c)
	if err != nil {
		return err
	}
	prior, err := s.FindTokenReplay(ctx, tx, action, c.IdempotencyKey, digest)
	if err != nil {
		return err
	}
	if prior != (work.ID{}) {
		if !revoke {
			return errcode.AUTH005
		}
		if prior != c.Link {
			return errcode.PLAN004
		}
		return tx.revokePreview(ctx, c, out)
	}
	if action != "openPreview" {
		if err := verify(ctx, tx); err != nil {
			return err
		}
	}
	if revoke {
		err = tx.revokePreview(ctx, c, out)
	} else {
		out.Ticket, err = tx.issuePreview(ctx, c, trust)
	}
	if err != nil {
		return err
	}
	if err := s.RecordTokenReplay(ctx, tx, action, c.IdempotencyKey, digest, out.Ticket.ID); err != nil {
		return err
	}
	return tx.recordPreviewAccess(ctx, c.Edge.Group, out.Ticket.ID, action)
}

func (tx *tenantTx) previewWriteAuthority(ctx context.Context, c ports.PreviewAccessChange) (int64, error) {
	boundary, err := tx.queries.LockMembershipBoundary(ctx, sqlgen.LockMembershipBoundaryParams{InstallationID: postgresID(c.Edge.Installation), OrgID: tx.org()})
	if err != nil {
		return 0, requiredLookupError(err)
	}
	if boundary.IssuanceLocked && c.Intent.Action != "revokePreview" {
		return 0, errcode.AUTH002
	}
	if err := tx.checkMemberSession(ctx); err != nil {
		return 0, err
	}
	admin, err := tx.previewAuthority(ctx, c.PreviewAccessQuery)
	if err != nil {
		return 0, err
	}
	if !admin && c.Intent.Action != "openPreview" {
		return 0, errcode.AUTH002
	}
	return boundary.ITrustGeneration, nil
}

func (tx *tenantTx) issuePreview(ctx context.Context, c ports.PreviewAccessChange, trust int64) (previewaccess.Ticket, error) {
	var ticket previewaccess.Ticket
	candidate, err := scanPreview(tx.raw.QueryRow(ctx, currentPreviews+
		" AND pr.number=$4 AND pr.candidate_generation=$5 AND pr.head_sha=$6 FOR SHARE OF pr,g,p",
		tx.org(), postgresID(c.Edge.Group), postgresID(c.Project), c.Number, c.Generation, c.Head), c.Edge.Zone)
	if err != nil {
		return ticket, err
	}
	if err := tx.reservePreview(ctx, c.Edge, candidate); err != nil {
		return ticket, err
	}
	session := boundHumanSession(ctx)
	kind := previewaccess.Member
	var now time.Time
	var active int64
	if c.Intent.Action == "sharePreview" {
		kind = previewaccess.Share
	}
	err = tx.raw.QueryRow(ctx, `
 SELECT clock_timestamp(),count(*) FROM preview_access_issuances
 WHERE (org_id,environment_id,kind,trust_generation)=($1,$2,$3,$4)
   AND revoked_at IS NULL AND expires_at>statement_timestamp()
   AND (kind='share' OR subject_id=$5)`, tx.org(), postgresID(candidate.Environment), kind, trust, postgresID(work.ID(session.Subject))).Scan(&now, &active)
	if err != nil {
		return ticket, databaseError("could not bound outstanding preview grants", err)
	}
	if active >= previewLinkLimit {
		return ticket, errcode.RES002
	}
	until := min(candidate.Expires, session.ExpiresAt.UnixMicro(), now.Add(previewaccess.MemberTTL).UnixMicro())
	exchange := min(until, now.Add(previewaccess.ExchangeTTL).UnixMicro())
	if kind == previewaccess.Share {
		until = min(candidate.Expires, now.Add(c.TTL).UnixMicro())
		exchange = until
	}
	if exchange <= now.UnixMicro() {
		return ticket, errcode.RES001
	}
	ticket = previewaccess.Ticket{Scope: c.Edge, Candidate: candidate, Trust: trust, Subject: work.ID(session.Subject), Kind: kind,
		Issued: now.UnixMicro(), ExchangeBefore: exchange, Expires: until}
	var id pgtype.UUID
	err = tx.raw.QueryRow(ctx, `
INSERT INTO preview_access_issuances
 (org_id,id,project_id,group_id,number,candidate_generation,environment_id,head_sha,host,agent_id,enrollment_generation,
  subject_id,session_id,credential_generation,trust_generation,kind,issued_at,exchange_before,expires_at,request_id)
SELECT $1,gen_random_uuid(),$2,$3,$4,$5,$6,$7,$8,$9,$10,h.user_id,h.id,h.credential_generation,h.trust_generation,$14,$15,$16,$17,$18
FROM human_sessions h
WHERE (h.user_id,h.id,h.trust_generation)=($11,$12,$13) AND h.revoked_at IS NULL AND h.expires_at>clock_timestamp()
RETURNING id`, tx.org(), postgresID(c.Project), postgresID(c.Edge.Group), candidate.Number, candidate.Generation, postgresID(candidate.Environment),
		candidate.Head, candidate.Host, postgresID(c.Edge.Agent), c.Edge.Enrollment, postgresID(ticket.Subject), postgresID(session.ID), trust,
		kind, now, time.UnixMicro(exchange), time.UnixMicro(until), postgresID(work.ID(tx.session.TraceID()))).Scan(&id)
	if err != nil {
		return ticket, requiredLookupError(err)
	}
	ticket.ID = id.Bytes
	// The issuer remains in the private audit record. A portable share link
	// needs only the link ID and the exact deployment and expiry constraints.
	if ticket.Kind == previewaccess.Share {
		ticket.Subject = work.ID{}
	}
	if !ticket.Valid() {
		return ticket, errcode.AUTH002
	}
	return ticket, nil
}

func (tx *tenantTx) reservePreview(ctx context.Context, scope previewaccess.Scope, c previewaccess.Candidate) error {
	_, err := tx.raw.Exec(ctx, `
INSERT INTO host_reservations(host,installation_id,org_id,reservation_kind,reservation_generation)
VALUES ($1,$2,$3,'preview',1) ON CONFLICT(host) DO NOTHING`, c.Host, postgresID(scope.Installation), tx.org())
	if err != nil {
		return databaseError("could not reserve preview hostname", err)
	}
	_, err = tx.raw.Exec(ctx, `
INSERT INTO preview_access_hosts(org_id,group_id,number,host) VALUES($1,$2,$3,$4)
ON CONFLICT DO NOTHING`, tx.org(), postgresID(scope.Group), c.Number, c.Host)
	if err != nil {
		return errcode.RES002
	}
	var match bool
	err = tx.raw.QueryRow(ctx, `SELECT EXISTS (SELECT FROM preview_access_hosts
  WHERE (org_id,group_id,number,host)=($1,$2,$3,$4))`, tx.org(), postgresID(scope.Group), c.Number, c.Host).Scan(&match)
	if err != nil {
		return databaseError("could not confirm preview reservation", err)
	}
	if !match {
		return errcode.RES002
	}
	return nil
}

func (tx *tenantTx) revokePreview(ctx context.Context, c ports.PreviewAccessChange, out *ports.PreviewAccessDecision) error {
	key := []any{tx.org(), postgresID(c.Project), postgresID(c.Edge.Group), c.Number, c.Generation, c.Head, postgresID(c.Link)}
	const owned = ` WHERE (org_id,project_id,group_id,number,candidate_generation,head_sha,id)=($1,$2,$3,$4,$5,$6,$7) AND kind='share'`
	_, err := tx.raw.Exec(ctx, "UPDATE preview_access_issuances SET revoked_at=clock_timestamp()"+owned+" AND revoked_at IS NULL", key...)
	if err != nil {
		return databaseError("could not withdraw preview link", err)
	}
	err = tx.raw.QueryRow(ctx, "SELECT revoked_at FROM preview_access_issuances"+owned+" AND revoked_at IS NOT NULL", key...).Scan(&out.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return errcode.RES001
	}
	out.Ticket.ID = c.Link
	return databaseError("could not confirm preview withdrawal", err)
}

// A signer failure must not leave a reusable link in the list. This narrow
// compensation can only withdraw this exact actor's just-recorded request.
func (s *IdentityStore) WithdrawUnissuedPreview(ctx context.Context, q ports.PreviewAccessQuery, id work.ID) error {
	if !s.validPreviewScope(q) || id == (work.ID{}) {
		return errcode.AUTH002
	}
	return s.store.inScopedTx(ctx, q.Scope, pgx.TxOptions{AccessMode: pgx.ReadWrite}, true, func(ctx context.Context, transaction ports.TenantTx) error {
		tx := transaction.(*tenantTx)
		tag, err := tx.raw.Exec(ctx, `UPDATE preview_access_issuances SET revoked_at=clock_timestamp()
WHERE (org_id,project_id,group_id,subject_id,request_id,id)=($1,$2,$3,$4,$5,$6)
 AND revoked_at IS NULL`, tx.org(), postgresID(q.Project), postgresID(q.Edge.Group), postgresID(work.ID(tx.session.PrincipalID())),
			postgresID(work.ID(tx.session.TraceID())), postgresID(id))
		if err != nil {
			return databaseError("could not cancel unsigned access", err)
		}
		if tag.RowsAffected() != 1 {
			return errcode.RES001
		}
		return tx.recordPreviewAccess(ctx, q.Edge.Group, id, "preview.cancel")
	})
}

func (tx *tenantTx) recordPreviewAccess(ctx context.Context, group, id work.ID, action string) error {
	_, err := tx.raw.Exec(ctx, `
INSERT INTO audit_events (org_id,public_id,request_id,action,result,safe_fields)
VALUES ($1,gen_random_uuid(),$2,$3,'allowed',
        jsonb_build_object('previewGroupId',$4::uuid,'issuanceId',$5::uuid,'actorId',$6::uuid))`,
		tx.org(), postgresID(work.ID(tx.session.TraceID())), action, postgresID(group), postgresID(id), postgresID(work.ID(tx.session.PrincipalID())))
	return databaseError("could not audit preview access", err)
}
