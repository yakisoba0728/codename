package bootstrap

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/platform/validate"
)

var errNodeInUse = errors.New("노드 상태 디렉터리를 잠글 수 없습니다. 에이전트 서비스와 자동 재시작을 중지하고 다시 시도하세요.")

// Both installed roles name session.json, even when the service manager
// overrides STATE_DIRECTORY. Manual sessions do not have an install snapshot.
func lockRunningNode() (*os.File, error) {
	path := os.Getenv(sessionConfigEnv)
	if path == "" {
		var runtime struct {
			EnrollmentFile string `json:"enrollmentFile"`
		}
		if json.Unmarshal([]byte(os.Getenv(runtimeConfigEnv)), &runtime) != nil {
			return nil, nil
		}
		path = runtime.EnrollmentFile
	}
	dir := filepath.Dir(path)
	if !nodePath(path) || filepath.Base(path) != "session.json" || !exists(filepath.Join(dir, "install.json")) {
		return nil, nil
	}
	handle, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, errNodeState
	}
	if syscall.Flock(int(handle.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil {
		_ = handle.Close()
		return nil, errNodeInUse
	}
	// A service may have read its environment just before uninstall won the lock.
	if _, err := os.Lstat(filepath.Join(dir, "agent.env")); err != nil {
		_ = handle.Close()
		return nil, errNodeState
	}
	return handle, nil
}

func (n nodeCommand) uninstall(ctx context.Context) error {
	if !execargv.TrustedDirectory(n.dir) {
		return errNodeState
	}
	root, err := os.OpenRoot(n.dir)
	if err != nil {
		return errNodeState
	}
	defer func() { _ = root.Close() }()
	dir, err := root.Open(".")
	if err != nil {
		return errNodeState
	}
	defer func() { _ = dir.Close() }()
	info, err := dir.Stat()
	if err != nil || info.Mode().Perm() != 0o700 || !validate.OwnerIs(info, int64(os.Geteuid())) {
		return errNodeState
	}
	if n.apply {
		if syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			return errNodeInUse
		}
		// Take the installer's update.Lock without creating a directory or lock file.
		lock, meta, err := validate.OpenRegular(root, "lock")
		if err != nil {
			return errNodeLock
		}
		defer func() { _ = lock.Close() }()
		if meta.Mode() != 0o600 || !validate.OwnedByUser(meta) || syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			return errNodeLock
		}
	}
	state, err := n.load()
	if err != nil {
		return err
	}
	current, err := os.Lstat(n.dir)
	if err != nil || !os.SameFile(info, current) {
		return errNodeState
	}
	if state.configured {
		if err := n.uninstallEnvironment(ctx, root, dir, state.env); err != nil {
			return err
		}
	}
	return n.showUninstall(state)
}

func (n nodeCommand) uninstallEnvironment(ctx context.Context, root *os.Root, dir *os.File, expected []byte) error {
	const name = "agent.env"
	file, info, err := validate.OpenRegular(root, name)
	if err != nil {
		return errNodeState
	}
	defer func() { _ = file.Close() }()
	if info.Mode() != 0o600 || !validate.OwnedByUser(info) {
		return errNodeState
	}
	if !n.apply {
		return nil
	}
	// Recheck the exact file within the locked directory just before unlinking.
	body, err := io.ReadAll(io.LimitReader(file, nodeFileLimit+1))
	if err != nil || !bytes.Equal(body, expected) {
		return errNodeState
	}
	current, err := root.Lstat(name)
	if err != nil || !os.SameFile(info, current) || current.Mode() != 0o600 || !validate.OwnedByUser(current) {
		return errNodeState
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if root.Remove(name) != nil || dir.Sync() != nil {
		return errors.New("실행 환경 제거를 확인할 수 없습니다. status로 상태를 다시 확인하세요.")
	}
	return nil
}

func (n nodeCommand) showUninstall(state nodeState) error {
	action := "제거 계획"
	if n.apply {
		action = "제거 결과"
	}
	target := "제거할 실행 환경 없음"
	if state.configured {
		target = n.path("agent.env")
	}
	_, err := fmt.Fprintf(n.output, "%s (%s, target=%s) %s\n"+
		"로컬 상태와 저널, 워크로드, 이미지, 네트워크, 볼륨을 보존합니다.\n"+
		"적용 전 서비스와 자동 재시작을 중지하세요. 기존 등록은 유지됩니다. 영구 은퇴는 CP에서 별도로 진행하세요.\n",
		action, state.session.Role, state.session.TargetID, target)
	return err
}
