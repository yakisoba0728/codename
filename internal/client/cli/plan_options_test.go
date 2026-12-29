package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

const (
	formOrg     = "00000000-0000-4000-8000-000000000001"
	formProject = "00000000-0000-4000-8000-000000000002"
	formEnv     = "00000000-0000-4000-8000-000000000003"
	formApp     = "00000000-0000-4000-8000-000000000004"
	formGroup   = "00000000-0000-4000-8000-000000000005"
	formTarget  = "00000000-0000-4000-8000-000000000006"
)

type formAPI struct {
	t                                  *testing.T
	reads                              int
	body                               []byte
	wrongScope, multiple               bool
	readResult, postedPath, postResult string
	postedKey                          string
	serverPages                        []string
	readOverride                       func(*http.Request) string
}

func (f *formAPI) Do(r *http.Request) (*http.Response, error) {
	f.t.Helper()
	data := `{"kind":"ChangePlan"}`
	status := http.StatusCreated
	switch r.Method {
	case "GET":
		f.reads++
		data, status = f.read(r), http.StatusOK
	case "POST":
		f.postedPath = r.URL.Path
		f.postedKey = r.Header.Get("Idempotency-Key")
		if f.postResult != "" {
			data = f.postResult
		}
		if f.body != nil || f.postedKey == "" || strings.HasSuffix(r.URL.Path, "/apply") {
			f.t.Fatalf("unexpected additional or unkeyed request %s", r.URL.Path)
		}
		var err error
		f.body, err = io.ReadAll(r.Body)
		if err != nil {
			f.t.Fatal(err)
		}
	default:
		f.t.Fatalf("unexpected method %s", r.Method)
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
}

func (f *formAPI) run(line string) (int, string) {
	return f.invoke(append(strings.Fields(line), "--dry-run", "--output", "json")...)
}

func (f *formAPI) invoke(args ...string) (int, string) {
	var out bytes.Buffer
	exit := cli.Run(f.t.Context(), args, cli.Options{Stdout: &out, Stderr: &out, Getenv: func(k string) string {
		return map[string]string{"CODENAME_SERVER": stepUpOrigin, "CODENAME_TOKEN": "test-token", "CODENAME_ORG": formOrg, "CODENAME_PROJECT": formProject, "CODENAME_ENVIRONMENT": formEnv}[k]
	}, NewClient: func(context.Context, cli.Connection) (client.ClientInterface, error) {
		return client.NewClient(stepUpOrigin, client.WithHTTPClient(f))
	}})
	return exit, out.String()
}

func TestPlanOptions(t *testing.T) {
	digest := "sha256:" + strings.Repeat("b", 64)
	sha := strings.Repeat("e", 40)
	for _, tc := range []struct {
		cmd   string
		reads int
		json  string
	}{
		{"project create --name demo", 0, `{"name":"demo","baseGeneration":0}`},
		{"secret bind " + formTarget + " --app-name hello --key DATABASE_URL --version 2", 3,
			`{"applicationRef":"` + formApp + `","baseGeneration":7,"service":"web","key":"DATABASE_URL","version":2,"delivery":"file"}`},
		{"secret bind " + formTarget + " --app-id " + formApp + " --base-generation 4 --service worker --key JOB_KEY --version 1 --delivery compat", 0,
			`{"applicationRef":"` + formApp + `","baseGeneration":4,"service":"worker","key":"JOB_KEY","version":1,"delivery":"compat"}`},
		{"secret revoke " + formTarget + " --base-generation 3", 0, `{"baseGeneration":3}`},
		{"env create --name staging --protected=false", 0, `{"name":"staging","baseGeneration":0,"protected":false}`},
		{"registry set --name images --image registry.example.test/team/hello:release", 0, `{"name":"images","baseGeneration":0,"origin":"https://registry.example.test","repository":"team/hello"}`},
		{"placement-group set --name lab --server-id " + formTarget, 0, `{"name":"lab","baseGeneration":0,"spec":{"runtime":"docker","targetRefs":[{"kind":"Server","uid":"` + formTarget + `"}]}}`},
		{"placement-group set --name lab --cluster-id " + formTarget, 0, `{"name":"lab","baseGeneration":0,"spec":{"runtime":"kubernetes","targetRefs":[{"kind":"Cluster","uid":"` + formTarget + `"}]}}`},
		{"app create hello --group-id " + formGroup + " --image registry.example.test/team/hello:release --port 3000", 0,
			`{"baseGenerations":{"Application/hello":0},"documents":[{"apiVersion":"codename.example/v1alpha1","kind":"Application","metadata":{"name":"hello"},"spec":{"source":{"image":"registry.example.test/team/hello:release"},"services":{"web":{"type":"web","availability":"replicated","ports":[{"name":"http","protocol":"http","port":3000}]}},"placements":[{"name":"default","groupRef":"` + formGroup + `","replicas":1,"service":"web"}]}}]}`},
		{"app deploy " + formApp + " --digest " + digest, 1, `{"baseGeneration":7,"oci":{"digest":"` + digest + `"}}`},
		{"app deploy hello --digest " + digest, 3, `{"baseGeneration":7,"oci":{"digest":"` + digest + `"}}`},
		{"route set --name edge --host app.example.test --app-name hello --group-id " + formGroup, 2,
			`{"baseGeneration":0,"name":"edge","spec":{"applicationRef":"` + formApp + `","host":"app.example.test","service":"web","port":"http","routing":{"mode":"single","groupRefs":["` + formGroup + `"]},"exposure":{"mode":"edge"},"dns":{"mode":"manual"}}}`},
		{"deploy " + formApp + " --source-sha " + sha + " --build-pool-id " + formGroup, 1, `{"baseGeneration":7,"git":{"sourceSha":"` + sha + `","buildPoolRef":"` + formGroup + `"}}`},
		{"artifact submit " + formApp + " --registry-id " + formGroup + " --source-sha " + sha + " --digest " + digest + " --base-generation 2", 0, `{"baseGeneration":2,"registryRef":"` + formGroup + `","sourceSha":"` + sha + `","digest":"` + digest + `"}`},
		{"app scale " + formApp + " --replicas 2", 1, `{"baseGeneration":7,"replicas":2,"placementRef":"` + formTarget + `"}`},
		{"app scale " + formApp + " --replicas 0", 1, `{"baseGeneration":7,"replicas":0,"placementRef":"` + formTarget + `"}`},
		{"app scale " + formApp + " --replicas 0 --base-generation 7 --placement-id " + formTarget, 0, `{"baseGeneration":7,"replicas":0,"placementRef":"` + formTarget + `"}`},
		{"app restart " + formApp + " --service web", 1, `{"baseGeneration":7,"service":"web"}`},
		{"release rollback " + formApp + " --previous", 1, `{"baseGeneration":7,"placementRef":"` + formTarget + `"}`},
		{"route set --name edge --host app.example.test --app-id " + formApp + " --group-id " + formGroup, 0,
			`{"baseGeneration":0,"name":"edge","spec":{"applicationRef":"` + formApp + `","host":"app.example.test","service":"web","port":"http","routing":{"mode":"single","groupRefs":["` + formGroup + `"]},"exposure":{"mode":"edge"},"dns":{"mode":"manual"}}}`},
	} {
		t.Run(strings.Fields(tc.cmd)[0], func(t *testing.T) {
			api := formAPI{t: t}
			exit, out := api.run(tc.cmd)
			var got, want any
			if exit != 0 || api.reads != tc.reads || json.Unmarshal(api.body, &got) != nil || json.Unmarshal([]byte(tc.json), &want) != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("exit %d after %d reads, got %s, want %s, output %s", exit, api.reads, api.body, tc.json, out)
			}
		})
	}
}

func TestNamedPlanSelectors(t *testing.T) {
	digest := "sha256:" + strings.Repeat("f", 64)
	for _, pair := range [][2]string{
		{"app create hello --image registry.example.test/team/hello --group-name primary", "app create hello --image registry.example.test/team/hello --group-id " + formGroup},
		{"route set --name edge --host app.example.test --app-name hello --group-name primary", "route set --name edge --host app.example.test --app-id " + formApp + " --group-id " + formGroup},
		{"artifact submit hello --registry-name images --digest " + digest, "artifact submit " + formApp + " --registry-id " + formGroup + " --digest " + digest},
		{"app deploy hello --registry-name images --digest " + digest, "app deploy " + formApp + " --registry-id " + formGroup + " --digest " + digest},
	} {
		byName, byID := formAPI{t: t}, formAPI{t: t}
		nameCode, nameOutput := byName.run(pair[0])
		idCode, idOutput := byID.run(pair[1])
		if nameCode != 0 || idCode != 0 || byName.reads <= byID.reads || len(byID.body) == 0 || !bytes.Equal(byName.body, byID.body) {
			t.Fatalf("selector mismatch %q: %v %s %s / %v %s %s", pair[0], nameCode, nameOutput, byName.body, idCode, idOutput, byID.body)
		}
	}
	cmd := "app create hello --image registry.example.test/team/hello --group-name primary"
	for _, api := range []*formAPI{{t: t, wrongScope: true}, {t: t, multiple: true}} {
		if exit, _ := api.run(cmd); exit == 0 || api.body != nil {
			t.Fatal("resolved a group outside the scope or duplicated on a later page")
		}
	}
	for _, line := range []string{cmd + " --group-id " + formGroup, cmd + " --idempotency-key abcdefghijklmnopqrstuvwxyz",
		"artifact submit " + formApp + " --digest " + digest + " --registry-name images --registry-id " + formGroup} {
		api := formAPI{t: t}
		if exit, _ := api.run(line); exit == 0 || api.body != nil || api.reads != 0 {
			t.Fatalf("unexpected request for %s", line)
		}
	}
}

func TestPlanOptionsRejectAmbiguousTargets(t *testing.T) {
	for _, line := range []string{"app create hello --image busybox --group-id " + formGroup,
		"app scale " + formApp + " --replicas -1", "app scale " + formApp, "app scale " + formApp + " --replicas 101",
		"app restart " + formApp + " --all --service web",
		"app deploy " + formApp + " --source-sha " + strings.Repeat("a", 40) + " --digest sha256:" + strings.Repeat("a", 64),
		"project create --name demo --from-stdin", "app scale " + formApp + " --replicas 2 --base-generation 3",
		"placement-group set --name prod --server-id " + formTarget + " --cluster-id " + formGroup,
		"app restart " + formApp + " --service web --idempotency-key abcdefghijklmnopqrstuvwxyz"} {
		api := formAPI{t: t}
		if exit, _ := api.run(line); exit == 0 || api.body != nil || api.reads != 0 {
			t.Fatalf("accepted or sent %s", line)
		}
	}
	for _, wrongScope := range []bool{false, true} {
		api := formAPI{t: t, wrongScope: wrongScope, multiple: !wrongScope}
		if exit, _ := api.run("release rollback " + formApp + " --previous"); exit == 0 || api.body != nil || api.reads != 1 {
			t.Fatal("submitted rollback for an ambiguous or wrong target")
		}
	}
}

func (f *formAPI) read(r *http.Request) string {
	f.t.Helper()
	if f.readOverride != nil {
		return f.readOverride(r)
	}
	if f.serverPages != nil {
		return f.readServerPage(r)
	}
	if f.readResult != "" {
		return f.readResult
	}
	var data string
	if r.URL.Path == "/api/v1/organizations/"+formOrg+"/placement-groups" {
		org := formOrg
		if f.wrongScope {
			org = formEnv
		}
		item := fmt.Sprintf(`{"kind":"PlacementGroup","metadata":{"name":"primary","org":"%s","uid":"%s"}}`, org, formGroup)
		if f.multiple && r.URL.Query().Get("pageToken") == "" {
			data = `{"items":[` + item + `],"nextPageToken":"next"}`
		} else {
			data = `{"items":[` + item + `]}`
		}
		return data
	}
	if r.URL.Path == "/api/v1/organizations/"+formOrg+"/registries" {
		data = `{"items":[{"name":"images","uid":"` + formGroup + `"}]}`
		return data
	}
	if strings.HasSuffix(r.URL.Path, "/applications") {
		switch r.URL.Query().Get("pageToken") {
		case "":
			data = `{"items":[],"nextPageToken":"page2"}`
		case "page2":
			data = fmt.Sprintf(`{"items":[{"kind":"Application","metadata":{"name":"hello","org":"%s","project":"%s","environment":"%s","uid":"%s","generation":7}}]}`, formOrg, formProject, formEnv, formApp)
		default:
			f.t.Fatal("wrong continuation cursor")
		}
		return data
	}
	if r.URL.Path != "/api/v1/organizations/"+formOrg+"/projects/"+formProject+"/environments/"+formEnv+"/applications/"+formApp {
		f.t.Fatal(r.URL.Path)
	}
	env, extra := formEnv, ""
	if f.wrongScope {
		env = formGroup
	}
	if f.multiple {
		extra = `,{"name":"other","placementRef":"` + formGroup + `"}`
	}
	data = fmt.Sprintf(`{"kind":"Application","metadata":{"org":"%s","project":"%s","environment":"%s","uid":"%s","generation":7},"status":{"placements":[{"name":"default","placementRef":"%s"}%s]}}`, formOrg, formProject, env, formApp, formTarget, extra)
	return data
}
