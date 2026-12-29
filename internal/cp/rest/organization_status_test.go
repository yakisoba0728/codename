package rest

import (
	"testing"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/ports"
)

func TestOrganizationSeparatesAIAndResourceGenerations(t *testing.T) {
	var previous string
	for _, disabled := range []bool{false, true} {
		row := ports.HierarchyRecord{Generation: 2, Version: 9, AIWriteDisabled: disabled}
		org, err := organizationView(model.ScopeRef{}, row)
		if err != nil || org.Status == nil || org.Status.AiWrites == nil {
			t.Fatalf("missing organization policy: %v", err)
		}
		if org.Metadata.Generation != 2 || org.Status.ObservedGeneration != 2 ||
			org.Status.AiWrites.PolicyGeneration != 9 || org.Status.AiWrites.Disabled != disabled {
			t.Fatalf("wrong organization policy %+v", org.Status)
		}
		if org.Metadata.ResourceVersion == previous {
			t.Fatal("a changed AI switch must invalidate the prior organization representation")
		}
		previous = org.Metadata.ResourceVersion
	}
}
