package bootstrap

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

func previewStateRoot(path string) (*os.Root, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Base(path) != previewStateName {
		return nil, cpipc.ErrConfig
	}
	root, err := openSigningDirectory(filepath.Dir(path))
	if err != nil {
		return nil, cpipc.ErrConfig
	}
	info, err := root.Stat(".")
	if err != nil || !validate.OwnerIs(info, int64(os.Geteuid())) || info.Mode().Perm()&0o027 != 0 {
		_ = root.Close()
		return nil, cpipc.ErrConfig
	}
	current, err := root.Lstat(previewStateName)
	if !errors.Is(err, fs.ErrNotExist) && (err != nil || !current.Mode().IsRegular() || current.Mode().Perm()&0o027 != 0 || !validate.OwnedByUID(current, os.Geteuid())) {
		_ = root.Close()
		return nil, cpipc.ErrConfig
	}
	return root, nil
}

func checkPreviewStatePath(path string) error {
	root, err := previewStateRoot(path)
	if err != nil {
		return err
	}
	return root.Close()
}

func publishPreviewState(path, encoded string) error {
	if encoded == "" || len(encoded) > previewaccess.MaxState {
		return cpipc.ErrConfig
	}
	root, err := previewStateRoot(path)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	tmp := "." + previewStateName + "-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(tmp) }()
	if _, err = f.WriteString(encoded); err == nil {
		err = f.Chmod(0o640)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := root.Rename(tmp, previewStateName); err != nil {
		return err
	}
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
