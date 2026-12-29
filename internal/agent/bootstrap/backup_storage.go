package bootstrap

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/codename-dev/codename/internal/platform/backupstream"
	"github.com/codename-dev/codename/internal/platform/execargv"
)

var (
	errLocalArchive      = backupstream.ErrDirectory
	errLocalKeys         = errors.New("check private backup key paths, permissions and key pair")
	errLocalTarget       = errors.New("check the applied Docker workload, scope, claim and fresh restore target")
	errLocalConfirmation = errors.New("review a fresh --dry-run and pass its exact --confirm-plan digest")
	errLocalIntegrity    = errors.New("archive identity, scope, signature or content verification failed")
)

func privateBackupDir(path string) bool {
	return backupstream.CheckPrivateDirectory(path) == nil && execargv.TrustedDirectory(path)
}

func backupDirsSeparate(a, b string) bool {
	return a != b && !strings.HasPrefix(a+string(filepath.Separator), b+string(filepath.Separator)) &&
		!strings.HasPrefix(b+string(filepath.Separator), a+string(filepath.Separator))
}
