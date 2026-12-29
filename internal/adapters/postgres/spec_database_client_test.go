package postgres

import (
	"encoding/json"
	"testing"

	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
)

func TestDatabaseClientsAreExclusiveAndMustUseExactPinAndSecret(t *testing.T) {
	db := managedpg.Instance{Server: work.ID{1}, Password: work.ID{2}, Spec: managedpg.Spec{GroupRef: work.ID{3}}}
	p := specPlacement{Service: "web", GroupRef: db.GroupRef, Replicas: 1}
	p.Scheduling.ServerRef = db.Server
	secret, _ := json.Marshal(map[string]work.ID{"secretRef": db.Password})
	service := specService{Availability: "replicated", Env: map[string]json.RawMessage{work.DatabasePasswordKey: secret}}
	if !databaseClientMatches(p, "web", service, db) {
		t.Fatal("valid binding rejected")
	}
	other := db
	other.Password = work.ID{5}
	if databaseClientMatches(p, "web", service, other) {
		t.Fatal("accepted another secret")
	}
	p.Scheduling.ServerRef = work.ID{6}
	if databaseClientMatches(p, "web", service, db) {
		t.Fatal("accepted another server")
	}
	doc := plans.SpecificationDocument{Kind: "Application", Spec: json.RawMessage(`{"services":{"web":{"env":{"CODENAME_POSTGRESQL_APPLICATION":"` + work.ID{4}.String() + `"}}}}`)}
	if !uniqueDatabaseClients([]plans.SpecificationDocument{doc}) || uniqueDatabaseClients([]plans.SpecificationDocument{doc, doc}) {
		t.Fatal("multiple clients in one plan")
	}
}
