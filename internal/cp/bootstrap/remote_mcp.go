package bootstrap

import (
	"os"

	"github.com/codename-dev/codename/internal/cp/rest/mcpauth"
)

// Unset disables both management endpoints. An explicit empty or unreadable
// file is invalid, including after a previously successful startup.
func configuredRemoteMCP() mcpauth.Source {
	path, ok := os.LookupEnv("CODENAME_REMOTE_MCP_FILE")
	if !ok {
		return nil
	}
	uid := os.Geteuid()
	return func() ([]byte, error) { return readSecretKeyFile(path, uid, mcpauth.MaxConfigBytes) }
}
