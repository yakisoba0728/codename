package work

import (
	"regexp"
	"strings"
)

// BackupOrigin is the applied Docker resource reviewed by the node owner.
// Database is empty for a stopped-volume archive. A logical database dump
// always names the database and never contains a filesystem image.
type BackupOrigin struct {
	Installation, Organization, Target ID
	Environment, Application, Resource ID
	Revision, Claim                    ID
	Generation                         Generation
	Fence                              ResourceFence
	Instance                           uint64
	Image                              Digest
	Database                           string `json:",omitempty"`
}

func (o BackupOrigin) Valid() bool {
	for _, id := range []ID{o.Installation, o.Organization, o.Target, o.Environment, o.Application, o.Resource, o.Revision, o.Claim} {
		if id == (ID{}) {
			return false
		}
	}
	return o.Generation > 0 && o.Fence > 0 && o.Image != (Digest{}) && (o.Database == "" || ValidBackupDatabase(o.Database))
}

// Restrict identifiers in the local PostgreSQL tools. The private staging
// prefix can never be a user database name or a requested destination.
var backupDatabase = regexp.MustCompile("^[a-z][a-z0-9_]{0,62}$")

func ValidBackupDatabase(name string) bool {
	return backupDatabase.MatchString(name) && name != "template0" && name != "template1" && !strings.HasPrefix(name, "cn_restore_")
}
