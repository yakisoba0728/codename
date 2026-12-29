package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

func TestBackupFormsUseReviewedOperations(t *testing.T) {
	policy := `{"kind":"BackupPolicy","metadata":{"uid":"` + formGroup + `","generation":7}}`
	for _, tc := range []struct {
		args, path, body string
		reads            int
	}{
		{"backup-destination set --name archive --endpoint https://s3.example.test --credential-id " + formTarget + " --bucket backups --prefix lab/db",
			"backup-destinations/plan", `{"name":"archive","endpoint":"https://s3.example.test","credentialRef":"` + formTarget + `","bucket":"backups","prefix":"lab/db","baseGeneration":0}`, 0},
		{"backup-policy set --name daily --installation-id " + formTarget + " --destination-id " + formGroup + " --retention-days 15 --base-generation 3",
			"backup-policies/plan", `{"name":"daily","baseGeneration":3,"spec":{"targetRef":"` + formTarget + `","destinationRef":"` + formGroup + `","schedule":"daily","retentionDays":15}}`, 0},
		{"backup create --policy-id " + formGroup, "backups/plan", `{"policyRef":"` + formGroup + `","baseGeneration":7}`, 1},
		{"backup create --policy-id " + formGroup + " --base-generation 4 --idempotency-key abcdefghijklmnop", "backups/plan", `{"policyRef":"` + formGroup + `","baseGeneration":4}`, 0},
		{"backup verify " + formApp, "backups/" + formApp + "/verify/plan", `{"baseGeneration":1}`, 0},
		{"backup verify " + formApp + " --base-generation 2", "backups/" + formApp + "/verify/plan", `{"baseGeneration":2}`, 0},
	} {
		t.Run(tc.path, func(t *testing.T) {
			api := formAPI{t: t, readOverride: func(r *http.Request) string {
				if r.URL.Path != "/api/v1/backup-policies/"+formGroup {
					t.Fatal(r.URL.Path)
				}
				return policy
			}}
			exit, out := api.run(tc.args)
			var got, want any
			if exit != 0 || api.reads != tc.reads || api.postedPath != "/api/v1/"+tc.path || json.Unmarshal(api.body, &got) != nil || json.Unmarshal([]byte(tc.body), &want) != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("exit=%d body=%s reads=%d path=%s output=%s", exit, api.body, api.reads, api.postedPath, out)
			}
		})
	}
}

func TestBackupFormsRejectBadOrAmbiguousInputBeforeRequests(t *testing.T) {
	set := "backup-destination set --name store --bucket archive --credential-id " + formGroup + " --endpoint "
	policy := "backup-policy set --name nightly --installation-id " + formTarget + " --destination-id " + formGroup + " --retention-days "
	for _, args := range []string{
		set + "http://s3.example.test", set + "https://name:unprintable@s3.example.test", set + "https://s3.example.test?key=unprintable",
		set + "https://s3.example.test --prefix ../bad", set + "https://s3.example.test --credential-id " + formApp,
		policy + "0", policy + "366", policy + "30 --schedule hourly", policy + "30 --base-generation -1", policy + "30 --from-stdin",
		"backup verify " + formApp + " --base-generation 0", "backup create --policy-id " + formApp + " --base-generation -1",
		"backup create --policy-id " + formApp + " --idempotency-key abcdefghijklmnop",
		"backup create --policy-id " + formApp + " --request-file missing",
	} {
		api := formAPI{t: t}
		if code, out := api.run(args); code == 0 || api.body != nil || api.reads != 0 || strings.Contains(out, "unprintable") {
			t.Fatalf("invalid backup request accepted or echoed, exit=%d output=%s", code, out)
		}
	}
	api := formAPI{t: t, readResult: `{"kind":"BackupPolicy","metadata":{"uid":"` + formTarget + `","generation":7}}`}
	if code, _ := api.run("backup create --policy-id " + formGroup); code == 0 || api.reads != 1 || api.body != nil {
		t.Fatal("a different policy supplied the generation")
	}
}

type probeTransport struct {
	t      *testing.T
	status string
}

func TestBackupPolicyTableReportsFailuresAlongsideLastSuccess(t *testing.T) {
	api := formAPI{t: t, readResult: `{"items":[{"kind":"BackupPolicy","metadata":{"name":"daily","generation":7,"uid":"` + formGroup + `"},
		"spec":{"targetRef":"` + formTarget + `","destinationRef":"` + formApp + `","schedule":"daily","retentionDays":30},
		"status":{"phase":"Unknown","conditions":[{"type":"BackupSucceeded","status":"True","lastTransitionTime":"2026-09-10T01:02:03Z"},
		{"type":"ScheduledBackup","status":"False","reason":"Held"}]}}]}`}
	code, out := api.invoke("backup-policy", "list", "--lang", "en")
	for _, want := range []string{"INSTALLATION", formTarget, formApp, formGroup, "2026-09-10T01:02:03Z", "Held", "30"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("missing %s in %s", want, out)
		}
	}
}

func (p probeTransport) Do(r *http.Request) (*http.Response, error) {
	p.t.Helper()
	body, err := io.ReadAll(r.Body)
	if err != nil || r.Method != "POST" || r.URL.Path != "/api/v1/backup-destinations/"+formTarget+"/verify" || string(body) != "{}" {
		p.t.Fatalf("probe %v %v %q %v", r.Method, r.URL.Path, body, err)
	}
	data := `{"checkedAt":"2026-09-10T01:02:03Z","conditions":[{"type":"StorageAccess","status":"` + p.status + `"}]}`
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
}

func TestBackupProbeDoesNotTreatFailedConditionAsSuccess(t *testing.T) {
	for _, status := range []string{"True", "False", "Unknown"} {
		var out bytes.Buffer
		exit := cli.Run(t.Context(), []string{"backup-destination", "verify", formTarget, "-o", "json"}, cli.Options{Stdout: &out, Stderr: &out,
			Getenv: func(k string) string {
				return map[string]string{"CODENAME_SERVER": stepUpOrigin, "CODENAME_TOKEN": "test-token"}[k]
			},
			NewClient: func(context.Context, cli.Connection) (client.ClientInterface, error) {
				return client.NewClient(stepUpOrigin, client.WithHTTPClient(probeTransport{t, status}))
			}})
		if (exit == 0) != (status == "True") || !json.Valid(out.Bytes()) || !strings.Contains(out.String(), status) {
			t.Fatalf("%v exit=%d %s", status, exit, out.String())
		}
	}
}

func TestBackupDestinationResolvesOnlyReadyOrganizationBackupCredentials(t *testing.T) {
	base := "backup-destination set --name store --bucket archive --endpoint https://s3.example.test --credential-secret-id " + formTarget
	good := `{"kind":"SecretRef","metadata":{"uid":"` + formTarget + `","org":"` + formOrg + `","generation":4},"status":{"version":2,"phase":"Ready","observedGeneration":4,"purpose":"backup","versionRef":"` + formGroup + `"}}`
	api := formAPI{t: t, readOverride: func(r *http.Request) string {
		if r.URL.Path != "/api/v1/organizations/"+formOrg+"/secret-refs/"+formTarget {
			t.Fatal("wrong organization")
		}
		return good
	}}
	exit, out := api.run(base)
	var body client.S3DestinationPlan
	if exit != 0 || api.reads != 1 || json.Unmarshal(api.body, &body) != nil || body.CredentialRef.String() != formGroup {
		t.Fatalf("version was not pinned: %s", out)
	}
	for _, arg := range []string{" --credential-id " + formApp, " --idempotency-key abcdefghijklmnop"} {
		api := formAPI{t: t}
		if code, _ := api.run(base + arg); code == 0 || api.reads != 0 || api.body != nil {
			t.Fatal("ambiguous or replayable resolution")
		}
	}
	for _, change := range [][2]string{
		{formOrg, formProject}, {formTarget, formApp}, {`"backup"`, `"runtime"`}, {`"versionRef"`, `"oldField"`},
		{`"version":2`, `"platformGenerated":true,"version":2`}, {formGroup, formTarget},
		{`"observedGeneration":4`, `"observedGeneration":3`}, {`"version":2`, `"needsReview":true,"version":2`},
		{`"generation":4`, `"generation":4,"project":"` + formProject + `"`}, {`"Ready"`, `"Unknown"`},
	} {
		api := formAPI{t: t, readResult: strings.Replace(good, change[0], change[1], 1)}
		if code, _ := api.run(base); code == 0 || api.body != nil {
			t.Fatalf("accepted invalid credential %s", change[1])
		}
	}
}
