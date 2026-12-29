package cli

import (
	"fmt"
	"io"

	"github.com/codename-dev/codename/internal/platform/redact"
)

// Status may omit placements that have not received an ID yet. Join by name,
// never by array index, so a later placement cannot inherit the wrong target.
func (s *session) appPlacementRows(w io.Writer, app, status map[string]any) error {
	meta, _ := app["metadata"].(map[string]any)
	if _, err := fmt.Fprintln(w, s.message("APPLICATION\tID\tPHASE\tGENERATION\tOBSERVED", "앱\tID\t상태\t세대\t관측 세대")); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n\n", cell(meta["name"]), cell(meta["uid"]),
		cell(status["phase"]), cell(meta["generation"]), first(cell(status["observedGeneration"]), "-")); err != nil {
		return err
	}
	spec, _ := app["spec"].(map[string]any)
	declared, _ := spec["placements"].([]any)
	observed, _ := status["placements"].([]any)
	if len(declared) == 0 && len(observed) == 0 {
		return nil
	}
	ids := make(map[string]string, len(observed))
	for _, item := range observed {
		row, _ := item.(map[string]any)
		name := textField(row, "name")
		if _, exists := ids[name]; exists {
			ids[name] = "-"
		} else {
			ids[name] = textField(row, "placementRef")
		}
	}
	if len(declared) == 0 {
		declared = observed
	}
	if _, err := fmt.Fprintln(w, s.message("PLACEMENT\tPLACEMENT ID\tSERVICE\tDESIRED\tGROUP ID", "배치\t배치 ID\t서비스\t목표 복제 수\t그룹 ID")); err != nil {
		return err
	}
	for _, item := range declared {
		row, _ := item.(map[string]any)
		name := textField(row, "name")
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", cell(name), first(cell(ids[name]), "-"),
			first(cell(row["service"]), "-"), first(cell(row["replicas"]), "-"), first(cell(row["groupRef"]), "-")); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(w)
	return err
}

func (s *session) logRows(w io.Writer, items []any, page map[string]any) error {
	if _, err := fmt.Fprintln(w, s.message("TIME\tSERVICE NAME\tSTREAM\tLOG (UNTRUSTED)", "시각\t서비스 이름\t스트림\t로그 (신뢰할 수 없는 내용)")); err != nil {
		return err
	}
	for _, item := range items {
		row, _ := item.(map[string]any)
		entry, _ := row["entry"].(map[string]any)
		text := (redact.Redactor{}).Text(textField(entry, "text"), maxRecord)
		if entry["truncated"] == true || len(textField(entry, "text")) > maxRecord {
			text += s.message(" [truncated]", " [잘림]")
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", cell(row["at"]), first(cell(row["service"]), "-"),
			first(cell(row["stream"]), cell(entry["source"]), "-"), text); err != nil {
			return err
		}
	}
	gaps, _ := page["gaps"].([]any)
	for _, item := range gaps {
		row, _ := item.(map[string]any)
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", cell(row["at"]), s.message("GAP", "누락 구간"), cell(row["reason"]), cell(row["cursor"])); err != nil {
			return err
		}
	}
	delete(page, "gaps")
	if cursor := textField(page, "cursor"); page["truncated"] == true && validCursor(cursor) {
		_, err := fmt.Fprintln(w, s.message("Continue with the same filters and --cursor", "같은 조회 조건으로 이어서 조회하려면 --cursor"), cursor)
		return err
	}
	return nil
}
