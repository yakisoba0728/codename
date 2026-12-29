package work

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/codename-dev/codename/internal/platform/validate"
)

// ComposeProjectKey is an explicit opt-in in the reviewed Application.
// A signed work item also binds the service alias. Both names are DNS labels.
const ComposeProjectKey = "CODENAME_COMPOSE_PROJECT"

type PublicVariable struct {
	Key, Value string
}

type DockerStack struct {
	Database               string `json:",omitempty"`
	Project, Service       string
	CPUMillis, MemoryBytes uint64
	Environment            []PublicVariable
}

// Networked is an explicit Compose network opt-in, independent of native
// applications using the same environment and resource settings.
func (s DockerStack) Networked() bool { return s.Project != "" || s.Service != "" }

func (s DockerStack) Empty() bool {
	return s.Database == "" && s.Project == "" && s.Service == "" && s.CPUMillis == 0 && s.MemoryBytes == 0 && len(s.Environment) == 0
}

func (s DockerStack) ApplicationName() string { return s.Project + "-" + s.Service }

func (s DockerStack) Valid(refs []RuntimeSecret) bool {
	if s.Empty() {
		return true
	}
	if s.Database != "" && !s.validDatabaseClient() {
		return false
	}
	if s.Networked() && (!stackLabel(s.Project) || !stackLabel(s.Service) || len(s.ApplicationName()) > 63) {
		return false
	}
	if s.CPUMillis > 1_024_000 || s.MemoryBytes > 1<<50 || (s.MemoryBytes > 0 && s.MemoryBytes < 6<<20) ||
		len(s.Environment) > 128 {
		return false
	}
	reserved := map[string]bool{ComposeProjectKey: true}
	for _, ref := range refs {
		if ref.Key == ComposeProjectKey || ref.Key == DatabaseApplicationKey || (s.Networked() || s.Database != "") && ref.Compat {
			return false
		}
		reserved[ref.Key], reserved[ref.Key+"_FILE"] = true, true
	}
	total := 0
	for i, v := range s.Environment {
		total += len(v.Key) + len(v.Value)
		if total > 64<<10 || reserved[v.Key] || !ValidPublicVariable(v.Key, v.Value) ||
			i > 0 && s.Environment[i-1].Key >= v.Key {
			return false
		}
	}
	return true
}

func stackLabel(name string) bool {
	canonical, err := validate.DNSName(name)
	return err == nil && canonical == name && !strings.Contains(name, ".")
}

var privateValue = regexp.MustCompile(`(?i)-----begin|^\s*(?:bearer|basic)\s+`)
var privateVariable = regexp.MustCompile(`(?i)(password|passwd|passphrase|secret|token|credential|auth|cookie|private|access_?key|api_?key|connection_?string|database_?url|(^|_)(dsn|pwd|key|pass)($|_))`)

// ValidPublicVariable is for explicitly reviewed non-secret configuration.
// Secret values must use SecretRef and the separate encrypted delivery step.
func ValidPublicVariable(key, value string) bool {
	if !ValidRuntimeSecretKey(key) || privateVariable.MatchString(key) || strings.HasSuffix(key, "_FILE") ||
		strings.HasPrefix(key, "CODENAME_") || strings.HasPrefix(key, "LD_") || strings.HasPrefix(key, "DYLD_") ||
		slices.Contains([]string{"PATH", "HOME", "SHELL", "ENV", "BASH_ENV", "IFS"}, key) {
		return false
	}
	return (value == "" || validate.Text(value, 8192) == nil) && !strings.Contains(value, "://") &&
		!strings.ContainsAny(value, "\r\n\x00") && !privateValue.MatchString(value)
}

func SortedVariables(values map[string]string) []PublicVariable {
	var variables []PublicVariable
	for _, key := range slices.Sorted(maps.Keys(values)) {
		variables = append(variables, PublicVariable{key, values[key]})
	}
	return variables
}
