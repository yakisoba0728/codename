//go:build integration

package docker_test

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/testkit"
)

func TestR2NodeInstallation(t *testing.T) {
	if os.Getenv("CODENAME_TEST_R2_PRODUCT") != "1" {
		t.Skip("CODENAME_TEST_R2_PRODUCT=1")
	}
	root := buildR2(t)
	ctx, labs := testkit.DinDWithOptions(t, testkit.DinDOptions{Prefix: "cn-r2n-", UnixSocket: true})
	f := r2Setup(t, ctx, root, work.Digest{1})
	f.startRoles()
	daemon := newNode(t, ctx, labs[0], 0)
	public := ed25519.NewKeyFromSeed(f.signSeed[:]).Public().(ed25519.PublicKey)
	setup := r2Config{"InstallationID": r2Installation, "OrganizationID": r2Org, "TargetID": r2Target,
		"CA": filepath.Join(root, "ca.pem"), "CAFingerprint": f.caDigest.String(), "TrustGeneration": 1,
		"SigningKeyID": "work-test", "SigningPublicKey": hex.EncodeToString(public),
		"Gateway": "https://" + f.gateway, "EnrollmentAddress": "https://" + f.enrollment,
		"WorkloadLogBytes": 4 << 20, "DockerSocket": strings.TrimPrefix(daemon.engine.DaemonHost(), "unix://")}
	config := filepath.Join(root, "node.json")
	check(t, os.WriteFile(config, must(json.Marshal(setup)), 0o600))
	node := &r2EnrollingNode{f: f, dir: filepath.Join(root, "installed")}
	command := func(status bool, file string, token []byte) *r2EnrollmentRun {
		t.Helper()
		log := must(os.CreateTemp(root, "node-install-*.log"))
		input := bytes.NewReader(append(bytes.Clone(token), '\n'))
		process, wait, err := execargv.StartProductFixtureNode(ctx, filepath.Join(root, "codename-agent"), node.dir, file, status, input, log)
		check(t, err)
		return node.watchEnrollment(process, wait, log)
	}
	expect := func(run *r2EnrollmentRun, phase string) {
		t.Helper()
		if code := run.exit(); code != 0 || !strings.Contains(run.output(), "local status "+phase+" ") {
			t.Fatalf("wanted %s, exit %d: %s", phase, code, run.output())
		}
	}
	registration, scope, token := f.mintEnrollmentToken()
	first := command(false, config, token)
	first.waitFor("is waiting for approval")
	if first.interrupt() != 2 {
		t.Fatal("interrupted installer did not stop")
	}
	expect(command(true, "", nil), "awaiting-result")
	resumed := command(false, "", nil)
	resumed.waitFor("is waiting for approval")
	if first.fingerprint() != resumed.fingerprint() {
		t.Fatal("resume replaced the pending enrollment")
	}
	f.approveEnrollment(registration, scope, resumed.fingerprint())
	expect(resumed, "enrolled")
	node.assertEnrolled(registration)
	expect(command(false, "", nil), "enrolled")
	expect(command(true, "", nil), "enrolled")

	installed := f.source(filepath.Join(node.dir, "agent.env"))
	if !strings.Contains(installed, `"workloadLogBytes":4194304`) {
		t.Fatal("resuming installation lost the requested log spool size")
	}
	var env []string
	for line := range strings.Lines(installed) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || len(value) < 2 || value[0] != '\'' || value[len(value)-1] != '\'' {
			t.Fatal("malformed installed EnvironmentFile")
		}
		env = append(env, key+"="+value[1:len(value)-1])
	}
	log := must(os.CreateTemp(root, "node-session-*.log"))
	stop := f.startAgentProcess(log, env)
	f.waitWithin(45*time.Second, "installed agent metrics", func() bool {
		var fresh bool
		f.query(`SELECT EXISTS (SELECT FROM agent_progress_checkpoints
WHERE agent_id=$1 AND enrollment_generation=1 AND session_live_until>clock_timestamp()
 AND server_metrics_observed_at>clock_timestamp()-interval '30 seconds'
 AND server_cpu_millicores>=0 AND server_memory_bytes>0 AND server_disk_bytes>0)`, &fresh, registration.String())
		return fresh
	})
	stop()
	expect(command(true, "", nil), "enrolled")
}
