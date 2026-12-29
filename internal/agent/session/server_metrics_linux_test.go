package session

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"errors"
	"math"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/internal/workcodec"
)

func TestServerCPUStopsBeforeLongInterruptRow(t *testing.T) {
	const cpus = "cpu 10 0 0 90 0 0 0 0\ncpu0 10 0 0 90 0 0 0 0\n"
	input := cpus + "intr 0" + strings.Repeat(" 0", bufio.MaxScanTokenSize/2) + "\n"
	// The CPU prefix can span reads.
	got := parseCPU(iotest.OneByteReader(strings.NewReader(input)))
	if got.cores != 1 || got.ticks[0] != 10 || got.ticks[3] != 90 {
		t.Fatalf("long interrupt row invalidated CPU counters: %+v", got)
	}
}

func TestServerCPUWindow(t *testing.T) {
	sample := func(ticks string) cpuSample {
		return parseCPU(strings.NewReader("cpu " + ticks + "\ncpu0 0\ncpu1 0\nintr 0\n"))
	}
	base := sample("10 10 10 10 10 10 10 10 0 0")
	// Two CPUs, 50 busy ticks of 200. Guest counters do not add time.
	next := sample("20 20 20 110 35 20 20 35 9 9")
	if got := next.millicores(base); got == nil || *got != 500 {
		t.Fatalf("usage = %v, want 500m", got)
	}
	idle := sample("10 10 10 11 10 10 10 10")
	if got := idle.millicores(base); got == nil || *got != 0 {
		t.Fatal("measured idle was omitted")
	}
	for _, invalid := range []cpuSample{{}, base, {cores: 1}, sample("0 1"), sample("0 1 bad 3 4 5 6 7"), sample("20 20 20 110 9 20 20 35")} {
		if invalid.millicores(base) != nil {
			t.Fatalf("invalid window yielded a reading: %+v", invalid)
		}
	}
	if base.millicores(cpuSample{}) != nil {
		t.Fatal("first sample reported CPU usage")
	}
}

func TestServerMemoryAndDiskUnits(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  int64
	}{
		{"MemTotal: 8 kB\nMemFree: 1 kB\nMemAvailable: 6 kB", 2048},
		{"MemTotal: 8 kB\nMemAvailable: 8 kB", 0},
		{"MemTotal: 8 kB\nMemFree: 5 kB", -1},
		{"MemTotal: 8 kB\nMemAvailable: 9 kB", -1},
		{"MemTotal: 8 kB\nMemAvailable: 1 MB", -1},
		{"MemTotal: 9223372036854775807 kB\nMemAvailable: 0 kB", -1},
	} {
		got := parseMemory(strings.NewReader(tc.input))
		if tc.want < 0 && got != nil || tc.want >= 0 && (got == nil || *got != tc.want) {
			t.Errorf("memory for %q = %v, want %d", tc.input, got, tc.want)
		}
	}
	if got := diskUsed(100, 40, 4096); got == nil || *got != 60*4096 {
		t.Fatal("incorrect used filesystem bytes")
	}
	if diskUsed(5, 6, 4096) != nil || diskUsed(0, 0, 4096) != nil || diskUsed(10, 2, 0) != nil || diskUsed(math.MaxUint64, 0, 4096) != nil {
		t.Fatal("invalid filesystem statistics yielded usage")
	}
}

func TestNegotiatedServerMetricsHeartbeat(t *testing.T) {
	for _, negotiated := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			checkServerMetricsHeartbeat(t, negotiated)
		})
	}
}

func checkServerMetricsHeartbeat(t *testing.T, negotiated bool) {
	t.Helper()
	s, p, j, _, _ := fakeSession()
	s.Identity.TargetKind = agentwire.ServerTarget
	j.counter = 0
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Sign = func(_ context.Context, b []byte) ([]byte, error) { return ed25519.Sign(private, b), nil }
	cp, result, cancel := startTest(t, s, p)
	defer cancel()
	if negotiated {
		cp.Capabilities = append(cp.Capabilities, agentwire.ServerMetricsCapability)
	}
	p.recv <- cp
	receiveTest(t, p.out)
	first := receiveTest(t, p.out).(*workcodec.Heartbeat)
	p.recv <- testLease(cp, first)
	time.Sleep(15 * time.Second)
	beat := receiveTest(t, p.out).(*workcodec.Heartbeat)
	if !negotiated {
		if first.ServerMetrics != nil || beat.ServerMetrics != nil {
			t.Fatal("legacy control plane received a new field")
		}
	} else {
		assertServerMetricsSignature(t, beat, public, cp.ServerTime.AsTime())
		if beat.ServerMetrics.NetworkRxBytes != nil || beat.ServerMetrics.NetworkTxBytes != nil {
			t.Fatal("legacy server-metrics-v1 peer received extra network counters")
		}
	}
	p.recv <- testLease(cp, beat)
	synctest.Wait()
	cancel()
	if err := receiveTest(t, result); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func assertServerMetricsSignature(t *testing.T, h *workcodec.Heartbeat, public ed25519.PublicKey, start time.Time) {
	t.Helper()
	raw, err := agentwire.Encode(h)
	if err != nil {
		t.Fatal(err)
	}
	decoded := new(agentwire.Heartbeat)
	if err := agentwire.Decode(raw, decoded); err != nil {
		t.Fatal(err)
	}
	sample := decoded.ServerMetrics
	if sample == nil || sample.MemoryBytes == nil || sample.DiskBytes == nil || !sample.ObservedAt.AsTime().Equal(start.Add(10*time.Second)) {
		t.Fatalf("missing Linux sample or wrong collection time: %v", sample)
	}
	body, err := agentwire.SigningInput(decoded)
	if err != nil || !ed25519.Verify(public, body, decoded.ReportProof.Signature) {
		t.Fatal("metrics heartbeat signature failed")
	}
	sample.NetworkRxBytes = new(int64(0))
	changed, err := agentwire.SigningInput(decoded)
	if err != nil || ed25519.Verify(public, changed, decoded.ReportProof.Signature) {
		t.Fatal("network measurement was not bound to the signature")
	}
	sample.NetworkRxBytes = nil
	sample.DiskBytes = nil
	changed, err = agentwire.SigningInput(decoded)
	if err != nil || ed25519.Verify(public, changed, decoded.ReportProof.Signature) {
		t.Fatal("disk measurement was not bound to the signature")
	}
}
