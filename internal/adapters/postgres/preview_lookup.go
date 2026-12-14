package postgres

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/domain/supply"
	"github.com/codename-dev/codename/internal/domain/supply/preview"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	errPreviewPhase = errors.New("unknown preview phase")
	previewPhases   = [...]string{preview.Absent: "absent", preview.Active: "active", preview.Retired: "retired"}
	previewEffects  = [...]string{preview.Deploy: "deploy", preview.Retire: "retire"}
)

// BeginPullRequestLookup hands out the pull request's lookup fence before the
// provider read. A source without a preview group is inert: no fence, no row.
func (s *Store) BeginPullRequestLookup(ctx context.Context, installation ports.ID, actor ports.Principal,
	key ports.PullRequestLookupKey) (ports.GitHubLookupFence, error) {
	if !validPullRequestNumber(key.Number) {
		return ports.GitHubLookupFence{}, errcode.REQ006
	}
	var fence ports.GitHubLookupFence
	err := s.withLookupScope(ctx, installation, actor, key.Organization, key.Source, func(tx *tenantTx) error {
		row, err := tx.queries.BeginPullRequestLookup(ctx, sqlgen.BeginPullRequestLookupParams{
			Number: int32(key.Number), OrgID: tx.org(), SourceID: postgresID(work.ID(key.Source)),
			InstallationID: postgresID(installation),
		})
		if err != nil {
			return lookupError(err)
		}
		if !row.LookupPending {
			fence = lookupFence(row.Fence, row.LookupExpiresAt, "")
		}
		return nil
	})
	return fence, err
}

// RecordPullRequestObservation applies a re-read pull request under its lookup
// fence and, in the same transaction, stores the new state and queues the
// resulting deploy or retire intent. Admitted reports that an intent was queued.
func (s *Store) RecordPullRequestObservation(ctx context.Context, installation ports.ID, actor ports.Principal,
	observation ports.PullRequestObservation) (ports.GitHubLookupResult, error) {
	if observation.Fence == 0 || observation.Fence > math.MaxInt64 || !validPullRequestNumber(observation.Number) ||
		!observation.Failed && (observation.At.IsZero() || !supply.ValidCommit(observation.Head)) {
		return ports.GitHubLookupResult{}, errcode.REQ006
	}
	var result ports.GitHubLookupResult
	err := s.withLookupScope(ctx, installation, actor, observation.Organization, observation.Source, func(tx *tenantTx) error {
		var err error
		result, err = tx.recordPullRequest(ctx, installation, observation)
		return err
	})
	return result, err
}

func (db *tenantTx) recordPullRequest(ctx context.Context, installation ports.ID,
	observation ports.PullRequestObservation) (ports.GitHubLookupResult, error) {
	group, err := db.queries.LockPreviewGroup(ctx, sqlgen.LockPreviewGroupParams{
		OrgID: db.org(), SourceID: postgresID(work.ID(observation.Source)), InstallationID: postgresID(installation),
	})
	if err != nil {
		return ports.GitHubLookupResult{}, lookupError(err)
	}
	key := sqlgen.LockPreviewPullParams{OrgID: db.org(), GroupID: group.ID, Number: int32(observation.Number)}
	pull, err := db.queries.LockPreviewPull(ctx, key)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ports.GitHubLookupResult{}, nil
	case err != nil:
		return ports.GitHubLookupResult{}, databaseError("could not lock pull request preview", err)
	case !pull.Live || work.Generation(unsignedCounter(pull.Fence)) != observation.Fence:
		return ports.GitHubLookupResult{}, nil
	}
	before, err := previewState(observation.Number, pull)
	if err != nil {
		return ports.GitHubLookupResult{}, err
	}
	after, intent := before, preview.Intent{}
	if !observation.Failed {
		after, intent, err = db.observePreview(ctx, group, before, observation)
		if err != nil {
			return ports.GitHubLookupResult{}, err
		}
	}
	if intent.Effect != preview.NoEffect {
		err = db.queries.InsertPreviewWork(ctx, sqlgen.InsertPreviewWorkParams{
			OrgID: key.OrgID, GroupID: key.GroupID, Number: key.Number, Effect: previewEffects[intent.Effect],
			CandidateGeneration: int64(intent.Generation), HeadSha: optionalText(intent.Head),
			Reason: optionalText(string(intent.Reason)), ObservedFence: int64(after.Fence),
		})
		if err != nil {
			return ports.GitHubLookupResult{}, databaseError("could not queue preview work", err)
		}
	}
	next, err := db.queries.FinishPullRequestLookup(ctx, finishPullRequestParams(key, after))
	if err != nil {
		return ports.GitHubLookupResult{}, databaseError("could not finish pull request lookup", err)
	}
	return ports.GitHubLookupResult{
		Admitted: intent.Effect != preview.NoEffect, Accepted: true, Next: lookupFence(next.Fence, next.LookupExpiresAt, ""),
	}, nil
}

// observePreview returns the state unchanged, with no intent, when the
// observation is stale, malformed for the group, or refused by its capacity.
func (db *tenantTx) observePreview(ctx context.Context, group sqlgen.LockPreviewGroupRow, before preview.State,
	observation ports.PullRequestObservation) (preview.State, preview.Intent, error) {
	repository, _ := strconv.ParseInt(group.RepositoryID, 10, 64)
	policy, err := preview.NewPolicy(repository, strings.TrimPrefix(group.ApprovedBranch, "refs/heads/"),
		time.Duration(group.TtlSeconds)*time.Second)
	if err != nil {
		return before, preview.Intent{}, nil
	}
	after, intent, err := policy.Observe(before, preview.Observation{
		Fence: observation.Fence, Number: observation.Number, Open: observation.Open,
		BaseRepositoryID: observation.BaseRepositoryID, HeadRepositoryID: observation.HeadRepositoryID,
		BaseBranch: observation.BaseBranch, Head: observation.Head, At: observation.At,
	})
	switch {
	case errors.Is(err, preview.ErrStale), errors.Is(err, preview.ErrObservation):
		return before, preview.Intent{}, nil
	case err != nil:
		return before, preview.Intent{}, err
	case intent.Effect != preview.Deploy:
		return after, intent, nil
	}
	active, err := db.queries.CountActivePreviews(ctx, sqlgen.CountActivePreviewsParams{OrgID: db.org(), GroupID: group.ID})
	if err != nil {
		return before, preview.Intent{}, databaseError("could not count active previews", err)
	}
	if !preview.Admits(before, intent, int(active), int(group.MaxActive)) {
		return before, preview.Intent{}, nil
	}
	return after, intent, nil
}

func previewState(number int, row sqlgen.LockPreviewPullRow) (preview.State, error) {
	phase := slices.Index(previewPhases[:], row.Phase)
	if phase < 0 {
		return preview.State{}, databaseError("could not read pull request preview", errPreviewPhase)
	}
	return preview.State{
		Number: number, Phase: preview.Phase(phase), Generation: unsignedCounter(row.CandidateGeneration),
		Head: row.HeadSha.String, Reason: preview.Reason(row.Reason.String),
		Fence: work.Generation(unsignedCounter(row.ObservedFence)), ExpiresAt: row.ExpiresAt.Time,
	}, nil
}

func finishPullRequestParams(key sqlgen.LockPreviewPullParams, state preview.State) sqlgen.FinishPullRequestLookupParams {
	expires := pgtype.Timestamptz{}
	if state.Phase == preview.Active {
		expires = pgtype.Timestamptz{Time: state.ExpiresAt, Valid: true}
	}
	return sqlgen.FinishPullRequestLookupParams{
		OrgID: key.OrgID, GroupID: key.GroupID, Number: key.Number, Phase: previewPhases[state.Phase],
		CandidateGeneration: int64(state.Generation), HeadSha: optionalText(state.Head),
		Reason: optionalText(string(state.Reason)), ExpiresAt: expires, ObservedFence: int64(state.Fence),
	}
}

func optionalText(value string) pgtype.Text {
	return pgtype.Text{String: value, Valid: value != ""}
}

func validPullRequestNumber(number int) bool {
	return number > 0 && number <= math.MaxInt32
}
