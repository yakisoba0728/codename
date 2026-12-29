package policy

import "github.com/codename-dev/codename/internal/model"

// ProjectReaderKind is an explicit allowlist. A new read operation (including
// audit, logs, infrastructure, secrets or credentials) conveys no access.
func ProjectReaderKind(action model.Action) string {
	switch string(action) {
	case "listOrg", "getOrg":
		return "Organization"
	case "listProject", "getProject":
		return "Project"
	case "listEnv", "getEnv":
		return "Environment"
	case "listApp", "getApp":
		return "Application"
	default:
		return ""
	}
}
