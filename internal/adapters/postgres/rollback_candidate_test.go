package postgres

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestRollbackCandidate(t *testing.T) {
	current := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	older := pgtype.UUID{Bytes: [16]byte{2}, Valid: true}
	oldest := pgtype.UUID{Bytes: [16]byte{3}, Valid: true}
	var none pgtype.UUID
	for _, tc := range []struct {
		name                                    string
		active, healthy, previous, want, target pgtype.UUID
	}{
		{"first deployment", current, current, none, none, current},
		{"new version healthy", current, current, older, older, older},
		{"interrupted rollout", current, older, oldest, older, older},
		{"no active version", none, older, oldest, older, older},
		{"no healthy observation", current, none, older, none, none},
		{"no eligible release", none, none, older, none, none},
		{"repeated revision", current, current, current, none, current},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := rollbackTarget(tc.active, tc.healthy, tc.previous); got != tc.target {
				t.Fatalf("selected %v, want %v", got, tc.target)
			}
			if got := rollbackCandidate(tc.active, tc.healthy, tc.previous); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
