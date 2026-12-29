package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestOperationTableKeepsEveryReclaimBeyondTheStatusCell(t *testing.T) {
	conditions := []map[string]string{
		{"type": "ExecutorAvailable", "message": "unrelated"},
		{"type": "CandidateReclaimed", "message": "step 536877312 result Succeeded"},
		{"type": "CandidateReclaimed.536877320", "message": strings.Repeat("x", 1024)},
		{"type": "CandidateReclaimed.536877321", "message": strings.Repeat("y", 1024)},
		{"type": "CandidateReclaimed.536877322", "message": strings.Repeat("z", 1024)},
		{"type": "CandidateReclaimed.536877323", "message": strings.Repeat("w", 1024)},
		{"type": "CandidateReclaimed.536877313", "message": "step 536877313 result Failed\nstep 536877314 result Unknown\n+3 more"},
	}
	data, err := json.Marshal(map[string]any{
		"kind":   "Operation",
		"status": map[string]any{"conditions": conditions},
	})
	if err != nil {
		t.Fatal(err)
	}
	for lang, heading := range map[string]string{"ko": "잔여 후보 회수", "en": "Retained candidate reclaim"} {
		var stdout bytes.Buffer
		s := session{Options: Options{Stdout: &stdout}, language: lang}
		if err := s.table(data); err != nil {
			t.Fatal(err)
		}
		table := stdout.String()
		if strings.Count(table, heading) != 8 || !strings.Contains(table, "step 536877312 result Succeeded") ||
			!strings.Contains(table, "step 536877313 result Failed") || !strings.Contains(table, "step 536877314 result Unknown") ||
			!strings.Contains(table, "+3 more") {
			t.Fatalf("%s: missing or mislabelled reclaim steps", lang)
		}
	}
}
