package cli

import (
	"context"
	"encoding/json"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
)

func exposedOperation(id string) (operation, error) {
	for _, op := range operations {
		if op.ID == id && op.exposed && op.call != nil {
			return op, nil
		}
	}
	return operation{}, issue(errcode.CLI001, "unavailable", "")
}

// Reuse the generated parameter decoding and reply ownership of ordinary
// read commands. The caller consumes and closes the reply through a JSON reader.
func callRead(ctx context.Context, api client.ClientInterface, action string, ids []client.UID, params any) (reply, error) {
	op, err := exposedOperation(action)
	if err != nil || op.Flow != "read" || len(op.paths) != len(ids) {
		return reply{}, issue(errcode.CLI001, "unavailable", "")
	}
	data, err := json.Marshal(params)
	if err != nil {
		return reply{}, err
	}
	return op.call(ctx, api, request{ids: ids, params: data})
}
