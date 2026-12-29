package work

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNativeDockerPublicSettingsPreserveIsolation(t *testing.T) {
	for _, tc := range []struct {
		cpu, memory   string
		millis, bytes uint64
	}{
		{"2", "512Mi", 2000, 512 << 20}, {"100m", "10485760", 100, 10 << 20}, {"1000m", "6144Ki", 1000, 6 << 20}, {"1", "2Gi", 1000, 2 << 30},
	} {
		raw := json.RawMessage(`{"resources":{"limits":{"cpu":"` + tc.cpu + `","memory":"` + tc.memory + `"}},"env":{"MODE":"prod","API_TOKEN":{"secretRef":"00000000-0000-4000-8000-000000000008"},"A":"first"}}`)
		settings, ok := DockerStackSpec("app", "web", raw)
		if !ok || settings.Networked() || settings.CPUMillis != tc.millis || settings.MemoryBytes != tc.bytes ||
			len(settings.Environment) != 2 || settings.Environment[0].Key != "A" || settings.Environment[1] != (PublicVariable{"MODE", "prod"}) {
			t.Fatalf("public settings failed: %+v", settings)
		}
	}
	for _, bad := range []string{
		`{"resources":{"requests":{"cpu":"10m"}}}`, `{"resources":{"limits":{"cpu":"0"}}}`,
		`{"resources":{"limits":{"cpu":"1025"}}}`, `{"resources":{"limits":{"memory":"18446744073709551615Gi"}}}`,
		`{"resources":{"limits":{"memory":"2048"}}}`, `{"env":{"API_TOKEN":"private"}}`,
		`{"env":{"DB_PASSWORD":{"secretRef":"id"},"DB_PASSWORD_FILE":"other"}}`, `{"env":{"MODE":true}}`,
		`{"env":{"CODENAME_COMPOSE_PROJECT":"wrong"}}`, `{"env":{"MODE":"https://example.test"}}`,
	} {
		if _, ok := DockerStackSpec("app", "web", json.RawMessage(bad)); ok {
			t.Errorf("unsupported settings accepted: %s", bad)
		}
	}
}

func TestPublicVariableBoundaries(t *testing.T) {
	for _, name := range []string{"TOKEN", "API_KEY", "DB_PASSWORD", "SERVICE_AUTH", "HOME", "IFS", "LD_PRELOAD", "APP_FILE", "CODENAME_INTERNAL", "OTHER_PRIVATE_KEY", "TOKEN_FILE", "A-B", "mixedCase"} {
		if ValidPublicVariable(name, "value") {
			t.Errorf("accepted %s", name)
		}
	}
	for _, value := range []string{"Bearer key", "  bEaReR key", "Basic value", "-----begin key"} {
		if ValidPublicVariable("MODE", value) {
			t.Fatal("credential-shaped value cannot be public")
		}
	}
	if !ValidPublicVariable("LOG_LEVEL", "debug") || ValidPublicVariable("MODE", strings.Repeat("a", 8193)) ||
		ValidPublicVariable("MODE", "line\nline") {
		t.Fatal("public value policy not enforced")
	}
	cfg := DockerStack{Environment: []PublicVariable{{Key: "MODE", Value: "prod"}}}
	if cfg.Valid([]RuntimeSecret{{Key: "MODE", Version: ID{1}}}) {
		t.Fatal("shadowed secret with public variable")
	}
}
