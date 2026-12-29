package cpipc

import (
	"context"

	"github.com/codename-dev/codename/internal/platform/work"
)

const previewMethod = "/v1/preview/access"

type previewRef struct {
	Organization work.ID `json:"orgId"`
	Issuance     work.ID `json:"issuanceId"`
}

// The signer accepts only a reference. It never signs a body or destination
// supplied over the socket.
func StartPreviewSigner(ctx context.Context, endpoint Endpoint, issue func(context.Context, work.ID, work.ID) (string, error)) (*Server, error) {
	if issue == nil {
		return nil, ErrConfig
	}
	return serve(ctx, endpoint, map[string]handler{previewMethod: procedure(func(ctx context.Context, ref previewRef) (string, error) {
		if ref.Organization == (work.ID{}) || ref.Issuance == (work.ID{}) {
			return "", ErrDenied
		}
		return issue(ctx, ref.Organization, ref.Issuance)
	})})
}

func NewPreviewClient(endpoint Endpoint) (func(context.Context, work.ID, work.ID) (string, error), error) {
	if err := endpoint.Validate(); err != nil {
		return nil, err
	}
	return func(ctx context.Context, org, id work.ID) (string, error) {
		if org == (work.ID{}) || id == (work.ID{}) {
			return "", ErrDenied
		}
		return call[previewRef, string](ctx, endpoint, previewMethod, previewRef{Organization: org, Issuance: id})
	}, nil
}
