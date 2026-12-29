package cli

import (
	"fmt"
	"io"
	"strings"
)

// Show the reviewed generation alongside the IDs used by the backup commands.
// A policy's phase may be Unknown even after many successful scheduled jobs.
func (s *session) storageRows(w io.Writer, items []any, kind string) error {
	header := s.message("VOLUME\tID\tGENERATION\tSERVER\tSIZE\tACCESS", "볼륨\tID\t세대\t서버\t크기\t접근")
	switch kind {
	case "Backup":
		header = s.message("BACKUP ID\tGENERATION\tPOLICY\tPHASE\tCOMPLETED\tVERIFIED", "백업 ID\t세대\t정책\t상태\t완료 시각\t검증 시각")
	case "BackupPolicy":
		header = s.message("POLICY\tID\tGENERATION\tINSTALLATION\tDESTINATION\tSCHEDULE\tDAYS\tLAST SUCCESS\tISSUES",
			"정책\tID\t세대\t설치 ID\t저장소\t주기\t보관 일수\t최근 성공\t문제")
	}
	if _, err := fmt.Fprintln(w, header); err != nil {
		return err
	}
	for _, item := range items {
		row, _ := item.(map[string]any)
		meta, _ := row["metadata"].(map[string]any)
		spec, _ := row["spec"].(map[string]any)
		status, _ := row["status"].(map[string]any)
		fields := []any{meta["name"], meta["uid"], meta["generation"]}
		switch kind {
		case "BackupPolicy":
			success, issues := backupPolicyState(status)
			fields = append(fields, spec["targetRef"], spec["destinationRef"], spec["schedule"], spec["retentionDays"], success, issues)
		case "Backup":
			fields = append(fields[1:], spec["policyRef"], status["phase"], status["completedAt"], status["verifiedAt"])
		default:
			fields = append(fields, spec["serverRef"], spec["size"], spec["accessMode"])
		}
		values := make([]string, len(fields))
		for i, value := range fields {
			values[i] = first(cell(value), "-")
		}
		if _, err := fmt.Fprintln(w, strings.Join(values, "\t")); err != nil {
			return err
		}
	}
	return nil
}

func backupPolicyState(status map[string]any) (string, string) {
	var success string
	var issues []string
	conditions, _ := status["conditions"].([]any)
	for _, raw := range conditions {
		condition, _ := raw.(map[string]any)
		if condition["type"] == "BackupSucceeded" && condition["status"] == "True" {
			success = textField(condition, "lastTransitionTime")
		} else if condition["status"] == "False" {
			issues = append(issues, textField(condition, "reason"))
		}
	}
	return success, strings.Join(issues, ", ")
}
