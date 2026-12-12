//go:build !linux

package session

import "context"

const serverMetricsAvailable = false

func (*live) collectServerMetrics(context.Context) {}
