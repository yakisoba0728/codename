package github

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/codename-dev/codename/internal/transport/egress/githubread"
)

type pollStatus int

func (status pollStatus) Error() string { return fmt.Sprintf("%v: status %d", ErrResponse, status) }
func (pollStatus) Unwrap() error        { return ErrResponse }

// A moved or inaccessible repository needs a new identity check. Transient
// outages and rate limits give no reason to mint another installation token.
func invalidatesPollToken(err error) bool {
	if !errors.Is(err, ErrResponse) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var status pollStatus
	if errors.As(err, &status) && (status == 408 || status == 429 || (status >= 500 && status < 600)) {
		return false
	}
	return true
}

// The reader echoes the request validator for a 304. Check the actual
// provider headers first, while an omitted and a conflicting tag differ.
func (c *Client) sendPoll(ctx context.Context, scope, method, address string, headers map[string][]string, body []byte) (int, map[string][]string, []byte, error) {
	status, response, data, err := c.sendRequest(ctx, scope, method, address, headers, body)
	if err != nil {
		return 0, nil, nil, err
	}
	if status != 200 && status != 304 {
		clear(data)
		return 0, nil, nil, pollStatus(status)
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
