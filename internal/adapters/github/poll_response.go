package github

import (
	"context"
	"errors"
	"strings"

	"github.com/codename-dev/codename/internal/transport/egress/githubread"
)

// The reader echoes the request validator for a 304. Check the actual
// provider headers first, while an omitted and a conflicting tag differ.
func (c *Client) sendPoll(ctx context.Context, scope, method, address string, headers map[string][]string, body []byte) (int, map[string][]string, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, nil, err
	}
	status, response, data, err := c.send(ctx, scope, method, address, headers, body)
	if err != nil || ctx.Err() != nil {
		clear(data)
		return 0, nil, nil, errors.Join(err, ctx.Err())
	}
	if status != 200 && status != 304 {
		return status, response, data, nil
	}
	tag, err := pollETag(response)
	if err != nil {
		clear(data)
		return 0, nil, nil, err
	}
	if status == 304 {
		condition := headers["If-None-Match"]
		if len(condition) != 1 || (tag != "" && condition[0] != tag) {
			clear(data)
			return 0, nil, nil, ErrResponse
		}
	}
	if tag != "" && response["Etag"] == nil {
		response = map[string][]string{"Etag": {tag}}
	}
	return status, response, data, nil
}

func pollETag(header map[string][]string) (string, error) {
	var tag string
	for name, values := range header {
		if !strings.EqualFold(name, "ETag") {
			continue
		}
		if tag != "" || len(values) != 1 || values[0] == "" || !githubread.ValidETag(values[0]) {
			return "", ErrResponse
		}
		tag = values[0]
	}
	return tag, nil
}
