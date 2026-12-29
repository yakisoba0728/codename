package runtime

import (
	"context"
	"time"

	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
)

// PreviewJournal is deliberately separate from LocalJournal: a workload-only
// runtime neither consumes exchange codes nor tracks preview withdrawals.
type PreviewJournal interface {
	AdvancePreview(context.Context, work.ID, previewaccess.Floor) error
	ConsumePreview(context.Context, work.ID, work.ID, int64, time.Time) error
}
