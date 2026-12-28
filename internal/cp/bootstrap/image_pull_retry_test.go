package bootstrap

import (
	"crypto/ed25519"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

func TestPrivatePullRetryRequiresResolvedPreviousWork(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	evidence := postgres.ManagedStepEvidence{
		Project: restartEvidenceID(2), Environment: restartEvidenceID(3), Resource: restartEvidenceID(4),
		Service: restartEvidenceID(5), Placement: restartEvidenceID(6), Revision: restartEvidenceID(7),
		Target: restartEvidenceID(8), Agent: restartEvidenceID(9), Application: restartEvidenceID(13),
		Enrollment: 1, Fence: 2, Generation: 1, PullVersion: restartEvidenceID(15), PullSecret: restartEvidenceID(16),
		Repository: "registry.example.com/private/app", ImageDigest: work.Digest{1},
		Lease: ports.LeaseFence{Key: ports.StepKey{OrganizationID: restartEvidenceID(10), TrustGeneration: 1,
			OperationID: ports.OperationID(restartEvidenceID(11))}},
	}
	image, err := agentwire.PullImageDigest(evidence.Repository, evidence.ImageDigest, evidence.PullVersion)
	if err != nil {
		t.Fatal(err)
	}
	key := evidence.Lease.Key
	delivery, ensure := work.DockerPullSteps(0, false)
	key.Step = delivery
	node := postgres.AgentIdentityRow{PublicKey: [32]byte(public), SealID: work.Digest{2}}
	input, err := agentwire.EncodeImagePullDelivery(ensure, image, agentwire.BuildDeliveryInput{
		Secret: evidence.PullSecret, Version: evidence.PullVersion, KeyID: node.SealID, Sealed: []byte("sealed pull input"),
	})
	if err != nil {
		t.Fatal(err)
	}
	current, ended := restartEvidenceID(12), restartEvidenceID(14)
	same := postgres.ImagePullStage{Phase: "Completed", Fresh: true, Session: current,
		Proof:    makeRuntimeSecretReceipt(t, restartEvidenceID(1), evidence, key, current, input, private, false),
		Accepted: makeRuntimeSecretReceipt(t, restartEvidenceID(1), evidence, key, current, input, private, true)}
	if live, valid := signedPullSession(same, node.PublicKey); !valid || !live || !matchesPullInput(evidence, node, same, ensure) {
		t.Fatal("signer rejected a current pull delivery")
	}
	changed := same
	changed.Session = ended
	replayed := same
	replayed.Accepted = makeRuntimeSecretReceipt(t, restartEvidenceID(1), evidence, key, ended, input, private, true)
	if live, valid := signedPullSession(replayed, node.PublicKey); !valid || live {
		t.Fatal("a replayed completion revived a previous session's delivery")
	}
	forged := same
	forged.Accepted.Signature = make([]byte, ed25519.SignatureSize)
	if _, valid := signedPullSession(forged, node.PublicKey); valid {
		t.Fatal("signer trusted an unauthenticated acceptance")
	}
	node.SealID = work.Digest{3}
	if matchesPullInput(evidence, node, same, ensure) {
		t.Fatal("signer matched a pull bound to a different sealing key")
	}
	expired := same
	expired.Fresh, expired.Expired = false, true
	for _, test := range []struct {
		name                string
		delivered, consumed postgres.ImagePullStage
		retry               bool
		want                privatePullDecision
	}{
		{name: "same session consumes its own delivery", delivered: same, want: pullEnsure},
		{name: "new session needs a new delivery", delivered: changed, want: pullRetry},
		{name: "replayed completion needs a new delivery", delivered: replayed, want: pullRetry},
		{name: "expired delivery needs a new delivery", delivered: expired, want: pullRetry},
		{name: "new session cannot duplicate an unresolved ensure", delivered: changed,
			consumed: postgres.ImagePullStage{Phase: "pending"}, want: pullEnsure},
		{name: "unknown delivery is held", delivered: postgres.ImagePullStage{Phase: "ResultUnknown"}, want: pullUnknown},
		{name: "rejected ensure can retry once", delivered: same,
			consumed: postgres.ImagePullStage{Phase: "Rejected", Code: "E-RUN-002"}, want: pullRetry},
		{name: "a failed retry cannot open another pair", retry: true, delivered: changed, want: pullFailed},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := nextPrivatePull(test.delivered, test.consumed, test.retry); got != test.want {
				t.Fatalf("private pull decision = %v, want %v", got, test.want)
			}
		})
	}
}

func TestPrivatePullUnfinishedDelivery(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	current, ended := restartEvidenceID(12), restartEvidenceID(14)
	stage := func(phase string, session work.ID, approved bool) postgres.ImagePullStage {
		d := postgres.ImagePullStage{Attempt: 1, Phase: phase, Session: current, RetryApproved: approved, Expired: true}
		if phase == "pending" {
			d.Accepted = sessionReceipt(t, private, false, session)
		} else {
			d.Proof = sessionReceipt(t, private, true, session)
		}
		return d
	}
	for _, tc := range []struct {
		name  string
		stage postgres.ImagePullStage
		want  privatePullDecision
	}{
		{"waiting for receipt", postgres.ImagePullStage{Phase: "pending"}, pullWait},
		{"expired without proof", postgres.ImagePullStage{Phase: "pending", Expired: true}, pullUnknown},
		{"journal proves no acceptance", postgres.ImagePullStage{Phase: "pending", Unaccepted: true}, pullRetry},
		{"accepted in ended session", stage("pending", ended, false), pullRetry},
		{"ended session supersedes retry", stage("ResultUnknown", ended, true), pullRetry},
		{"current replay stays held", stage("pending", current, false), pullUnknown},
		{"current unknown stays held", stage("ResultUnknown", current, false), pullUnknown},
		{"retry current acceptance", stage("pending", current, true), pullDeliver},
		{"retry current unknown", stage("ResultUnknown", current, true), pullDeliver},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := nextPrivatePull(tc.stage, postgres.ImagePullStage{}, false); got != tc.want {
				t.Fatalf("decision %v, want %v", got, tc.want)
			}
			if signerConfirmsSuperseded(tc.stage, [32]byte(public)) != (tc.want == pullRetry) {
				t.Fatal("signer and worker disagree about advancing to a new pair")
			}
			if tc.want == pullRetry && nextPrivatePull(tc.stage, postgres.ImagePullStage{}, true) != pullFailed {
				t.Fatal("a second superseded delivery opened a third pair")
			}
		})
	}
}

func TestPrivatePullRetryStepsRetainTheLogicalPlacement(t *testing.T) {
	const logical = work.StepNumber(396)
	for _, retry := range []bool{false, true} {
		deliver, ensure := work.DockerPullSteps(logical, retry)
		for _, step := range []work.StepNumber{deliver, ensure} {
			found, delivery, paired := work.DockerPullStep(step)
			if !paired || found != logical || delivery != (step == deliver) || work.DockerPullRetry(step) != retry {
				t.Fatalf("incorrect stage for physical step %d", step)
			}
		}
	}
}
