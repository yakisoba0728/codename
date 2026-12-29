package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"io"

	openapi "github.com/codename-dev/codename/internal/gen/openapi/client"
	transport "github.com/codename-dev/codename/internal/transport/mcp"
)

//go:generate python3 generate-bindings.py

type apiResponse = transport.Response

type invoke func(context.Context, *openapi.ClientWithResponses, json.RawMessage) (apiResponse, error)

func bind[Input any](call func(context.Context, *openapi.ClientWithResponses, Input) (apiResponse, error)) invoke {
	return func(ctx context.Context, api *openapi.ClientWithResponses, raw json.RawMessage) (apiResponse, error) {
		var input Input
		if err := jsonv2.Unmarshal(raw, &input); err != nil {
			return apiResponse{}, errInvalidInput
		}
		return call(ctx, api, input)
	}
}

func requestBody(raw json.RawMessage) io.Reader {
	if len(raw) == 0 {
		return bytes.NewBufferString("{}")
	}
	return bytes.NewReader(raw)
}

func readResponse(status int, contentType string, body io.ReadCloser) (apiResponse, error) {
	return transport.ReadResponse(status, contentType, body)
}

func logDefaults(params *openapi.GetAppLogsParams) *openapi.GetAppLogsParams {
	if params.Limit == nil {
		params.Limit = new(transport.DefaultLogLimit)
	}
	// The server anchors its default time window in the cursor. Supplying a
	// client timestamp only on page one changes the binding on resume.
	return params
}
