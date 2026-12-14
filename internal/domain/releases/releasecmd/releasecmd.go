// Package releasecmd decides when a release runs its release command before
// the route switch, from the run ledger of the application revision
// (F-DEP-006, D-055 5).
package releasecmd

import (
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/domain/releases"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

// Limits of ReleaseCommandSpec.command in the published contract.
const (
	maxArguments     = 64
	maxArgumentRunes = 2048
)

// Command is the approved release command of an application revision.
type Command struct {
	Argv       []string
	Idempotent bool
}

// Digest identifies the argv that the plan shows and the node runs.
func (c Command) Digest() (work.Digest, error) {
	if len(c.Argv) == 0 || len(c.Argv) > maxArguments {
		return work.Digest{}, errcode.REQ006
	}
	hash := sha256.New()
	hash.Write([]byte("codename/release-command/argv/v1\x00"))
	var size [4]byte
	for _, argument := range c.Argv {
		if argument == "" || utf8.RuneCountInString(argument) > maxArgumentRunes ||
			!utf8.ValidString(argument) || strings.ContainsRune(argument, 0) {
			return work.Digest{}, errcode.REQ006
		}
		binary.BigEndian.PutUint32(size[:], uint32(len(argument)))
		hash.Write(size[:])
		hash.Write([]byte(argument))
	}
	return work.Digest(hash.Sum(nil)), nil
}

// Target returns where a release runs its command: the first placement of
// the plan, which lists placements by priority, and that placement's
// revision. A restart runs no release command.
func Target(plan releases.Plan) (placement, revision work.ID, ok bool) {
	if plan.Restart || len(plan.Deployments) == 0 {
		return work.ID{}, work.ID{}, false
	}
	first := plan.Deployments[0]
	return first.PlacementID, first.Revision.ID, true
}

// Phase is the stored phase of a run (release_command_runs.phase).
type Phase string

const (
	Pending   Phase = "Pending"
	Succeeded Phase = "Succeeded"
	Failed    Phase = "Failed"
	Unknown   Phase = "ResultUnknown"
)

func (p Phase) valid() bool {
	return p == Pending || p == Succeeded || p == Failed || p == Unknown
}

// Run is one entry of the ledger. Operation is the operation that started the
// run; a retry under the same run ID keeps it.
type Run struct {
	Number     uint64
	ID         work.ID
	Operation  work.ID
	Placement  work.ID
	Digest     work.Digest
	Idempotent bool
	Phase      Phase
}

// Settle records the result that the receipt or the result check
// established. A late receipt may still settle a run whose result was unknown.
func (r *Run) Settle(result Phase) error {
	if result != Succeeded && result != Failed && result != Unknown {
		return errcode.RUN002
	}
	switch {
	case r.Phase == result:
		return nil
	case r.Phase == Pending, r.Phase == Unknown && result != Unknown:
		r.Phase = result
		return nil
	}
	return errcode.WORK001
}

// Advance moves a stored run to the phase that a decision or a result gives
// it. Only a retry returns a run to Pending: a failed idempotent run.
func (r *Run) Advance(next Phase) error {
	if next != Pending {
		return r.Settle(next)
	}
	if r.Phase != Pending && (r.Phase != Failed || !r.Idempotent) {
		return errcode.WORK001
	}
	r.Phase = Pending
	return nil
}

// Gate is what the rollout does at its route switch.
type Gate uint8

const (
	// Wait keeps the route until the run settles.
	Wait Gate = iota + 1
	// Open lets the route switch.
	Open
	// Stop ends the release without switching the route.
	Stop
	// Hold keeps the route and holds the operation with result-unknown.
	Hold
)

// Gate maps a run's phase to the route switch.
func (r Run) Gate() Gate {
	switch r.Phase {
	case Succeeded:
		return Open
	case Failed:
		return Stop
	case Unknown:
		return Hold
	case Pending:
	}
	return Wait
}

// Ledger holds the runs of one application revision in run-number order.
type Ledger struct {
	Organization work.ID
	Application  work.ID
	Revision     work.ID
	Runs         []Run
}

// Request is what a release asks of the ledger when it starts its rollout.
type Request struct {
	Operation work.ID
	// Placement is the placement Target returned for the release.
	Placement work.ID
	Command   Command
	// Explicit marks the sensitive explicit re-run plan, which starts a new
	// run under the next run number.
	Explicit bool
}

type Action uint8

const (
	// Start runs the command as a new run.
	Start Action = iota + 1
	// Retry runs the latest failed run again under its run ID.
	Retry
	// Skip runs nothing because the latest run succeeded.
	Skip
	// Block runs nothing because the latest run failed and only an explicit
	// re-run plan may run the command again.
	Block
	// Await runs nothing because the latest run has no confirmed result.
	Await
)

// Decision is the ledger's answer. Run is the run to execute for Start and
// Retry, and otherwise the latest run, whose ID the plan shows.
type Decision struct {
	Action Action
	Run    Run
}

// Gate maps the decision to the route switch before anything runs.
func (d Decision) Gate() Gate {
	switch d.Action {
	case Skip:
		return Open
	case Block:
		return Stop
	case Await:
		return Hold
	case Start, Retry:
	}
	return Wait
}

// Step returns the plan step that runs the decided command, bound to its run
// ID, placement and command digest, which the review shows. A decision that
// runs nothing has no step, so a redeploy of the same revision keeps its risk.
func (d Decision) Step() (deploy.Step, bool) {
	if d.Action != Start && d.Action != Retry {
		return deploy.Step{}, false
	}
	preimage := append([]byte("codename/release-command/step/v1\x00"), d.Run.ID[:]...)
	preimage = append(preimage, d.Run.Placement[:]...)
	preimage = append(preimage, d.Run.Digest[:]...)
	return deploy.Step{Stage: deploy.ReleaseCommand, EffectDigest: sha256.Sum256(preimage)}, true
}

// Decide applies D-055 5: a revision runs its command once, a new release of
// the same revision skips a succeeded run, retries a failed run only when the
// command is idempotent and the run's placement still comes first, and holds
// on a run without a confirmed result.
func (l Ledger) Decide(request Request) (Decision, error) {
	digest, err := request.Command.Digest()
	if err != nil {
		return Decision{}, err
	}
	if l.Organization == (work.ID{}) || l.Application == (work.ID{}) || l.Revision == (work.ID{}) ||
		request.Operation == (work.ID{}) || request.Placement == (work.ID{}) {
		return Decision{}, errcode.RUN002
	}
	if err := l.validate(digest, request.Command.Idempotent); err != nil {
		return Decision{}, err
	}
	if len(l.Runs) == 0 || request.Explicit {
		number := uint64(len(l.Runs)) + 1
		return Decision{Action: Start, Run: Run{
			Number: number, ID: work.ReleaseRunID(l.Organization, l.Application, l.Revision, number),
			Operation: request.Operation, Placement: request.Placement, Digest: digest,
			Idempotent: request.Command.Idempotent, Phase: Pending,
		}}, nil
	}
	latest := l.Runs[len(l.Runs)-1]
	switch latest.Phase {
	case Succeeded:
		return Decision{Action: Skip, Run: latest}, nil
	case Failed:
		if latest.Placement == request.Placement && latest.Advance(Pending) == nil {
			return Decision{Action: Retry, Run: latest}, nil
		}
		return Decision{Action: Block, Run: latest}, nil
	case Pending, Unknown:
		// A pending run that an earlier operation left behind has no result either.
	}
	return Decision{Action: Await, Run: latest}, nil
}

// Record applies a run that Decide returned or that a result settled. The
// next run number appends a started run; an existing number advances that
// run, whose other fields stay as stored.
func (l *Ledger) Record(run Run) error {
	count := uint64(len(l.Runs))
	if run.Number == count+1 {
		next := *l
		next.Runs = append(slices.Clone(l.Runs), run)
		if run.Phase != Pending {
			return errcode.WORK001
		}
		if err := next.validate(run.Digest, run.Idempotent); err != nil {
			return err
		}
		*l = next
		return nil
	}
	if run.Number == 0 || run.Number > count {
		return errcode.WORK001
	}
	stored := &l.Runs[run.Number-1]
	unchanged := run
	unchanged.Phase = stored.Phase
	if unchanged != *stored {
		return errcode.WORK001
	}
	return stored.Advance(run.Phase)
}

// validate checks that the ledger is the one of this revision: consecutive
// run numbers with their derived IDs, and the revision's single command.
func (l Ledger) validate(digest work.Digest, idempotent bool) error {
	for index, run := range l.Runs {
		number := uint64(index) + 1
		if run.Number != number || run.ID != work.ReleaseRunID(l.Organization, l.Application, l.Revision, number) ||
			run.Operation == (work.ID{}) || run.Placement == (work.ID{}) || run.Digest == (work.Digest{}) || !run.Phase.valid() {
			return errcode.RUN002
		}
		if run.Digest != digest || run.Idempotent != idempotent {
			return errcode.WORK001
		}
	}
	return nil
}
