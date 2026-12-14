package bootstrap

import (
	"bytes"
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (f *installFixture) statusJSON(phase string) map[string]any {
	f.t.Helper()
	before := f.served()
	out := f.expect([]string{"status", "--json", "--state-dir", f.dir}, nil, 0, phase)
	var report map[string]any
	if err := json.Unmarshal([]byte(out), &report); err != nil || f.served() != before ||
		report["phase"] != phase || report["role"] != "workload" || report["targetId"] != enrollTarget {
		f.t.Fatalf("unexpected local status for %s: %v", phase, err)
	}
	return report
}

func TestNodeInstallFinishesInterruptedPreparation(t *testing.T) {
	f := newInstallFixture(t)
	f.expect(append(f.args(), "--prepare-only"), nil, 0, "prepared")
	session := f.read("session.json")
	path := filepath.Join(f.dir, "session.json")
	for _, file := range []string{path, f.path("ca.pem"), f.path("input.json")} {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	f.status("preparation-incomplete")
	if len(f.statusJSON("preparation-incomplete")) != 3 || exists(path) {
		t.Fatal("status repaired a partial setup or exposed extra fields")
	}
	f.expect([]string{"install", "--state-dir", f.dir, "--prepare-only"}, nil, 0, "local status prepared")
	if !bytes.Equal(f.read("session.json"), session) || exists(filepath.Join(f.dir, "node.key")) ||
		exists(filepath.Join(f.dir, "agent.env")) || f.served() != 0 {
		t.Fatal("resuming local preparation changed the session or started enrollment")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(f.spec["DockerSocket"].(string)); err != nil {
		t.Fatal(err)
	}
	f.expect([]string{"install", "--state-dir", f.dir}, f.token(), 2, errNodeSocket.Error())
	if exists(path) || f.served() != 0 {
		t.Fatal("interrupted setup skipped preflight")
	}
}

func TestNodeInstallRejectsOversizedGeneratedSessionBeforePublishing(t *testing.T) {
	f := newInstallFixture(t)
	// Keep the input inside the file limit. The generated session also
	// includes several absolute paths that were not in the public input.
	f.spec["SigningKeyID"] = ""
	raw, err := json.Marshal(f.spec)
	if err != nil {
		t.Fatal(err)
	}
	f.spec["SigningKeyID"] = strings.Repeat("k", nodeFileLimit-len(raw)-64)
	f.expect(f.args(), f.token(), 2, errNodeConfig.Error())
	if exists(filepath.Join(f.dir, "ca.pem")) || exists(filepath.Join(f.dir, "install.json")) || f.served() != 0 {
		t.Fatal("the installer committed a setup that cannot be read back")
	}
}

func TestNodeInstallRefusesOrphanedHistory(t *testing.T) {
	f := newInstallFixture(t)
	f.expect(append(f.args(), "--prepare-only"), nil, 0, "prepared")
	session := filepath.Join(f.dir, "session.json")
	args := []string{"install", "--state-dir", f.dir}
	for _, name := range []string{"pending.json", "return-request.json", "node-2.pem", "journal.db-wal", "journal.db-shm"} {
		path := filepath.Join(f.dir, name)
		if err := os.WriteFile(path, []byte("retained"), 0o600); err != nil {
			t.Fatal(err)
		}
		f.expect([]string{"status", "--state-dir", f.dir}, nil, 2, errNodeState.Error())
		f.expect(args, f.token(), 2, errNodeState.Error())
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(session); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{enrollmentStateFile, "node.pem", "agent.env", "current.json", "journal.db", "node-3.pem"} {
		path := filepath.Join(f.dir, name)
		if err := os.WriteFile(path, []byte("retained"), 0o600); err != nil {
			t.Fatal(err)
		}
		f.expect(args, f.token(), 2, errNodeState.Error())
		f.expect(f.args(), f.token(), 2, errNodeState.Error())
		if exists(session) || string(f.read(name)) != "retained" {
			t.Fatalf("adopted or replaced %s", name)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if f.served() != 0 || exists(filepath.Join(f.dir, "node.key")) {
		t.Fatal("orphaned state started enrollment")
	}
}

func TestNodeStatusJSONTracksReceiptAndEnvironment(t *testing.T) {
	f := newInstallFixture(t)
	f.expect(append(f.args(), "--prepare-only"), nil, 0, "prepared")
	if len(f.statusJSON("prepared")) != 3 {
		t.Fatal("unexpected prepared status fields")
	}
	f.interrupt()
	report := f.statusJSON("awaiting-result")
	if len(report) != 6 || report["enrollmentId"] != enrollRequest ||
		report["fingerprint"] != fmt.Sprintf("sha256:%x", sha256.Sum256(f.authority.csr)) ||
		report["requestExpiresAt"] != f.authority.expires.Format(time.RFC3339) {
		t.Fatal("status did not report exactly the public receipt fields")
	}
	f.authority.set(func(a *enrollmentAuthority) { a.phase = "issued" })
	args := []string{"install", "--state-dir", f.dir}
	f.expect(args, nil, 0, "local status enrolled")
	env := filepath.Join(f.dir, "agent.env")
	report = f.statusJSON("enrolled")
	if len(report) != 7 || report["agentId"] != enrollRequest || report["generation"] != float64(1) ||
		report["environment"] != env || report["certificateExpiresAt"] == nil {
		t.Fatal("issued status leaked receipt fields or omitted the installed identity")
	}
	if err := os.Remove(env); err != nil {
		t.Fatal(err)
	}
	report = f.statusJSON("configuration-missing")
	if len(report) != 6 || report["environment"] != nil || exists(env) {
		t.Fatal("status reported or created a missing environment")
	}
}

func TestNodePrepareOnlyRecoversEnvironmentAfterIssuance(t *testing.T) {
	f := newInstallFixture(t)
	f.expect(append(f.args(), "--prepare-only"), nil, 0, "prepared")
	f.interrupt()
	prepare := []string{"install", "--state-dir", f.dir, "--prepare-only"}
	before := f.served()
	env := filepath.Join(f.dir, "agent.env")
	f.expect(prepare, nil, 0, "local status awaiting-result")
	if f.served() != before || exists(env) {
		t.Fatal("local preparation polled or activated a pending request")
	}
	f.authority.set(func(a *enrollmentAuthority) { a.phase = "issued" })
	f.expect([]string{"install", "--state-dir", f.dir}, nil, 0, "local status enrolled")
	saved := f.read("agent.env")
	before = f.served()
	for _, path := range []string{env, f.spec["DockerSocket"].(string)} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	f.expect(prepare, nil, 0, "local status enrolled")
	if f.served() != before || !bytes.Equal(saved, f.read("agent.env")) {
		t.Fatal("local preparation did not restore the issued environment offline")
	}
	if err := os.WriteFile(env, []byte("operator-owned"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.expect(prepare, nil, 2, errNodeState.Error())
	if f.served() != before || string(f.read("agent.env")) != "operator-owned" {
		t.Fatal("local preparation replaced a conflicting environment")
	}
}
