package cli_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	consumerID   = "00000000-0000-4000-8000-000000000009"
	bindDatabase = "data-service bind api --app-id " + consumerID + " --database-id " + formApp + " --base-generation 7"
)

func databaseClientSpec() string {
	return `{"source":{"image":"registry.example.test/team/api:1"},"services":{"web":{"type":"web","availability":"replicated","ports":[{"name":"http","port":8080,"protocol":"http"}],"env":{"MODE":"production"}}},"placements":[{"name":"primary","service":"web","replicas":1,"groupRef":"` + formGroup + `"}]}`
}

func databaseClientAPI(t *testing.T, database, clientSpec string) *formAPI {
	t.Helper()
	return &formAPI{t: t, readOverride: func(r *http.Request) string {
		switch r.URL.Path {
		case dataAppPath:
			return database
		case dataScopePath + "/applications/" + consumerID:
			return `{"kind":"Application","metadata":` + dataMetadata("api", consumerID) + `,"spec":` + clientSpec + `}`
		case dataScopePath + "/applications":
			return `{"items":[{"kind":"Application","metadata":` + dataMetadata("api", consumerID) + `}]}`
		default:
			return dataReads(t, r)
		}
	}}
}

func clientLinkPlan(t *testing.T, api *formAPI, args string) client.ApplicationSpec {
	t.Helper()
	code, out := api.run(args)
	var plan client.SpecPlan
	if code != 0 || api.postedPath != dataScopePath+"/spec/plan" || json.Unmarshal(api.body, &plan) != nil || len(plan.Documents) != 1 || plan.BaseGenerations["Application/api"] != 7 {
		t.Fatalf("client binding not reviewed: %d %s %s", code, out, api.body)
	}
	doc, err := plan.Documents[0].AsApplicationDeclaration()
	if err != nil || doc.Metadata.Name != "api" {
		t.Fatal("changed a different application")
	}
	return doc.Spec
}

func TestDataServiceBindsAndUnbindsOnlyTheReviewedConsumer(t *testing.T) {
	db := storedDatabase(t)
	api := databaseClientAPI(t, db, databaseClientSpec())
	spec := clientLinkPlan(t, api, strings.Replace(bindDatabase, " --app-id "+consumerID, "", 1)+" --database recovered")
	target := spec.Placements[0].Scheduling.ServerRef
	service := spec.Services["web"]
	raw, err := json.Marshal(service)
	stack, valid := work.DockerStackSpec("api", "web", raw)
	if err != nil || !valid || stack.Database != formApp || target == nil || target.String() != formTarget || (*service.SecretDelivery)[work.DatabasePasswordKey] != "file" {
		t.Fatalf("incomplete profile: %s", raw)
	}
	for _, expected := range []string{work.DatabaseHost(formApp), dataPassword, `"MODE":"production"`, `"PGDATABASE":"recovered"`, `"PGUSER":"postgres"`} {
		if !strings.Contains(string(raw), expected) {
			t.Fatalf("missing %s in %s", expected, raw)
		}
	}
	updated, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	unlink := databaseClientAPI(t, db, string(updated))
	detached := clientLinkPlan(t, unlink, strings.Replace(bindDatabase, " bind ", " unbind ", 1))
	raw, _ = json.Marshal(detached.Services["web"])
	if unlink.reads != 1 || strings.Contains(string(raw), "POSTGRES") || !strings.Contains(string(raw), `"MODE":"production"`) ||
		detached.Placements[0].Scheduling.ServerRef.String() != formTarget {
		t.Fatal("binding removal changed other application settings")
	}
	if code, _ := databaseClientAPI(t, db, string(updated)).run(bindDatabase); code == 0 {
		t.Fatal("overwrote existing settings")
	}
}

func TestDataServiceBindingRejectsDifferentScopePinsAndExistingEnvironment(t *testing.T) {
	db, spec := storedDatabase(t), databaseClientSpec()
	for _, tc := range []struct{ app, client, line string }{
		{strings.Replace(db, formProject, formTarget, 1), spec, bindDatabase},
		{db, strings.Replace(spec, `"MODE"`, `"PGHOST"`, 1), bindDatabase},
		{db, strings.Replace(spec, `"replicas":1`, `"replicas":2`, 1), bindDatabase},
		{db, strings.Replace(spec, formGroup, formOrg, 1), bindDatabase},
		{db, strings.Replace(spec, `"replicas":1`, `"replicas":1,"scheduling":{"serverRef":"`+formOrg+`"}`, 1), bindDatabase},
		{db, spec, strings.Replace(bindDatabase, "generation 7", "generation 8", 1)},
		{db, spec, bindDatabase + " --database template0"},
	} {
		api := databaseClientAPI(t, tc.app, tc.client)
		if code, _ := api.run(tc.line); code == 0 || api.body != nil {
			t.Fatalf("unsafe binding planned: %s", api.body)
		}
	}
}
