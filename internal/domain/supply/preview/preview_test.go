package preview_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/supply/preview"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	repository = int64(34)
	branch     = "main"
	firstHead  = "1234567812345678123456781234567812345678"
	secondHead = "abcdefababcdefababcdefababcdefababcdefab"
)

var (
	epoch  = time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)
	policy = mustPolicy(preview.DefaultTTL)
)

func mustPolicy(ttl time.Duration) preview.Policy {
	p, err := preview.NewPolicy(repository, branch, ttl)
	if err != nil {
		panic(err)
	}
	return p
}

func open(head string, minute int) preview.Observation {
	return preview.Observation{
		Fence: work.Generation(10 + minute), Number: 7, Open: true, BaseRepositoryID: repository, HeadRepositoryID: repository,
		BaseBranch: branch, Head: head, At: epoch.Add(time.Duration(minute) * time.Minute),
	}
}

func with(o preview.Observation, change func(*preview.Observation)) preview.Observation {
	change(&o)
	return o
}

func closed(o *preview.Observation)   { o.Open = false }
func fork(o *preview.Observation)     { o.HeadRepositoryID = 99 }
func deleted(o *preview.Observation)  { o.HeadRepositoryID = 0 }
func retarget(o *preview.Observation) { o.BaseBranch = "release" }

func active(generation uint64, head string) preview.State {
	return preview.State{Number: 7, Phase: preview.Active, Generation: generation, Head: head,
		Fence: 10, ExpiresAt: epoch.Add(preview.DefaultTTL)}
}

func retired(generation uint64, head string, reason preview.Reason) preview.State {
	s := active(generation, head)
	s.Phase, s.Reason = preview.Retired, reason
	return s
}

func TestNewPolicy(t *testing.T) {
	for _, tc := range []struct {
		name       string
		repository int64
		branch     string
		ttl        time.Duration
		valid      bool
	}{
		{"default", repository, branch, preview.DefaultTTL, true},
		{"minimum", repository, branch, preview.MinTTL, true},
		{"maximum", repository, branch, preview.MaxTTL, true},
		{"below minimum", repository, branch, preview.MinTTL - time.Second, false},
		{"above maximum", repository, branch, preview.MaxTTL + time.Second, false},
		{"no repository", 0, branch, preview.DefaultTTL, false},
		{"negative repository", -1, branch, preview.DefaultTTL, false},
		{"no branch", repository, "", preview.DefaultTTL, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := preview.NewPolicy(tc.repository, tc.branch, tc.ttl)
			if tc.valid != (err == nil) || err != nil && !errors.Is(err, preview.ErrPolicy) {
				t.Fatalf("NewPolicy() error = %v, want valid %t", err, tc.valid)
			}
		})
	}
}

func TestObserveTransitions(t *testing.T) {
	deploy := func(generation uint64, head string) preview.Intent {
		return preview.Intent{Effect: preview.Deploy, Number: 7, Generation: generation, Head: head}
	}
	retire := func(generation uint64, reason preview.Reason) preview.Intent {
		return preview.Intent{Effect: preview.Retire, Number: 7, Generation: generation, Reason: reason}
	}
	refuse := func(reason preview.Reason) preview.Intent { return preview.Intent{Number: 7, Reason: reason} }
	for _, tc := range []struct {
		name       string
		state      preview.State
		observed   preview.Observation
		phase      preview.Phase
		generation uint64
		reason     preview.Reason
		intent     preview.Intent
	}{
		{"opened", preview.State{}, open(firstHead, 1), preview.Active, 1, "", deploy(1, firstHead)},
		{"same head again", active(1, firstHead), open(firstHead, 1), preview.Active, 1, "", refuse("")},
		{"synchronize", active(1, firstHead), open(secondHead, 1), preview.Active, 2, "", deploy(2, secondHead)},
		{"closed", active(3, firstHead), with(open(firstHead, 1), closed), preview.Retired, 3, preview.Closed, retire(3, preview.Closed)},
		{"head repository deleted", active(3, firstHead), with(open(firstHead, 1), deleted), preview.Retired, 3, preview.Fork, retire(3, preview.Fork)},
		{"base retargeted", active(3, firstHead), with(open(firstHead, 1), retarget), preview.Retired, 3, preview.BaseBranch, retire(3, preview.BaseBranch)},
		{"reopened with same head", retired(3, firstHead, preview.Closed), open(firstHead, 1), preview.Active, 4, "", deploy(4, firstHead)},
		{"base restored", retired(3, firstHead, preview.BaseBranch), open(firstHead, 1), preview.Active, 4, "", deploy(4, firstHead)},
		{"expired same head", retired(3, firstHead, preview.Expired), open(firstHead, 1), preview.Retired, 3, preview.Expired, refuse("")},
		{"expired new head", retired(3, firstHead, preview.Expired), open(secondHead, 1), preview.Active, 4, "", deploy(4, secondHead)},
		{"expired then closed", retired(3, firstHead, preview.Expired), with(open(firstHead, 1), closed), preview.Retired, 3, preview.Closed, refuse(preview.Closed)},
		{"closed again", retired(3, firstHead, preview.Closed), with(open(firstHead, 1), closed), preview.Retired, 3, preview.Closed, refuse(preview.Closed)},
		{"fork opened", preview.State{}, with(open(firstHead, 1), fork), preview.Absent, 0, "", refuse(preview.Fork)},
		{"opened against another base", preview.State{}, with(open(firstHead, 1), retarget), preview.Absent, 0, "", refuse(preview.BaseBranch)},
		{"closed before any candidate", preview.State{}, with(open(firstHead, 1), closed), preview.Absent, 0, "", refuse(preview.Closed)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next, intent, err := policy.Observe(tc.state, tc.observed)
			if err != nil {
				t.Fatalf("Observe() error = %v", err)
			}
			if next.Phase != tc.phase || next.Generation != tc.generation || next.Reason != tc.reason || intent != tc.intent {
				t.Fatalf("Observe() = %+v, %+v; want phase %d generation %d reason %q intent %+v",
					next, intent, tc.phase, tc.generation, tc.reason, tc.intent)
			}
			assertRecorded(t, tc.state, tc.observed, next, intent)
		})
	}
}

func assertRecorded(t *testing.T, before preview.State, observed preview.Observation, next preview.State, intent preview.Intent) {
	t.Helper()
	if next.Number != observed.Number || next.Fence != observed.Fence {
		t.Fatalf("Observe() did not record the observation: %+v", next)
	}
	if intent.Effect == preview.Deploy && (!next.ExpiresAt.Equal(observed.At.Add(preview.DefaultTTL)) || next.Head != intent.Head) {
		t.Fatalf("Observe() deploy did not arm the candidate: %+v", next)
	}
	if intent.Effect != preview.Deploy && (next.Head != before.Head || !next.ExpiresAt.Equal(before.ExpiresAt)) {
		t.Fatalf("Observe() changed the candidate without a deploy: %+v", next)
	}
}

func TestObserveRejects(t *testing.T) {
	for _, tc := range []struct {
		name     string
		policy   preview.Policy
		state    preview.State
		observed preview.Observation
		want     error
	}{
		{"zero policy", preview.Policy{}, preview.State{}, open(firstHead, 1), preview.ErrObservation},
		{"no number", policy, preview.State{}, with(open(firstHead, 1), func(o *preview.Observation) { o.Number = 0 }), preview.ErrObservation},
		{"number too large", policy, preview.State{}, with(open(firstHead, 1), func(o *preview.Observation) { o.Number = math.MaxInt32 + 1 }), preview.ErrObservation},
		{"another pull request", policy, active(1, firstHead), with(open(firstHead, 1), func(o *preview.Observation) { o.Number = 8 }), preview.ErrObservation},
		{"no fence", policy, preview.State{}, with(open(firstHead, 1), func(o *preview.Observation) { o.Fence = 0 }), preview.ErrObservation},
		{"no time", policy, preview.State{}, with(open(firstHead, 1), func(o *preview.Observation) { o.At = time.Time{} }), preview.ErrObservation},
		{"another base repository", policy, preview.State{}, with(open(firstHead, 1), func(o *preview.Observation) { o.BaseRepositoryID = 35 }), preview.ErrObservation},
		{"negative head repository", policy, preview.State{}, with(open(firstHead, 1), func(o *preview.Observation) { o.HeadRepositoryID = -1 }), preview.ErrObservation},
		{"no base branch", policy, preview.State{}, with(open(firstHead, 1), func(o *preview.Observation) { o.BaseBranch = "" }), preview.ErrObservation},
		{"short head", policy, preview.State{}, open(firstHead[:39], 1), preview.ErrObservation},
		{"uppercase head", policy, preview.State{}, open(strings.ToUpper(secondHead), 1), preview.ErrObservation},
		{"null head", policy, preview.State{}, open(strings.Repeat("0", 40), 1), preview.ErrObservation},
		{"same fence", policy, active(1, firstHead), open(secondHead, 0), preview.ErrStale},
		{"earlier fence", policy, active(1, firstHead), open(secondHead, -1), preview.ErrStale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next, intent, err := tc.policy.Observe(tc.state, tc.observed)
			if !errors.Is(err, tc.want) || next != tc.state || intent != (preview.Intent{}) {
				t.Fatalf("Observe() = %+v, %+v, %v; want unchanged state and %v", next, intent, err, tc.want)
			}
		})
	}
}

func TestExpire(t *testing.T) {
	deadline := epoch.Add(preview.DefaultTTL)
	for _, tc := range []struct {
		name       string
		state      preview.State
		generation uint64
		now        time.Time
		expires    bool
	}{
		{"at deadline", active(2, firstHead), 2, deadline, true},
		{"after deadline", active(2, firstHead), 2, deadline.Add(time.Hour), true},
		{"before deadline", active(2, firstHead), 2, deadline.Add(-time.Nanosecond), false},
		{"timer of an earlier candidate", active(2, firstHead), 1, deadline, false},
		{"timer of a later candidate", active(2, firstHead), 3, deadline, false},
		{"already closed", retired(2, firstHead, preview.Closed), 2, deadline, false},
		{"already expired", retired(2, firstHead, preview.Expired), 2, deadline, false},
		{"never active", preview.State{Number: 7}, 0, deadline, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next, intent := preview.Expire(tc.state, tc.generation, tc.now)
			if !tc.expires {
				if next != tc.state || intent != (preview.Intent{Number: tc.state.Number}) {
					t.Fatalf("Expire() = %+v, %+v; want no effect", next, intent)
				}
				return
			}
			want := preview.Intent{Effect: preview.Retire, Number: 7, Generation: tc.generation, Reason: preview.Expired}
			if next.Phase != preview.Retired || next.Reason != preview.Expired || next.Generation != tc.generation || intent != want {
				t.Fatalf("Expire() = %+v, %+v; want retirement %+v", next, intent, want)
			}
		})
	}
}

func TestFences(t *testing.T) {
	live := active(4, secondHead)
	deploy := preview.Intent{Effect: preview.Deploy, Number: 7, Generation: 4, Head: secondHead}
	for _, tc := range []struct {
		name   string
		state  preview.State
		intent preview.Intent
		want   bool
	}{
		{"live candidate", live, deploy, true},
		{"superseded generation", live, preview.Intent{Effect: preview.Deploy, Number: 7, Generation: 3, Head: secondHead}, false},
		{"other head", live, preview.Intent{Effect: preview.Deploy, Number: 7, Generation: 4, Head: firstHead}, false},
		{"other pull request", live, preview.Intent{Effect: preview.Deploy, Number: 8, Generation: 4, Head: secondHead}, false},
		{"retired candidate", retired(4, secondHead, preview.Closed), deploy, false},
		{"not a deploy", live, preview.Intent{Effect: preview.Retire, Number: 7, Generation: 4, Head: secondHead}, false},
	} {
		t.Run("current/"+tc.name, func(t *testing.T) {
			if got := preview.Current(tc.state, tc.intent); got != tc.want {
				t.Fatalf("Current() = %t, want %t", got, tc.want)
			}
		})
	}
	retire := preview.Intent{Effect: preview.Retire, Number: 7, Generation: 4, Reason: preview.Closed}
	for _, tc := range []struct {
		name       string
		intent     preview.Intent
		number     int
		generation uint64
		want       bool
	}{
		{"retired candidate", retire, 7, 4, true},
		{"older candidate", retire, 7, 1, true},
		{"newer candidate", retire, 7, 5, false},
		{"unlabelled resource", retire, 7, 0, false},
		{"other pull request", retire, 8, 4, false},
		{"not a retirement", deploy, 7, 4, false},
	} {
		t.Run("removes/"+tc.name, func(t *testing.T) {
			if got := preview.Removes(tc.intent, tc.number, tc.generation); got != tc.want {
				t.Fatalf("Removes() = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestAdmits(t *testing.T) {
	deploy := preview.Intent{Effect: preview.Deploy, Number: 7, Generation: 2, Head: secondHead}
	for _, tc := range []struct {
		name   string
		before preview.State
		intent preview.Intent
		active int
		want   bool
	}{
		{"new preview under limit", preview.State{}, deploy, 2, true},
		{"new preview at limit", preview.State{}, deploy, 3, false},
		{"reopen at limit", retired(1, firstHead, preview.Closed), deploy, 3, false},
		{"update at limit", active(1, firstHead), deploy, 3, true},
		{"retirement at limit", active(1, firstHead), preview.Intent{Effect: preview.Retire, Number: 7, Generation: 1}, 3, true},
		{"no effect at limit", preview.State{}, preview.Intent{Number: 7, Reason: preview.Fork}, 3, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := preview.Admits(tc.before, tc.intent, tc.active, 3); got != tc.want {
				t.Fatalf("Admits() = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestNames(t *testing.T) {
	if name, err := preview.EnvironmentName(42); err != nil || name != "preview-pr-42" {
		t.Fatalf("EnvironmentName(42) = %q, %v", name, err)
	}
	for _, number := range []int{0, -1, math.MaxInt32 + 1} {
		if _, err := preview.EnvironmentName(number); !errors.Is(err, preview.ErrName) {
			t.Fatalf("EnvironmentName(%d) error = %v", number, err)
		}
	}
	longest := strings.Repeat("a", 63-len("pr-42--preview"))
	for _, tc := range []struct {
		name, application, zone string
		number                  int
		want                    string
	}{
		{"plain", "web", "example.com", 42, "pr-42-web-preview.example.com"},
		{"longest label", longest, "example.com", 42, "pr-42-" + longest + "-preview.example.com"},
		{"label too long", longest + "a", "example.com", 42, ""},
		{"no application", "", "example.com", 42, ""},
		{"dotted application", "web.api", "example.com", 42, ""},
		{"uppercase application", "Web", "example.com", 42, ""},
		{"hyphen edge", "-web", "example.com", 42, ""},
		{"underscore", "web_api", "example.com", 42, ""},
		{"no zone", "web", "", 42, ""},
		{"uppercase zone", "web", "Example.com", 42, ""},
		{"trailing dot zone", "web", "example.com.", 42, ""},
		{"no number", "web", "example.com", 0, ""},
		{"name too long", "web", strings.Repeat(strings.Repeat("z", 60)+".", 4) + "com", 42, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := preview.Hostname(tc.number, tc.application, tc.zone)
			if got != tc.want || (tc.want == "") != errors.Is(err, preview.ErrName) {
				t.Fatalf("Hostname() = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}
