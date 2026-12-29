package postgres

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
)

func TestLogPageLive(t *testing.T) {
	ctx, worker := openWorkFixture(t)
	page := ports.LogPage{
		Organization:    scopeA.Ref().OrganizationID,
		Agent:           workID("00000000-0000-4000-8000-0000000000a6"),
		Epoch:           workID("00000000-0000-4000-8000-000000000721"),
		TrustGeneration: 1, Start: 0, End: 1,
		Entries: []ports.LogLine{{
			Application: workID("00000000-0000-4000-8000-0000000000a8"),
			ObservedAt:  time.Now(), SafeText: "fixture ready", Kind: "runtime",
		}},
	}
	requireOK(t, worker.CommitLogPage(ctx, page))
	requireOK(t, worker.CommitLogPage(ctx, page))
	gap := page
	gap.Entries, gap.GapReason, gap.Start, gap.End = nil, "spool-limit", 2, 4
	if err := worker.CommitLogPage(ctx, gap); !errors.Is(err, errcode.REQ006) {
		t.Fatalf("out-of-order page was accepted: %v", err)
	}
	gap.Start = 1
	gap.End = 3
	requireOK(t, worker.CommitLogPage(ctx, gap))
	gap.Start, gap.End = 3, 4
	requireOK(t, worker.CommitLogPage(ctx, gap))
	requireOK(t, worker.CommitLogPage(ctx, gap))
	page.Start, page.End = 4, 5
	page.Entries[0].Application = ports.ID{9}
	if err := worker.CommitLogPage(ctx, page); err == nil {
		t.Fatal("page for a missing application was accepted")
	}
	page.Start, page.End = 0, 1
	page.TrustGeneration++
	if err := worker.CommitLogPage(ctx, page); !errors.Is(err, errcode.AGENT003) {
		t.Fatalf("wrong trust generation was accepted: %v", err)
	}
	requireOK(t, worker.inWorkerTx(ctx, page.Organization, func(tx pgx.Tx, _ *sqlgen.Queries) error {
		var next, lines, gaps int
		err := tx.QueryRow(ctx, `SELECT next_offset,
			(SELECT count(*) FROM logs WHERE org_id = $1 AND agent_id = $2 AND spool_epoch = $3),
			(SELECT count(*) FROM log_gaps WHERE org_id = $1 AND agent_id = $2 AND spool_epoch = $3)
			FROM log_spool_offsets WHERE org_id = $1 AND agent_id = $2 AND spool_epoch = $3`,
			postgresID(page.Organization), postgresID(page.Agent), postgresID(page.Epoch)).Scan(&next, &lines, &gaps)
		if err == nil && (next != 4 || lines != 1 || gaps != 1) {
			t.Fatalf("invalid committed replay state: cursor=%d records=%d gaps=%d", next, lines, gaps)
		}
		return err
	}))
}

func TestLogPageRejectsInvalidShape(t *testing.T) {
	store := &Store{}
	if err := store.CommitLogPage(context.Background(), ports.LogPage{}); !errors.Is(err, errcode.REQ006) {
		t.Fatalf("invalid log page: %v", err)
	}
}

func TestLogPageReplaySkipsCommittedPrefixAndRollsBackInvalidSuffix(t *testing.T) {
	ctx, worker := openWorkFixture(t)
	at := time.Now().UTC().Truncate(time.Microsecond)
	line := func(text string) ports.LogLine {
		return ports.LogLine{Application: workID(applicationA), Kind: "runtime", SafeText: text, ObservedAt: at}
	}
	page := ports.LogPage{
		Organization: scopeA.Ref().OrganizationID, TrustGeneration: 1,
		Agent: workID("00000000-0000-4000-8000-0000000000a6"),
		Epoch: workID("00000000-0000-4000-8000-000000000723"),
		End:   1, Entries: []ports.LogLine{line("one")},
	}
	requireOK(t, worker.CommitLogPage(ctx, page))
	page.End, page.Entries = 3, []ports.LogLine{line("replayed"), line("two"), line("three")}
	page.Entries[2].Operation = ports.ID{9}
	if err := worker.CommitLogPage(ctx, page); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing operation in a mixed page: %v", err)
	}
	page.Entries[1].SafeText, page.Entries[2].Operation = "retried", ports.ID{}
	requireOK(t, worker.CommitLogPage(ctx, page))
	requireOK(t, worker.CommitLogPage(ctx, page))
	requireOK(t, worker.inWorkerTx(ctx, page.Organization, func(tx pgx.Tx, _ *sqlgen.Queries) error {
		var next int64
		var texts []string
		var offsets []int64
		err := tx.QueryRow(ctx, `SELECT c.next_offset, array_agg(l.safe_text ORDER BY l.id),
			array_agg(l.spool_offset::bigint ORDER BY l.id)
			FROM log_spool_offsets c JOIN logs l USING (org_id,agent_id,spool_epoch)
			WHERE c.org_id=$1 AND c.agent_id=$2 AND c.spool_epoch=$3 GROUP BY c.next_offset`,
			postgresID(page.Organization), postgresID(page.Agent), postgresID(page.Epoch)).Scan(&next, &texts, &offsets)
		if err == nil && (next != 3 || !slices.Equal(texts, []string{"one", "retried", "three"}) ||
			!slices.Equal(offsets, []int64{0, 1, 2})) {
			t.Errorf("cursor %d, texts %v, offsets %v", next, texts, offsets)
		}
		return err
	}))
}

func TestLogGapScopeAndResumeLive(t *testing.T) {
	ctx, worker := openWorkFixture(t)
	scope := scopeA.Ref()
	scope.ProjectID, scope.EnvironmentID = workID(projectA), workID(environmentA)
	app := workID(applicationA)
	at := time.Now().UTC().Truncate(time.Microsecond)
	page := ports.LogPage{
		Organization: scope.OrganizationID, TrustGeneration: 1,
		Agent: workID("00000000-0000-4000-8000-0000000000a6"),
		Epoch: workID("00000000-0000-4000-8000-000000000722"),
	}
	// Only the second gap has a log on each side to establish its scope.
	for _, text := range []string{"first", "second"} {
		page.Start, page.End = page.End, page.End+1
		page.Entries, page.GapReason = nil, "spool-limit"
		requireOK(t, worker.CommitLogPage(ctx, page))
		page.Start, page.End = page.End, page.End+1
		page.Entries = []ports.LogLine{{Application: app, ObservedAt: at, Kind: "runtime", SafeText: text}}
		page.GapReason = ""
		requireOK(t, worker.CommitLogPage(ctx, page))
	}

	_, api := openFixture(t, API)
	history := &IdentityStore{store: api, installation: scope.InstallationID}
	filter := ports.StreamFilter{Target: ports.StreamTarget{Scope: scope, Application: app},
		IncludeLogs: true, From: at, Until: at.Add(time.Nanosecond)}
	bounds, err := history.Bounds(ctx, filter)
	requireOK(t, err)
	first, err := history.NextStreamEntry(ctx, filter, bounds.Floor, bounds.Head)
	requireOK(t, err)
	if first.GapReason != "" || first.SafeText != "first" {
		t.Fatalf("attributed a leading gap without a known scope: %+v", first)
	}
	gap, err := history.NextStreamEntry(ctx, filter, first.Position, bounds.Head)
	requireOK(t, err)
	if gap.GapReason != "spool-limit" || gap.SafeText != "" || gap.Position <= first.Position {
		t.Fatalf("missing scoped gap after first log: %+v", gap)
	}
	last, err := history.NextStreamEntry(ctx, filter, gap.Position, bounds.Head)
	requireOK(t, err)
	if last.GapReason != "" || last.SafeText != "second" || last.Position != bounds.Head || last.Position <= gap.Position {
		t.Fatalf("wrong log after gap cursor: %+v", last)
	}
	filter.From, filter.Until = at.Add(time.Nanosecond), at.Add(time.Microsecond)
	empty, err := history.Bounds(ctx, filter)
	requireOK(t, err)
	if empty != (ports.StreamBounds{}) {
		t.Fatalf("logs before a fractional lower bound were included: %+v", empty)
	}
	if _, err := history.NextStreamEntry(ctx, filter, 0, bounds.Head); !errors.Is(err, io.EOF) {
		t.Fatalf("read before a fractional lower bound: %v", err)
	}
}
