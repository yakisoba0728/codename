package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

const (
	receiverURL    = "https://receiver.example.test/events/opaque-route"
	failedEvent    = "example.codename.deployment.failed"
	recoveredEvent = "example.codename.deployment.recovered"
)

func channelArgs(t *testing.T, value string) []string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "receiver file.url")
	if err := os.WriteFile(file, []byte(value+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{"notification", "set", "--name", "operations", "--endpoint-file", file, "--event-type", failedEvent, "--dry-run", "-o", "json"}
}

func TestNotificationSetFromPrivateEndpoint(t *testing.T) {
	args := channelArgs(t, receiverURL)
	api := formAPI{t: t}
	exit, out := api.invoke(args...)
	var plan client.NotificationPlan
	if exit != 0 || api.reads != 0 || strings.Contains(out, receiverURL) || json.Unmarshal(api.body, &plan) != nil ||
		plan.Enabled != nil || plan.Name != "operations" || plan.BaseGeneration != 0 || plan.CredentialRef != nil ||
		plan.Endpoint != receiverURL || !reflect.DeepEqual(plan.EventTypes, []string{failedEvent}) {
		t.Fatalf("invalid channel creation, exit %d", exit)
	}
	api = formAPI{t: t}
	args = append(args, "--event-type", recoveredEvent, "--base-generation", "4", "--credential-id", formTarget, "--enabled=false")
	exit, out = api.invoke(args...)
	if exit != 0 || strings.Contains(out, receiverURL) || json.Unmarshal(api.body, &plan) != nil || plan.BaseGeneration != 4 ||
		plan.CredentialRef == nil || plan.CredentialRef.String() != formTarget || plan.Enabled == nil || *plan.Enabled ||
		!reflect.DeepEqual(plan.EventTypes, []string{failedEvent, recoveredEvent}) {
		t.Fatalf("invalid channel update, exit %d", exit)
	}
}

func TestNotificationSetRejectsAmbiguousOrInvalidInput(t *testing.T) {
	for _, raw := range []string{"", "https://", "http://receiver.example.test/hook", "https://user@receiver.example.test", receiverURL + "?key=bad", receiverURL + "#fragment", receiverURL + "/../next", receiverURL + "\nextra"} {
		api := formAPI{t: t}
		if exit, out := api.invoke(channelArgs(t, raw)...); exit == 0 || api.body != nil || strings.Contains(out, "opaque-route") {
			t.Fatal("invalid endpoint sent or disclosed")
		}
	}
	args := channelArgs(t, receiverURL)
	for _, flags := range []string{"--base-generation -1", "--event-type " + failedEvent, "--event-type bad", "--event-type example.codename.bad-event", "--from-stdin", "--request-file channel.json", "--credential-id bad"} {
		api := formAPI{t: t}
		if exit, out := api.invoke(append(args, strings.Fields(flags)...)...); exit == 0 || api.body != nil || strings.Contains(out, "opaque-route") {
			t.Fatalf("unreviewable channel input accepted: %s", flags)
		}
	}
}

func TestNotificationSetHidesReflectedEndpoint(t *testing.T) {
	payload := `{"name":"operations","endpoint":"` + receiverURL + `","eventTypes":["` + failedEvent + `"],"baseGeneration":0}`
	file := filepath.Join(t.TempDir(), "channel.json")
	if err := os.WriteFile(file, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{channelArgs(t, receiverURL), {"notification", "set", "--request-file", file, "--dry-run", "-o", "json"}} {
		api := formAPI{t: t, postResult: `{"kind":"ChangePlan","detail":"echo: ` + receiverURL + `"}`}
		if exit, out := api.invoke(args...); exit == 0 || api.body == nil || strings.Contains(out, "opaque-route") {
			t.Fatal("reflected receiver path was accepted or disclosed")
		}
	}
}
