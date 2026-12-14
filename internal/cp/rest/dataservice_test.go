package rest

import (
	"encoding/json"
	"testing"

	"github.com/codename-dev/codename/internal/domain/plans/dataservice"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/work"
)

// The data service card reuses the Application pipeline, so its rendering must
// stay a contract-valid Application that declaration review accepts.
func TestRenderedDataServiceIsContractApplication(t *testing.T) {
	spec, field := dataservice.Parse("main-db", json.RawMessage(`{"engine":"postgresql","version":"18",
		"volumeClaimRef":"0190f3a8-5b1c-7d2e-8f3a-4b5c6d7e8f90","groupRef":"0190f3a8-5b1c-7d2e-8f3a-4b5c6d7e8f91"}`))
	if field != "" {
		t.Fatal(field)
	}
	host, hostErr := work.ParseID("0190f3a8-5b1c-7d2e-8f3a-4b5c6d7e8f92")
	password, passwordErr := work.ParseID("0190f3a8-5b1c-7d2e-8f3a-4b5c6d7e8f93")
	if hostErr != nil || passwordErr != nil {
		t.Fatal(hostErr, passwordErr)
	}
	doc, err := dataservice.Render("main-db", spec, dataservice.Volume{AccessMode: "ReadWriteOnce", ServerRef: host}, password)
	if err != nil {
		t.Fatal(err)
	}
	contract, err := server.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(doc.Spec, &value); err != nil {
		t.Fatal(err)
	}
	if err := contract.Components.Schemas["ApplicationSpec"].Value.VisitJSON(value); err != nil {
		t.Fatalf("ApplicationSpec 스키마: %v", err)
	}
	if field := invalidDeclaration(declaration{Kind: doc.Kind, Metadata: server.InputMetadata{Name: doc.Name}, Spec: doc.Spec}); field != "" {
		t.Fatalf("선언 검토 거부: %s", field)
	}
}
