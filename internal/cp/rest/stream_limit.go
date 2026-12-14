package rest

import (
	"sync"

	"github.com/codename-dev/codename/internal/model"
)

// Each open NDJSON stream re-authorizes and polls the 8-connection API pool about once a second.
// The web console opens one stream per page, so 8 per principal leaves room for several tabs;
// 64 keeps idle polling a small fraction of the pool that authorization and revocation share.
const (
	streamsPerPrincipal = 8
	streamsTotal        = 64
)

type streamLimiter struct {
	mu        sync.Mutex
	total     int
	principal map[model.SubjectID]int
}

func newStreamLimiter() *streamLimiter {
	return &streamLimiter{principal: make(map[model.SubjectID]int)}
}

// claim takes one stream slot for the principal. The returned release is idempotent.
func (l *streamLimiter) claim(subject model.SubjectID) (release func(), ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total >= streamsTotal || l.principal[subject] >= streamsPerPrincipal {
		return nil, false
	}
	l.total++
	l.principal[subject]++
	var once sync.Once
	return func() { once.Do(func() { l.free(subject) }) }, true
}

func (l *streamLimiter) free(subject model.SubjectID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.total--
	if l.principal[subject]--; l.principal[subject] <= 0 {
		delete(l.principal, subject)
	}
}
