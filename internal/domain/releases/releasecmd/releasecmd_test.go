package releasecmd

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/domain/releases"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

var (
	org, app, revision    = work.ID{1}, work.ID{2}, work.ID{3}
	first, second         = work.ID{4}, work.ID{5}
	earlier, current      = work.ID{6}, work.ID{7}
	migrate               = Command{Argv: []string{"/app/migrate", "--to", "latest"}}
	idempotentMigrate     = Command{Argv: migrate.Argv, Idempotent: true}
	migrateDigest, digErr = migrate.Digest()
)

func ledger(command Command, phases ...Phase) Ledger {
	l := Ledger{Organization: org, Application: app, Revision: revision}
	for index, phase := range phases {
		number := uint64(index) + 1
		l.Runs = append(l.Runs, Run{Number: number, ID: work.ReleaseRunID(org, app, revision, number),
			Operation: earlier, Placement: first, Digest: migrateDigest, Idempotent: command.Idempotent, Phase: phase})
	}
	return l
}

func decide(t *testing.T, l Ledger, request Request) Decision {
	t.Helper()
	decision, err := l.Decide(request)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	return decision
}

func TestFirstRunUsesTheDeterministicRunIDOfItsLedgerPosition(t *testing.T) {
	if digErr != nil {
		t.Fatal(digErr)
	}
	request := Request{Operation: current, Placement: first, Command: migrate}
	decision := decide(t, ledger(migrate), request)
	want := Run{Number: 1, ID: work.ReleaseRunID(org, app, revision, 1), Operation: current, Placement: first,
		Digest: migrateDigest, Phase: Pending}
	if decision.Action != Start || decision.Run != want || decision.Gate() != Wait {
		t.Fatalf("first run = %+v (gate %v), want start of %+v", decision, decision.Gate(), want)
	}
	if again := decide(t, ledger(migrate), request); again != decision {
		t.Fatalf("the same ledger decided %+v, then %+v", decision, again)
	}
}

func TestSucceededRunIsSkippedAndShownByItsRunID(t *testing.T) {
	l := ledger(migrate, Failed, Succeeded)
	decision := decide(t, l, Request{Operation: current, Placement: second, Command: migrate})
	if decision.Action != Skip || decision.Run != l.Runs[1] || decision.Gate() != Open {
		t.Fatalf("redeploy after success = %+v (gate %v)", decision, decision.Gate())
	}
}

func TestFailedRunRetriesOnlyWhenIdempotentOnTheSamePlacement(t *testing.T) {
	retried := decide(t, ledger(idempotentMigrate, Failed), Request{Operation: current, Placement: first, Command: idempotentMigrate})
	if retried.Action != Retry || retried.Run.ID != work.ReleaseRunID(org, app, revision, 1) ||
		retried.Run.Operation != earlier || retried.Run.Phase != Pending || retried.Gate() != Wait {
		t.Fatalf("idempotent retry = %+v", retried)
	}
	for name, test := range map[string]struct {
		command   Command
		placement work.ID
	}{
		"not idempotent":  {migrate, first},
		"other placement": {idempotentMigrate, second},
	} {
		decision := decide(t, ledger(test.command, Failed), Request{Operation: current, Placement: test.placement, Command: test.command})
		if decision.Action != Block || decision.Gate() != Stop {
			t.Errorf("%s: failed run decided %+v (gate %v), want block without a route switch", name, decision, decision.Gate())
		}
	}
}

func TestExplicitRerunStartsANewRunWithANewRunID(t *testing.T) {
	for _, phase := range []Phase{Succeeded, Failed, Unknown} {
		decision := decide(t, ledger(migrate, phase), Request{Operation: current, Placement: second, Command: migrate, Explicit: true})
		if decision.Action != Start || decision.Run.Number != 2 || decision.Run.Placement != second ||
			decision.Run.ID != work.ReleaseRunID(org, app, revision, 2) {
			t.Errorf("explicit re-run after %s = %+v", phase, decision)
		}
	}
}

func TestUnconfirmedResultHoldsWithoutRouteSwitch(t *testing.T) {
	for _, phase := range []Phase{Unknown, Pending} {
		l := ledger(idempotentMigrate, phase)
		decision := decide(t, l, Request{Operation: current, Placement: first, Command: idempotentMigrate})
		if decision.Action != Await || decision.Run != l.Runs[0] || decision.Gate() != Hold {
			t.Errorf("latest %s run decided %+v (gate %v), want hold", phase, decision, decision.Gate())
		}
	}
}

func TestSettledRunGatesTheRouteSwitch(t *testing.T) {
	for result, gate := range map[Phase]Gate{Succeeded: Open, Failed: Stop, Unknown: Hold} {
		run := Run{Phase: Pending}
		if run.Gate() != Wait {
			t.Fatalf("pending run opened gate %v", run.Gate())
		}
		if err := run.Settle(result); err != nil || run.Gate() != gate {
			t.Errorf("settled %s: gate %v, err %v; want %v", result, run.Gate(), err, gate)
		}
		if err := run.Settle(result); err != nil {
			t.Errorf("replayed %s: %v", result, err)
		}
	}
	late := Run{Phase: Unknown}
	if err := late.Settle(Failed); err != nil || late.Gate() != Stop {
		t.Fatalf("late receipt after unknown: %+v, %v", late, err)
	}
	for _, settled := range []Run{{Phase: Succeeded}, {Phase: Failed}} {
		if err := settled.Settle(Unknown); !errors.Is(err, errcode.WORK001) {
			t.Errorf("%s run accepted another result: %v", settled.Phase, err)
		}
	}
	if err := (&Run{Phase: Pending}).Settle(Pending); !errors.Is(err, errcode.RUN002) {
		t.Fatalf("pending accepted as a result: %v", err)
	}
}

func TestOnlyAFailedIdempotentRunReturnsToPending(t *testing.T) {
	for _, run := range []Run{{Phase: Failed, Idempotent: true}, {Phase: Pending}} {
		if err := run.Advance(Pending); err != nil || run.Phase != Pending {
			t.Errorf("retry of %+v: %v", run, err)
		}
	}
	for _, run := range []Run{{Phase: Failed}, {Phase: Succeeded, Idempotent: true}, {Phase: Unknown, Idempotent: true}} {
		if err := run.Advance(Pending); !errors.Is(err, errcode.WORK001) {
			t.Errorf("retry of %+v: %v", run, err)
		}
	}
	run := Run{Phase: Pending}
	if err := run.Advance(Failed); err != nil || run.Phase != Failed {
		t.Fatalf("settle through advance: %+v, %v", run, err)
	}
}

func TestLedgerOfAnotherRevisionOrCommandIsRefused(t *testing.T) {
	request := Request{Operation: current, Placement: first, Command: migrate}
	renumbered := ledger(migrate, Succeeded)
	renumbered.Runs[0].Number = 2
	foreign := ledger(migrate, Succeeded)
	foreign.Revision = work.ID{9}
	for name, test := range map[string]struct {
		ledger  Ledger
		request Request
		want    errcode.Code
	}{
		"gap in run numbers":  {renumbered, request, errcode.RUN002},
		"other revision ID":   {foreign, request, errcode.RUN002},
		"changed command":     {ledger(migrate, Failed), Request{Operation: current, Placement: first, Command: Command{Argv: []string{"/app/seed"}}}, errcode.WORK001},
		"changed idempotency": {ledger(migrate, Failed), Request{Operation: current, Placement: first, Command: idempotentMigrate}, errcode.WORK001},
		"no operation":        {ledger(migrate), Request{Placement: first, Command: migrate}, errcode.RUN002},
		"empty argv":          {ledger(migrate), Request{Operation: current, Placement: first}, errcode.REQ006},
	} {
		if _, err := test.ledger.Decide(test.request); !errors.Is(err, test.want) {
			t.Errorf("%s: err %v, want %s", name, err, test.want)
		}
	}
}

func TestCommandDigestBindsEachArgument(t *testing.T) {
	joined, err := Command{Argv: []string{"/app/migrate --to", "latest"}}.Digest()
	if err != nil || joined == migrateDigest {
		t.Fatalf("argument boundaries collapsed: %v", err)
	}
	for name, argv := range map[string][]string{
		"empty argument": {"/app/migrate", ""},
		"NUL":            {"/app/migrate\x00"},
		"too long":       {strings.Repeat("a", maxArgumentRunes+1)},
		"too many":       make([]string, maxArguments+1),
	} {
		if _, err := (Command{Argv: argv}).Digest(); !errors.Is(err, errcode.REQ006) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTargetIsTheFirstPlacementAndRestartRunsNothing(t *testing.T) {
	plan := releases.Plan{Deployments: []releases.Deployment{
		{PlacementID: first, Revision: releases.Revision{ID: revision}},
		{PlacementID: second, Revision: releases.Revision{ID: revision}},
	}}
	if placement, rev, ok := Target(plan); !ok || placement != first || rev != revision {
		t.Fatalf("target = %v %v %v", placement, rev, ok)
	}
	plan.Restart = true
	if _, _, ok := Target(plan); ok {
		t.Fatal("a restart targeted a release command")
	}
}

func TestOnlyARunningDecisionAddsAReviewedStep(t *testing.T) {
	failed := ledger(idempotentMigrate, Failed)
	retry := decide(t, failed, Request{Operation: current, Placement: first, Command: idempotentMigrate})
	rerun := decide(t, failed, Request{Operation: current, Placement: first, Command: idempotentMigrate, Explicit: true})
	retryStep, retries := retry.Step()
	rerunStep, reruns := rerun.Step()
	if !retries || !reruns || retryStep.Stage != deploy.ReleaseCommand || retryStep.EffectDigest == rerunStep.EffectDigest {
		t.Fatalf("retry step %+v (%v), explicit re-run step %+v (%v)", retryStep, retries, rerunStep, reruns)
	}
	review, err := deploy.Analyze(deploy.Vector{}, deploy.Vector{}, []deploy.Step{
		{Stage: deploy.Prepare, EffectDigest: work.Digest{1}}, rerunStep,
	})
	if err != nil || review.Risk != model.RiskSensitive {
		t.Fatalf("explicit re-run review risk %s: %v", review.Risk, err)
	}
	for _, phases := range [][]Phase{{Succeeded}, {Unknown}} {
		decision := decide(t, ledger(migrate, phases...), Request{Operation: current, Placement: first, Command: migrate})
		if step, ok := decision.Step(); ok {
			t.Errorf("%v decision added step %+v", decision.Action, step)
		}
	}
	if step, ok := decide(t, ledger(migrate, Failed), Request{Operation: current, Placement: first, Command: migrate}).Step(); ok {
		t.Errorf("blocked decision added step %+v", step)
	}
}

func TestRecordAppendsStartedRunsAndAdvancesStoredRuns(t *testing.T) {
	l := ledger(idempotentMigrate)
	start := decide(t, l, Request{Operation: current, Placement: first, Command: idempotentMigrate})
	noDigest := start.Run
	noDigest.Digest = work.Digest{}
	if err := l.Record(noDigest); !errors.Is(err, errcode.RUN002) || len(l.Runs) != 0 {
		t.Fatalf("recorded a run without a command digest: %+v, %v", l.Runs, err)
	}
	if err := l.Record(start.Run); err != nil || len(l.Runs) != 1 || l.Runs[0] != start.Run {
		t.Fatalf("record start: %+v, %v", l.Runs, err)
	}
	settled := start.Run
	settled.Phase = Failed
	if err := l.Record(settled); err != nil || l.Runs[0].Phase != Failed {
		t.Fatalf("record failure: %+v, %v", l.Runs, err)
	}
	retry := decide(t, l, Request{Operation: current, Placement: first, Command: idempotentMigrate})
	if err := l.Record(retry.Run); err != nil || l.Runs[0].Phase != Pending || len(l.Runs) != 1 {
		t.Fatalf("record retry: %+v, %v", l.Runs, err)
	}
	moved := retry.Run
	moved.Placement, moved.Phase = second, Succeeded
	wrongID := start.Run
	wrongID.Number, wrongID.ID = 2, work.ID{9}
	settledStart := start.Run
	settledStart.Number, settledStart.ID, settledStart.Phase = 2, work.ReleaseRunID(org, app, revision, 2), Succeeded
	succeeded := retry.Run
	succeeded.Phase = Succeeded
	if err := l.Record(succeeded); err != nil {
		t.Fatalf("record success: %v", err)
	}
	rerun := succeeded
	rerun.Phase = Pending
	for name, run := range map[string]Run{
		"changed placement":      moved,
		"foreign run ID":         wrongID,
		"start with a result":    settledStart,
		"gap in run numbers":     {Number: 3, Phase: Pending},
		"pending after a result": rerun,
	} {
		before := slices.Clone(l.Runs)
		if err := l.Record(run); err == nil || !slices.Equal(l.Runs, before) {
			t.Errorf("%s: recorded %+v (err %v)", name, l.Runs, err)
		}
	}
}
