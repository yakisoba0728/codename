package preview_test

import (
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/supply/preview"
	"github.com/codename-dev/codename/internal/platform/work"
)

// world replays random pull request histories while a worker executes the
// emitted intents late and out of order against the state of that moment.
type world struct {
	t         *testing.T
	rng       *rand.Rand
	policy    preview.Policy
	state     preview.State
	clock     time.Duration
	fence     work.Generation
	pending   []preview.Intent
	resources map[uint64]bool
	retired   []uint64
}

var heads = []string{firstHead, secondHead, "fedcba98fedcba98fedcba98fedcba98fedcba98"}

func (w *world) observation() preview.Observation {
	o := open(heads[w.rng.IntN(len(heads))], 0)
	switch w.rng.IntN(8) {
	case 0:
		closed(&o)
	case 1:
		fork(&o)
	case 2:
		deleted(&o)
	case 3:
		retarget(&o)
	}
	w.clock += time.Duration(1+w.rng.IntN(30)) * time.Minute
	o.At = epoch.Add(w.clock)
	if w.rng.IntN(6) == 0 && w.state.Fence != 0 {
		o.Fence = w.state.Fence - work.Generation(w.rng.IntN(int(min(3, w.state.Fence))))
	} else {
		w.fence++
		o.Fence = w.fence
	}
	return o
}

func (w *world) observe() {
	before, observed := w.state, w.observation()
	next, intent, err := w.policy.Observe(before, observed)
	if err != nil {
		if !errors.Is(err, preview.ErrStale) || observed.Fence > before.Fence || next != before || intent != (preview.Intent{}) {
			w.t.Fatalf("Observe(%+v, %+v) = %+v, %+v, %v", before, observed, next, intent, err)
		}
		return
	}
	if observed.HeadRepositoryID != observed.BaseRepositoryID && intent.Effect == preview.Deploy {
		w.t.Fatalf("fork observation %+v deployed %+v", observed, intent)
	}
	if !observed.Open && intent.Effect == preview.Deploy {
		w.t.Fatalf("closed observation %+v deployed %+v", observed, intent)
	}
	w.transition(before, next, intent)
}

func (w *world) expire() {
	before := w.state
	generation := uint64(w.rng.IntN(int(before.Generation) + 2))
	now := epoch.Add(w.clock + time.Duration(w.rng.IntN(120))*time.Minute)
	next, intent := preview.Expire(before, generation, now)
	if intent.Effect == preview.Retire && (generation != before.Generation || now.Before(before.ExpiresAt)) {
		w.t.Fatalf("Expire(%+v, %d, %v) retired %+v", before, generation, now, intent)
	}
	w.transition(before, next, intent)
}

func (w *world) transition(before, next preview.State, intent preview.Intent) {
	w.t.Helper()
	switch intent.Effect {
	case preview.Deploy:
		if next.Generation != before.Generation+1 || !preview.Current(next, intent) {
			w.t.Fatalf("deploy %+v from %+v to %+v", intent, before, next)
		}
		for _, generation := range w.retired {
			if preview.Removes(preview.Intent{Effect: preview.Retire, Number: 7, Generation: generation}, 7, intent.Generation) {
				w.t.Fatalf("earlier retirement %d reaches new candidate %+v", generation, intent)
			}
		}
	case preview.Retire:
		if before.Phase != preview.Active || next.Phase != preview.Retired || intent.Generation != before.Generation || next.Generation != before.Generation {
			w.t.Fatalf("retire %+v from %+v to %+v", intent, before, next)
		}
		w.retired = append(w.retired, intent.Generation)
	case preview.NoEffect:
		if next.Generation != before.Generation || next.Head != before.Head || next.Phase == preview.Active && before.Phase != preview.Active {
			w.t.Fatalf("no-effect transition changed the candidate: %+v to %+v", before, next)
		}
	}
	if next.Phase == preview.Active && next.Generation == 0 {
		w.t.Fatalf("active preview without a candidate: %+v", next)
	}
	w.state = next
	if intent.Effect != preview.NoEffect {
		w.pending = append(w.pending, intent)
	}
}

func (w *world) execute() {
	if len(w.pending) == 0 {
		return
	}
	i := w.rng.IntN(len(w.pending))
	intent := w.pending[i]
	w.pending = append(w.pending[:i], w.pending[i+1:]...)
	if intent.Effect == preview.Deploy {
		if preview.Current(w.state, intent) {
			w.resources[intent.Generation] = true
		}
		return
	}
	for generation := range w.resources {
		if preview.Removes(intent, 7, generation) {
			delete(w.resources, generation)
		}
	}
}

func TestPropertyLateWorkNeverRemovesTheNewestCandidate(t *testing.T) {
	for seed := range uint64(3000) {
		w := &world{t: t, rng: rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15)), policy: mustPolicy(preview.MinTTL),
			resources: map[uint64]bool{}}
		for range 60 {
			switch w.rng.IntN(4) {
			case 0, 1:
				w.observe()
			case 2:
				w.expire()
			default:
				w.execute()
			}
		}
		for len(w.pending) > 0 {
			w.execute()
		}
		for generation := range w.resources {
			if generation > w.state.Generation {
				t.Fatalf("seed %d: resource of future generation %d in %+v", seed, generation, w.state)
			}
		}
		live := w.resources[w.state.Generation]
		if w.state.Phase == preview.Active && !live {
			t.Fatalf("seed %d: newest candidate %+v was removed or never deployed: %v", seed, w.state, w.resources)
		}
		if w.state.Phase != preview.Active && len(w.resources) != 0 {
			t.Fatalf("seed %d: retired preview %+v left resources %v", seed, w.state, w.resources)
		}
	}
}
