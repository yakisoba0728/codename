package postgres

import (
	"testing"

	"github.com/codename-dev/codename/internal/domain/supply/preview"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestPreviewStateMapping(t *testing.T) {
	for _, test := range []struct {
		name  string
		phase preview.Phase
		text  string
	}{
		{"absent", preview.Absent, "absent"},
		{"active", preview.Active, "active"},
		{"retired", preview.Retired, "retired"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := previewPhases[test.phase]; got != test.text {
				t.Fatalf("phase text = %q, want %q", got, test.text)
			}
			state, err := previewState(7, sqlgen.LockPreviewPullRow{Phase: test.text, CandidateGeneration: 3, ObservedFence: 9})
			if err != nil || state.Phase != test.phase || state.Generation != 3 || state.Fence != 9 || state.Number != 7 {
				t.Fatalf("state = %+v, %v", state, err)
			}
			if params := finishPullRequestParams(sqlgen.LockPreviewPullParams{Number: 7}, state); params.Phase != test.text {
				t.Fatalf("stored phase = %q", params.Phase)
			}
		})
	}
	if _, err := previewState(7, sqlgen.LockPreviewPullRow{Phase: "paused"}); err == nil {
		t.Fatal("an unknown phase was accepted")
	}
	for effect, text := range map[preview.Effect]string{preview.Deploy: "deploy", preview.Retire: "retire"} {
		if previewEffects[effect] != text {
			t.Fatalf("effect %d text = %q, want %q", effect, previewEffects[effect], text)
		}
	}
}

func TestPreviewFinishKeepsExpiryOnlyForActive(t *testing.T) {
	row := sqlgen.LockPreviewPullRow{
		Phase: "retired", CandidateGeneration: 2, HeadSha: pgtype.Text{String: "a", Valid: true},
		Reason: pgtype.Text{String: string(preview.Closed), Valid: true},
	}
	state, err := previewState(7, row)
	if err != nil {
		t.Fatal(err)
	}
	params := finishPullRequestParams(sqlgen.LockPreviewPullParams{Number: 7}, state)
	if params.ExpiresAt.Valid || !params.HeadSha.Valid || params.Reason.String != "closed" {
		t.Fatalf("retired params = %+v", params)
	}
}
