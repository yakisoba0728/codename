package bootstrap

import (
	"errors"
	"reflect"
	"testing"

	"github.com/codename-dev/codename/internal/agent/executor"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/workcodec"
)

func TestSignedComposeSettingsReachOneDockerSlot(t *testing.T) {
	config, key := dockerSessionKeys(t)
	bind := config.session(nil, nil, nil, key).Executor.(executor.Executor).Bind
	source := workcodec.DockerRevisionInput{
		Application: work.ID{5}, Service: work.ID{6}, Revision: work.ID{7}, Placement: work.ID{8},
		Slot: 1, Repository: "registry.example.com/team/web", ImageDigest: work.Digest{12}, Port: 8080,
		Stack: work.DockerStack{Project: "demo", Service: "api", CPUMillis: 250, MemoryBytes: 128 << 20,
			Environment: []work.PublicVariable{{Key: "MODE", Value: "prod"}}},
		Secrets: []work.RuntimeSecret{{Key: "APP_TOKEN", Version: work.ID{14}}},
	}
	for _, tc := range []struct {
		name string
		edit func(*workcodec.DockerRevision)
	}{
		{"valid", nil},
		{"network omitted", func(r *workcodec.DockerRevision) { r.EnvironmentNetwork = nil }},
		{"wrong alias", func(r *workcodec.DockerRevision) { r.EnvironmentNetwork.Alias = "host.test" }},
		{"no opt-in", func(r *workcodec.DockerRevision) { r.Settings.Environment = r.Settings.Environment[1:] }},
		{"unbounded cpu", func(r *workcodec.DockerRevision) { r.Settings.CpuLimitMillis = 1 << 60 }},
		{"too little memory", func(r *workcodec.DockerRevision) { r.Settings.MemoryLimitBytes = 2048 }},
		{"second slot", func(r *workcodec.DockerRevision) { r.Slot = 2 }},
		{"secret in public settings", func(r *workcodec.DockerRevision) { r.Settings.Environment[1].Key = "DB_PASSWORD" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg := signedDockerEnvelope(t, config, key, dockerVolumeSignerInput(t, source, tc.edit), source.Service, 0, false)
			verified, err := bind(t.Context(), msg)
			if tc.edit != nil {
				if !errors.Is(err, workcodec.ErrWorkDenied) {
					t.Fatal("incomplete stack accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(verified.Action().(runtime.DockerAction).Placement().Docker.Stack, source.Stack) {
				t.Fatal("lost signed settings")
			}
			if workcodec.AllowsDockerStack(msg, []string{work.DockerRevisionCapability}) || !workcodec.AllowsDockerStack(msg, workcodec.DockerCompatibility().Capabilities) {
				t.Fatal("agent capability was ignored")
			}
		})
	}
}

func TestNativeDockerSettingsKeepTheApplicationNetwork(t *testing.T) {
	config, key := dockerSessionKeys(t)
	bind := config.session(nil, nil, nil, key).Executor.(executor.Executor).Bind
	input := workcodec.DockerRevisionInput{
		Application: work.ID{5}, Service: work.ID{6}, Revision: work.ID{7}, Placement: work.ID{8},
		Slot: 2, Repository: "registry.example.com/team/web", ImageDigest: work.Digest{12}, Port: 8080,
		Stack:   work.DockerStack{CPUMillis: 500, MemoryBytes: 128 << 20, Environment: []work.PublicVariable{{Key: "MODE", Value: "prod"}}},
		Secrets: []work.RuntimeSecret{{Key: "TOKEN", Version: work.ID{14}}},
	}
	msg := signedDockerEnvelope(t, config, key, dockerVolumeSignerInput(t, input, nil), input.Service, 0, false)
	if msg.GetInput().GetEnsureRevision().GetEnvironmentNetwork() != nil || workcodec.AllowsDockerStack(msg, []string{work.DockerRevisionCapability}) {
		t.Fatal("native work acquired a shared network or allowed a legacy agent")
	}
	verified, err := bind(t.Context(), msg)
	if err != nil {
		t.Fatal(err)
	}
	got := verified.Action().(runtime.DockerAction).Placement().Docker
	if got.Stack.Networked() || got.Slot != 2 || !reflect.DeepEqual(got.Stack, input.Stack) {
		t.Fatal("lost native profile")
	}
}

func TestPostgresClientRequiresExplicitSignedFileDelivery(t *testing.T) {
	config, key := dockerSessionKeys(t)
	bind := config.session(nil, nil, nil, key).Executor.(executor.Executor).Bind
	database := work.ID{19}.String()
	input := workcodec.DockerRevisionInput{
		Application: work.ID{5}, Service: work.ID{6}, Revision: work.ID{7}, Placement: work.ID{8},
		Slot: 1, Repository: "registry.example.com/team/web", ImageDigest: work.Digest{12}, Port: 8080,
		Stack: work.DockerStack{Database: database, Environment: work.SortedVariables(map[string]string{
			"PGHOST": work.DatabaseHost(database), "PGUSER": "postgres", "PGDATABASE": "postgres", "PGPORT": "5432",
		})},
		Secrets: []work.RuntimeSecret{{Key: work.DatabasePasswordKey, Version: work.ID{14}}},
	}
	msg := signedDockerEnvelope(t, config, key, dockerVolumeSignerInput(t, input, nil), input.Service, 0, false)
	verified, err := bind(t.Context(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if workcodec.AllowsDockerStack(msg, []string{workcodec.DockerSettingsCapability}) || !workcodec.AllowsDockerStack(msg, workcodec.DockerCompatibility().Capabilities) {
		t.Fatal("incompatible agent accepted")
	}
	if !reflect.DeepEqual(verified.Action().(runtime.DockerAction).Placement().Docker.Stack, input.Stack) {
		t.Fatal("database binding lost")
	}
	for _, edit := range []func(*workcodec.DockerRevision){
		func(r *workcodec.DockerRevision) { r.Secrets = nil },
		func(r *workcodec.DockerRevision) { r.Slot = 2 },
		func(r *workcodec.DockerRevision) { r.Settings.Environment[0].Value = work.ID{44}.String() },
	} {
		msg = signedDockerEnvelope(t, config, key, dockerVolumeSignerInput(t, input, edit), input.Service, 0, false)
		if _, err = bind(t.Context(), msg); !errors.Is(err, workcodec.ErrWorkDenied) {
			t.Fatal("bad binding accepted", err)
		}
	}
}
