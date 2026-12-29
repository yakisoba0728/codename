//go:build linux && deploy && integration

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestE2E15DefaultWorkloadLogs leaves both agent settings absent. The
// collectors keep writing to disk while the gateway is offline.
func TestE2E15DefaultWorkloadLogs(t *testing.T) {
	s := startFullStack(t, prepareDeployStack)
	own := prepareDeployTenant(t, s, "e2e/log-default")
	other := prepareDeployTenant(t, s.deployVictim(t), "e2e/log-pressure")
	key := newRoleDeploy(t, s, own, other)
	nodes := s.daemons()
	from := time.Now().Add(-time.Minute)
	layout, digest := s.deployImageVariant(t, "marker-default")
	own.deploy(t, nodes[0], layout, digest, key)
	layout, digest = s.deployImageVariant(t, "marker-pressure")
	other.deploy(t, nodes[1], layout, digest, key)

	first := own.defaultLogSource(t, from, "marker-default")
	second := other.defaultLogSource(t, from, "marker-pressure")
	s.stopRole("gateway")
	offline := time.Now()
	// The 4 MiB bound includes the replacement file. One snapshot can
	// occupy 2 MiB, less the space left over after evicting one padded line.
	const snapshot = (4 << 20) / 2
	var normal, full, normalAtCapacity int64
	own.node.session.until(t, "an intact backlog and a full 4 MiB spool", func() bool {
		normal, full = first.size(t), second.size(t)
		if normal > snapshot || full > snapshot {
			t.Fatalf("default snapshot exceeded %d bytes: normal=%d pressure=%d", snapshot, normal, full)
		}
		if full <= snapshot-4096 {
			return false
		}
		// Both workloads write at the same cadence. Keep collecting after
		// reaching capacity to force eviction before the gateway returns.
		if normalAtCapacity == 0 {
			normalAtCapacity = normal
		}
		return normal > 64<<10 && normal-normalAtCapacity >= 8<<10
	})
	t.Logf("offline snapshots: normal %d bytes, pressure %d bytes", normal, full)
	first.checkOffline(t, offline)
	second.checkOffline(t, offline)
	back := time.Now()
	s.restartRole("gateway")
	first.checkReplay(t, from, offline, back, false)
	second.checkReplay(t, from, offline, back, true)
	hidden(t, own.owner.get(t, "deny peer workload logs", other.appPath()+"/logs"))
	hidden(t, other.owner.get(t, "deny owner workload logs", own.appPath()+"/logs"))
	assertRoleCanaries(t, s)
}

type defaultLogSource struct {
	tenant                        *deployTenant
	variant, host, session, spool string
	before                        markerView
}

func (r *deployTenant) defaultLogSource(t *testing.T, from time.Time, variant string) defaultLogSource {
	t.Helper()
	n := r.node
	session, _ := n.identity(t)
	for _, config := range []map[string]any{session, n.workloadConfig(t)} {
		for field := range config {
			if strings.EqualFold(field, "workloadLogBytes") {
				t.Fatal("the fixture configured a workload log bound")
			}
		}
	}
	before := r.waitMarkers(t, from, "initial Docker output", func(v markerView) bool {
		return len(v.hosts(variant)) == 1 && len(v.lines) >= 8
	})
	before.assertOrdered(t, r.stack)
	id := n.sessionID(t)
	if id == "" || len(before.gaps) != 0 {
		t.Fatal("expected a live session and gap-free initial output")
	}
	var epoch string
	require(t, r.stack.admin.QueryRow(t.Context(), `SELECT DISTINCT spool_epoch::text FROM codename.logs
WHERE (org_id,agent_id,application_id)=($1,$2,$3)`, n.org, n.agent, r.application).Scan(&epoch))
	return defaultLogSource{tenant: r, variant: variant, host: before.hosts(variant)[0], session: id,
		spool: filepath.Join(n.dir, "workload-logs", epoch, "spool"), before: before}
}

func (src defaultLogSource) checkOffline(t *testing.T, offline time.Time) {
	t.Helper()
	r := src.tenant
	var arrived bool
	require(t, r.stack.admin.QueryRow(t.Context(), `
SELECT EXISTS (SELECT FROM codename.logs
 WHERE (org_id,agent_id,application_id)=($1,$2,$3) AND observed_at >= $4)`,
		r.node.org, r.node.agent, r.application, offline).Scan(&arrived))
	if arrived || !r.node.session.running() {
		t.Fatal("expected a running collector with all outage output still local")
	}
}

func (src defaultLogSource) size(t *testing.T) int64 {
	t.Helper()
	info, err := os.Stat(src.spool)
	require(t, err)
	return info.Size()
}

func (src defaultLogSource) checkReplay(t *testing.T, from, offline, back time.Time, overflow bool) {
	t.Helper()
	n := src.tenant.node
	n.session.until(t, "a replacement session on the running agent", func() bool {
		id := n.sessionID(t)
		return id != "" && id != src.session
	})
	connected := time.Now()
	view := src.tenant.waitMarkers(t, from, "both streams after reconnect", func(v markerView) bool {
		return v.bothStreams(src.host, connected, time.Now())
	})
	view.assertOrdered(t, src.tenant.stack)
	if len(view.lines) < len(src.before.lines) || !slices.Equal(view.lines[:len(src.before.lines)], src.before.lines) {
		t.Fatal("replay changed the acknowledged prefix")
	}
	for _, line := range view.lines {
		if line.host != src.host || line.variant != src.variant {
			t.Fatal("another workload's marker appeared in the tenant's log")
		}
	}
	if !view.bothStreams(src.host, from, offline) || !view.bothStreams(src.host, offline, back) {
		t.Fatal("stdout or stderr missing before or during the gateway outage")
	}
	if overflow {
		if view.spoolLimitGaps() == 0 || !view.continuesAfterDrop(src.host) {
			t.Fatal("the full default spool did not report loss followed by continued output")
		}
	} else if len(view.gaps) != 0 {
		t.Fatal("a backlog within the default budget lost logs")
	}
}

func (v markerView) bothStreams(host string, from, until time.Time) bool {
	var stdout, stderr bool
	for _, line := range v.lines {
		if line.host == host && !line.at.Before(from) && line.at.Before(until) {
			stdout = stdout || line.stream == "stdout"
			stderr = stderr || line.stream == "stderr"
		}
	}
	return stdout && stderr
}
