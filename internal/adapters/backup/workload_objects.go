package backup

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/platform/clock"
	"github.com/codename-dev/codename/internal/platform/retry"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/egress"
)

type workloadObjects struct {
	store   *S3
	id      work.Digest
	writing bool
}

func (o workloadObjects) part(key string) (string, error) {
	part, ok := strings.CutPrefix(key, "archives/"+o.id.String()+"/")
	if !ok {
		return "", ErrStorage
	}
	if part == "manifest" || part == "transfer" {
		return part, nil
	}
	n, err := strconv.ParseUint(part, 10, 32)
	if err != nil || n >= (1<<40)/ObjectSize || strconv.FormatUint(n, 10) != part {
		return "", ErrStorage
	}
	return part, nil
}

func (o workloadObjects) Get(ctx context.Context, key string) ([]byte, error) {
	part, err := o.part(key)
	if err != nil {
		return nil, err
	}
	return o.store.Get(ctx, part)
}

func (o *workloadObjects) Put(ctx context.Context, key string, body []byte) error {
	part, err := o.part(key)
	if err != nil {
		return err
	}
	// A transfer writes parts in order. A retried --if-due capture may
	// already be complete. Reuse the exact prefix without resending it.
	if !o.writing {
		existing, err := o.store.Get(ctx, part)
		switch {
		case err == nil:
			if !bytes.Equal(existing, body) {
				return ErrObjectConflict
			}
			return nil
		case errors.Is(err, ErrIntegrity):
			return ErrObjectConflict
		case ctx.Err() != nil:
			return ctx.Err()
		}
		// An absent key may return 403 to a writer without ListBucket.
		// A failed lookup never grants permission to replace an object.
		o.writing = true
	}
	// S3.Put requires If-None-Match and accepts an existing part only after
	// reading it back and comparing every byte. Retrying never overwrites.
	return o.store.Put(ctx, part, body)
}

// Repeat only immutable writes and reads, with a short budget inside each
// presigned request's lifetime. Never retry stale credentials or redirects.
type workloadEgress struct{ next ports.Egress }

func (e workloadEgress) Do(ctx context.Context, scope ports.ApprovedDestination, r ports.BoundedRequest) (ports.BoundedResponse, error) {
	if r.FollowRedirects || r.Method != "GET" && (r.Method != "PUT" || !createOnly(r.Header)) {
		return ports.BoundedResponse{}, ErrStorage
	}
	policy := retry.Policy{Attempts: 3, Initial: 250 * time.Millisecond, Maximum: time.Second, Budget: 35 * time.Second}
	start := time.Now()
	for attempt := 1; ; attempt++ {
		response, err := e.next.Do(ctx, scope, r)
		if !repeatWorkloadRequest(response.Status, err) || policy.Wait(ctx, clock.Real{}, start, attempt, 0) != nil {
			return response, err
		}
	}
}

func createOnly(header map[string][]string) bool {
	present := false
	for name, values := range header {
		if !strings.EqualFold(name, "If-None-Match") {
			continue
		}
		if present || len(values) != 1 || values[0] != "*" {
			return false
		}
		present = true
	}
	return present
}

func repeatWorkloadRequest(status int, err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, egress.ErrResponseSize) || errors.Is(err, egress.ErrRequest) || errors.Is(err, ports.ErrDestination) {
		return false
	}
	switch status {
	case 408, 429, 500, 502, 503, 504:
		return true
	case 0:
		return err != nil
	}
	return false
}
