package bootstrap

import (
	"context"
	"crypto/ed25519"
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/releases"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

// simulatedDeliveries replays serial runtime deliveries on a fake clock. Each
// delivery needs its terminal receipt before the next one may take the fence.
type simulatedDeliveries struct {
	now       time.Time
	latency   time.Duration
	remaining int
	inFlight  bool
	completes time.Time
}

func (s *simulatedDeliveries) stage(context.Context) (bool, error) {
	if s.inFlight && s.now.Before(s.completes) {
		return false, stagePending(time.Second)
	}
	if s.inFlight {
		s.inFlight = false
		s.remaining--
	}
	if s.remaining == 0 {
		return true, nil
	}
	s.inFlight, s.completes = true, s.now.Add(s.latency)
	return false, stagePending(time.Second)
}

func (s *simulatedDeliveries) wait(_ context.Context, delay time.Duration) error {
	s.now = s.now.Add(delay)
	return nil
}

// stageAll counts the time to stage the largest approved input set when every
// return to the queue costs the snooze plus one queue poll.
func stageAll(t *testing.T, burst time.Duration, latency time.Duration) time.Duration {
	t.Helper()
	const queuePoll = time.Second
	sim := &simulatedDeliveries{now: time.Unix(0, 0), latency: latency, remaining: work.MaxRuntimeSecrets}
	start := sim.now
	for runs := 0; ; runs++ {
		if runs > 10*work.MaxRuntimeSecrets {
			t.Fatal("전달이 끝나지 않았습니다")
		}
		ready, err := driveRuntimeDeliveries(context.Background(), sim.now.Add(burst), runtimeDeliveryPoll,
			func() time.Time { return sim.now }, sim.wait, sim.stage)
		if ready {
			return sim.now.Sub(start)
		}
		var pending stagePending
		if !errors.As(err, &pending) {
			t.Fatalf("예상하지 않은 결과: %v", err)
		}
		sim.now = sim.now.Add(pending.RetryAfter() + queuePoll)
	}
}

func TestMaximumRuntimeSecretsStageWithinFreshnessWindow(t *testing.T) {
	window := work.RuntimeSecretStagingTTL - 30*time.Second
	// A pessimistic serial round trip per delivery: signing, gateway transfer,
	// node acceptance and completion, and the worker's receipt scan.
	const latency = 2500 * time.Millisecond
	if perQueueCycle := stageAll(t, 0, latency); perQueueCycle <= window {
		t.Fatalf("대조군: 전달마다 큐로 돌아가면 %s 걸려야 창(%s)을 넘습니다", perQueueCycle, window)
	}
	if took := stageAll(t, runtimeDeliveryBurst, latency); took > window {
		t.Fatalf("최대 런타임 시크릿 %d개의 전달이 %s 걸려 신선도 창 %s를 넘었습니다", work.MaxRuntimeSecrets, took, window)
	}
}

func TestRuntimeDeliveryBurstStopsOnSettlement(t *testing.T) {
	calls := 0
	ready, err := driveRuntimeDeliveries(context.Background(), time.Now().Add(time.Hour), time.Millisecond, time.Now,
		func(context.Context, time.Duration) error { return nil },
		func(context.Context) (bool, error) {
			calls++
			return false, nil
		})
	if ready || err != nil || calls != 1 {
		t.Fatalf("정산된 단계 뒤에도 전달을 계속했습니다: ready=%v err=%v calls=%d", ready, err, calls)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = driveRuntimeDeliveries(ctx, time.Now().Add(time.Hour), time.Millisecond, time.Now, waitRuntimeDelivery,
		func(context.Context) (bool, error) { return false, stagePending(time.Second) })
	var pending stagePending
	if !errors.As(err, &pending) {
		t.Fatalf("취소된 실행은 큐로 돌아가야 합니다: %v", err)
	}
}

func TestRuntimeDeliveryDecisions(t *testing.T) {
	ensure := work.StepNumber(4)
	first, ok := work.DockerSecretStep(ensure, 0)
	if !ok {
		t.Fatal("전달 단계를 배정할 수 없습니다")
	}
	stage := func(phase string, attempt uint32, expired bool) postgres.DockerSecretStage {
		return postgres.DockerSecretStage{Step: first, ImagePullStage: postgres.ImagePullStage{
			Attempt: attempt, Phase: phase, Expired: expired,
		}}
	}
	for _, tc := range []struct {
		name     string
		stage    postgres.DockerSecretStage
		decision runtimeDeliveryDecision
		step     work.StepNumber
	}{
		{"처음 전달", postgres.DockerSecretStage{}, runtimeSend, first},
		{"같은 세션 대기", stage("pending", 1, false), runtimeWait, 0},
		{"같은 세션 만료", stage("pending", 1, true), runtimeUnknown, 0},
		{"결과 불명", stage("ResultUnknown", 1, false), runtimeUnknown, 0},
		{"첫 거부는 같은 단계 키로 재발급", stage("Rejected", 1, false), runtimeSend, first},
		{"두 번째 거부는 실패", stage("Rejected", 2, false), runtimeFailed, 0},
		{"확인할 수 없는 완료는 실패", stage("Completed", 1, false), runtimeFailed, 0},
	} {
		decision, index, step := nextRuntimeDelivery(ensure, work.Digest{1}, []postgres.DockerSecretStage{tc.stage})
		if decision != tc.decision || index != 0 || step != tc.step {
			t.Errorf("%s: 결정 %d 단계 %d, 기대 %d 단계 %d", tc.name, decision, step, tc.decision, tc.step)
		}
	}
}

func sessionReceipt(t *testing.T, private ed25519.PrivateKey, unknown bool, session work.ID) postgres.RestartReceipt {
	t.Helper()
	phase := agentwire.Accepted
	if unknown {
		phase = agentwire.ResultUnknown
	}
	receipt := &agentwire.Receipt{OperationId: work.ID{9}.String(), Step: 1, Sequence: 1, Attempt: 1, LeaseFence: 1,
		ReceiptPhase: phase, WorkDigest: make([]byte, 32), AgentId: work.ID{5}.String(), TargetId: work.ID{4}.String(),
		TrustGeneration: 1, EnrollmentGeneration: 1,
		ReportProof: &agentwire.ReportProof{AgentId: work.ID{5}.String(), SessionId: session.String(), KeyId: "node-key",
			JournalCounter: 1, ReportSequence: 1}}
	signing, err := agentwire.SigningInput(receipt)
	if err != nil {
		t.Fatal(err)
	}
	return postgres.RestartReceipt{SigningBytes: signing, Signature: ed25519.Sign(private, signing)}
}

// N3: a session-bound delivery confirmed to have no effect continues with the
// next delivery round instead of a result of unknown effect.
func TestSupersededRuntimeDeliveryContinuesWithNextRound(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ensure := work.StepNumber(4)
	first, _ := work.DockerSecretStep(ensure, 0)
	next, _ := work.NextDockerSecretStep(first)
	ended, current := work.ID{1}, work.ID{2}
	pending := func(unaccepted, expired bool, accepted postgres.RestartReceipt) postgres.DockerSecretStage {
		return postgres.DockerSecretStage{Step: first, ImagePullStage: postgres.ImagePullStage{
			Attempt: 1, Phase: "pending", Accepted: accepted, Unaccepted: unaccepted, Expired: expired, Session: current,
		}}
	}
	unknown := func(proof postgres.RestartReceipt) postgres.DockerSecretStage {
		return postgres.DockerSecretStage{Step: first, ImagePullStage: postgres.ImagePullStage{
			Attempt: 1, Phase: "ResultUnknown", Session: current, Proof: proof,
		}}
	}
	oldAccepted := sessionReceipt(t, private, false, ended)
	replayed := sessionReceipt(t, private, false, current)
	for _, tc := range []struct {
		name       string
		stage      postgres.DockerSecretStage
		decision   runtimeDeliveryDecision
		step       work.StepNumber
		superseded bool
	}{
		{"영수증 없는 미수락 입증", pending(true, true, postgres.RestartReceipt{}), runtimeSend, next, true},
		{"끝난 세션의 수락", pending(false, true, oldAccepted), runtimeSend, next, true},
		{"끝난 세션의 결과 불명", unknown(sessionReceipt(t, private, true, ended)), runtimeSend, next, true},
		{"현재 세션으로 재생된 수락은 확정 아님", pending(false, true, replayed), runtimeUnknown, 0, false},
		{"현재 세션의 결과 불명은 확정 아님", unknown(sessionReceipt(t, private, true, current)), runtimeUnknown, 0, false},
		{"저널 일치 전 만료는 확정 아님", pending(false, true, postgres.RestartReceipt{}), runtimeUnknown, 0, false},
		{"단절 중에는 대기", pending(false, false, postgres.RestartReceipt{}), runtimeWait, 0, false},
	} {
		decision, _, step := nextRuntimeDelivery(ensure, work.Digest{1}, []postgres.DockerSecretStage{tc.stage})
		if decision != tc.decision || step != tc.step {
			t.Errorf("%s: 결정 %d 단계 %d, 기대 %d 단계 %d", tc.name, decision, step, tc.decision, tc.step)
		}
		var key [32]byte
		copy(key[:], public)
		if got := signerConfirmsSuperseded(tc.stage.ImagePullStage, key); got != tc.superseded {
			t.Errorf("%s: 서명자 확인 %v, 기대 %v", tc.name, got, tc.superseded)
		}
	}
	forged := oldAccepted
	forged.Signature = make([]byte, ed25519.SignatureSize)
	var key [32]byte
	copy(key[:], public)
	if signerConfirmsSuperseded(pending(false, true, forged).ImagePullStage, key) {
		t.Error("서명자가 검증되지 않은 영수증의 세션으로 전달을 확정했습니다")
	}
}

// N3 R-2: a human retry release issues a new attempt on the same step key, but
// only where no automatic confirmation applies.
func TestApprovedDeliveryRetryReissuesTheSameStepKey(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	var key [32]byte
	copy(key[:], public)
	ensure := work.StepNumber(4)
	first, _ := work.DockerSecretStep(ensure, 0)
	next, _ := work.NextDockerSecretStep(first)
	ended, current := work.ID{1}, work.ID{2}
	pending := func(approved, unaccepted bool, accepted postgres.RestartReceipt) postgres.DockerSecretStage {
		return postgres.DockerSecretStage{Step: first, ImagePullStage: postgres.ImagePullStage{
			Attempt: 1, Phase: "pending", Accepted: accepted, Unaccepted: unaccepted, Expired: true, Session: current, RetryApproved: approved,
		}}
	}
	unknown := func(approved bool, proof postgres.RestartReceipt) postgres.DockerSecretStage {
		return postgres.DockerSecretStage{Step: first, ImagePullStage: postgres.ImagePullStage{
			Attempt: 1, Phase: "ResultUnknown", Session: current, Proof: proof, RetryApproved: approved,
		}}
	}
	liveAccepted := sessionReceipt(t, private, false, current)
	for _, tc := range []struct {
		name     string
		stage    postgres.DockerSecretStage
		decision runtimeDeliveryDecision
		step     work.StepNumber
		allowed  bool
	}{
		{"현재 세션 수락만 있고 해제됨", pending(true, false, liveAccepted), runtimeSend, first, true},
		{"현재 세션 결과 불명이고 해제됨", unknown(true, sessionReceipt(t, private, true, current)), runtimeSend, first, true},
		{"해제 없으면 보류", pending(false, false, liveAccepted), runtimeUnknown, 0, true},
		{"끝난 세션 수락은 해제되어도 다음 단계", pending(true, false, sessionReceipt(t, private, false, ended)), runtimeSend, next, false},
		{"미수락 입증은 해제되어도 다음 단계", pending(true, true, postgres.RestartReceipt{}), runtimeSend, next, false},
		{"영수증 없는 만료는 재시도 후보 아님", pending(true, false, postgres.RestartReceipt{}), runtimeSend, first, false},
	} {
		decision, _, step := nextRuntimeDelivery(ensure, work.Digest{1}, []postgres.DockerSecretStage{tc.stage})
		if decision != tc.decision || step != tc.step {
			t.Errorf("%s: 결정 %d 단계 %d, 기대 %d 단계 %d", tc.name, decision, step, tc.decision, tc.step)
		}
		if got := signerAllowsDeliveryRetry(tc.stage.ImagePullStage, key); got != tc.allowed {
			t.Errorf("%s: 서명자 재시도 후보 %v, 기대 %v", tc.name, got, tc.allowed)
		}
	}
	forged := liveAccepted
	forged.Signature = make([]byte, ed25519.SignatureSize)
	if signerAllowsDeliveryRetry(pending(true, false, forged).ImagePullStage, key) {
		t.Error("서명자가 검증되지 않은 영수증으로 재시도를 허용했습니다")
	}
	done := postgres.DockerSecretStage{Step: first, ImagePullStage: postgres.ImagePullStage{
		Attempt: 1, RetryApproved: true, Phase: "Completed", Session: current,
	}}
	if signerAllowsDeliveryRetry(done.ImagePullStage, key) || approvedDeliveryRetry(done) {
		t.Error("완료된 전달에 재시도를 허용했습니다")
	}
}

func TestDeliveryRetryRequiresTheSignedAttempt(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	session := work.ID{1}
	valid := postgres.ImagePullStage{Attempt: 1, Phase: "pending", Session: session,
		Accepted: sessionReceipt(t, private, false, session)}
	otherAttempt, otherWork, otherPhase := valid, valid, valid
	otherAttempt.Attempt++
	otherWork.WorkDigest[0] = 1
	otherPhase.Accepted = sessionReceipt(t, private, true, session)
	for name, stage := range map[string]postgres.ImagePullStage{
		"attempt": otherAttempt, "work": otherWork, "phase": otherPhase,
	} {
		t.Run(name, func(t *testing.T) {
			if signerAllowsDeliveryRetry(stage, [32]byte(public)) {
				t.Error("an unrelated receipt authorized a new attempt")
			}
			stage.Session = work.ID{2}
			if signerConfirmsSuperseded(stage, [32]byte(public)) {
				t.Error("an unrelated receipt authorized a new delivery")
			}
		})
	}
}

// N3 R-3/R-8: a failed recheck of the sealing key or secret version ends a
// rejected delivery as Failed, and returns a released retry to the hold.
func TestFailedDeliveryRecheckSettlement(t *testing.T) {
	rejected := postgres.DockerSecretStage{ImagePullStage: postgres.ImagePullStage{Attempt: 1, Phase: "Rejected"}}
	retry := postgres.DockerSecretStage{ImagePullStage: postgres.ImagePullStage{Attempt: 1, RetryApproved: true, Phase: "ResultUnknown"}}
	plain := postgres.DockerSecretStage{ImagePullStage: postgres.ImagePullStage{Attempt: 1, Phase: "pending"}}
	for _, tc := range []struct {
		name    string
		stage   postgres.DockerSecretStage
		err     error
		effect  releases.Effect
		settled bool
	}{
		{"거부된 전달의 재확인 실패는 Failed", rejected, errcode.SECRET001, releases.Failed, true},
		{"해제된 재시도의 재확인 실패는 보류로 복귀", retry, errcode.SECRET001, releases.Unknown, true},
		{"다른 오류는 정산하지 않음", rejected, errors.New("transient"), 0, false},
		{"해제 없는 미완료 전달은 정산하지 않음", plain, errcode.SECRET001, 0, false},
	} {
		effect, settled := failedDeliveryRecheck(tc.stage, tc.err)
		if effect != tc.effect || settled != tc.settled {
			t.Errorf("%s: 결과 %d %v, 기대 %d %v", tc.name, effect, settled, tc.effect, tc.settled)
		}
	}
}
