package rest

import (
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/errcode"
)

func TestImportPreviewSettings(t *testing.T) {
	group := server.PreviewGroupDeclaration{
		Kind: "PreviewGroup", Metadata: server.InputMetadata{Name: "web"},
		Spec: server.PreviewGroupSpec{TtlSeconds: 3600, Enabled: true, MaxActive: 3},
	}
	bundle := server.Bundle{Documents: make([]server.Declaration, 49), PreviewGroups: &[]server.PreviewGroupDeclaration{group}}
	docs, err := bundleDocuments(bundle)
	if err != nil || len(docs) != 50 {
		t.Fatalf("expected one combined review, got %d documents and %v", len(docs), err)
	}
	got, err := docs[49].AsPreviewGroupDeclaration()
	if err != nil || got.Kind != group.Kind || got.Metadata.Name != group.Metadata.Name || got.Spec != group.Spec {
		t.Fatal("preview declaration missing or modified during import")
	}
	bundle.Documents = append(bundle.Documents, server.Declaration{})
	if _, err := bundleDocuments(bundle); !errors.Is(err, errcode.REQ006) {
		t.Fatal("import accepted more than 50 declarations across both sections")
	}
}
