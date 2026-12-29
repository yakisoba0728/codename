package executor

import (
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/workcodec"
)

func TestKubernetesRestoreInitialTemplateRequiresCurrentRevision(t *testing.T) {
	binder, wire := clusterRevisionFixture(t)
	input := wire.Input.GetEnsureRevision()
	input.KubernetesStage = workcodec.KubernetesRestart
	input.ExpectedActiveRevisionId, input.RestartOrdinal = input.RevisionId, 0
	digestFixture(t, wire)
	if _, err := binder.Bind(t.Context(), wire); err != nil {
		t.Fatalf("initial template rejected: %v", err)
	}
	input.ExpectedActiveRevisionId = ""
	digestFixture(t, wire)
	if _, err := binder.Bind(t.Context(), wire); err == nil {
		t.Fatal("restored without binding the active revision")
	}
}

func TestKubernetesRevisionCannotSilentlyDropDockerSettings(t *testing.T) {
	for _, stage := range []string{"prepare", "shift", "restart"} {
		for _, field := range []string{"tmpfs", "environment network"} {
			t.Run(stage+"/"+field, func(t *testing.T) {
				binder, wire := clusterRevisionFixture(t)
				input := wire.Input.GetEnsureRevision()
				switch stage {
				case "shift":
					input.KubernetesStage = workcodec.KubernetesShift
				case "restart":
					input.KubernetesStage = workcodec.KubernetesRestart
					input.ExpectedActiveRevisionId, input.RestartOrdinal = input.RevisionId, 2
				}
				digestFixture(t, wire)
				if _, err := binder.Bind(t.Context(), wire); err != nil {
					t.Fatalf("canonical %s denied: %v", stage, err)
				}
				if field == "tmpfs" {
					input.Settings.TmpfsPaths = []string{"/tmp"}
				} else {
					input.EnvironmentNetwork = &workcodec.DockerEnvironmentNetwork{Alias: "app"}
				}
				digestFixture(t, wire)
				if _, err := binder.Bind(t.Context(), wire); !errors.Is(err, workcodec.ErrWorkDenied) {
					t.Fatalf("accepted unsupported %s: %v", field, err)
				}
			})
		}
	}
}
