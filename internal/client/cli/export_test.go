package cli

import (
	"context"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

func TestCatalogReadValidatesOperationBeforeDispatch(t *testing.T) {
	for _, action := range []string{"unknown", "createToken", "getApproval"} {
		if _, err := callRead(t.Context(), nil, action, nil, nil); err == nil {
			t.Errorf("invalid read %q was accepted", action)
		}
	}
}

// ReadCatalogFixture exercises both generated pagination and the consuming
// readers. HTTP doubles stay in the external test package.
func ReadCatalogFixture(ctx context.Context, api client.ClientInterface, kind string) error {
	ids := make([]client.UID, 3)
	token, lang := "next", "ko"
	var response reply
	var err error
	if kind == "approval" {
		response, err = callRead(ctx, api, "getApproval", ids[:2], client.GetApprovalParams{AcceptLanguage: &lang})
	} else {
		response, err = (namedReference{kind: kind}).list(ctx, api, ids, &token, lang)
	}
	if err != nil {
		return err
	}
	if kind == "approval" {
		_, err = credentialResponse[client.Approval](response, nil)
	} else {
		_, err = reviewedResource[namedPage[namedResource]](response, nil)
	}
	return err
}
