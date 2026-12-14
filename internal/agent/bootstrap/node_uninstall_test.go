package bootstrap

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestNodeUninstallPreservesEnrollmentAndSupportsSetupRepair(t *testing.T) {
	f := newInstallFixture(t)
	f.authority.phase = "issued"
	f.expect(f.args(), f.token(), 0, "enrolled as agent")
	f.env()
	before := f.served()
	env, session, key := f.read("agent.env"), f.read("session.json"), f.read("node.key")
	args := []string{"uninstall", "--state-dir", f.dir}
	apply := append(args, "--apply")
	f.expect(args, nil, 0, "제거 계획")
	live, err := lockRunningNode()
	if err != nil || live == nil {
		t.Fatalf("could not take running node lock: %v", err)
	}
	f.expect(apply, nil, 2, errNodeInUse.Error())
	if err := live.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(env, f.read("agent.env")) {
		t.Fatal("preview or locked uninstall changed the environment")
	}
	f.expect(apply, nil, 0, "제거 결과")
	if exists(filepath.Join(f.dir, "agent.env")) {
		t.Fatal("environment left after uninstall")
	}
	f.status("configuration-missing")
	f.expect(apply, nil, 0, "제거할 실행 환경 없음")
	f.expect([]string{"install", "--state-dir", f.dir, "--prepare-only"}, nil, 0, "enrolled")
	if !bytes.Equal(env, f.read("agent.env")) || !bytes.Equal(key, f.read("node.key")) ||
		!bytes.Equal(session, f.read("session.json")) || f.served() != before {
		t.Fatal("uninstall or repair changed the registration")
	}
}

func TestNodeUninstallRefusesChangedEnvironment(t *testing.T) {
	f := newInstallFixture(t)
	f.authority.phase = "issued"
	f.expect(f.args(), f.token(), 0, "enrolled as agent")
	path := filepath.Join(f.dir, "agent.env")
	modified := append(f.read("agent.env"), []byte("# local changes\n")...)
	if err := os.WriteFile(path, modified, 0600); err != nil {
		t.Fatal(err)
	}
	f.expect([]string{"uninstall", "--state-dir", f.dir, "--apply"}, nil, 2, errNodeState.Error())
	if !bytes.Equal(f.read("agent.env"), modified) {
		t.Fatal("locally managed file was removed")
	}
}
