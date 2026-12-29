package work

import "strings"

const (
	DatabaseApplicationKey = "CODENAME_POSTGRESQL_APPLICATION"
	DatabasePasswordKey    = "POSTGRES_PASSWORD"
)

func ValidDatabaseApplication(value string) bool {
	id, err := ParseID(value)
	return err == nil && id != (ID{}) && id.String() == value
}

// DatabaseHost is an alias on a dedicated internal bridge, never a public endpoint.
func DatabaseHost(application string) string { return "db-" + application }

func (s DockerStack) validDatabaseClient() bool {
	if s.Networked() || !ValidDatabaseApplication(s.Database) {
		return false
	}
	values := make(map[string]string)
	for _, v := range s.Environment {
		if !strings.HasPrefix(v.Key, "PG") {
			continue
		}
		values[v.Key] = v.Value
	}
	return len(values) == 4 && values["PGHOST"] == DatabaseHost(s.Database) && values["PGPORT"] == "5432" &&
		values["PGUSER"] == "postgres" && ValidBackupDatabase(values["PGDATABASE"])
}

// A client must hold an actual signed file delivery. A public variable,
// a plaintext value or a compatibility environment secret cannot grant access.
func (s DockerStack) ValidRuntime(refs []RuntimeSecret) bool {
	if !s.Valid(refs) {
		return false
	}
	if s.Database == "" {
		return true
	}
	for _, ref := range refs {
		if ref.Key == DatabasePasswordKey && !ref.Compat && ref.Version != (ID{}) {
			return true
		}
	}
	return false
}
