//go:build !unix

package roleexec

import (
	"context"
	"errors"
)

// Run is unavailable without Unix process credentials.
func Run(context.Context, int, []string) ([]byte, error) { return nil, errors.ErrUnsupported }

func RunWithInput(context.Context, int, []string, []byte) ([]byte, error) {
	return nil, errors.ErrUnsupported
}
