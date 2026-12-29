package session

import (
	"bufio"
	"context"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/transport/agentwire"
)

const serverMetricsAvailable = true

// Keep filesystem I/O off the lease path. The baseline and latest sample
// belong to one negotiated session and never survive a reconnect.
func (l *live) collectServerMetrics(ctx context.Context) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	var previous cpuSample
	network := agentwire.ServerNetworkNegotiated(l.cp.GetCapabilities())
	for ctx.Err() == nil {
		start := time.Now()
		current := readCPU()
		metrics := &agentwire.ServerMetrics{
			CpuMillicores: current.millicores(previous),
			MemoryBytes:   readMemory(),
			DiskBytes:     readDisk(),
		}
		previous = current
		if network {
			metrics.NetworkRxBytes, metrics.NetworkTxBytes = readNetwork()
		}
		if at, ok := l.time.observationTime(start, time.Now()); ok && (metrics.CpuMillicores != nil || metrics.MemoryBytes != nil || metrics.DiskBytes != nil) {
			metrics.ObservedAt = agentwire.Timestamp(at)
			l.metrics.Store(metrics)
		} else {
			l.metrics.Store(nil)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

type cpuSample struct {
	cores int
	// user, nice, system, idle, iowait, irq, softirq, steal. Guest time
	// is already included in user and nice.
	ticks [8]uint64
}

func readCPU() cpuSample {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return cpuSample{}
	}
	defer func() { _ = f.Close() }()
	return parseCPU(f)
}

func parseCPU(r io.Reader) cpuSample {
	var sample cpuSample
	lines := bufio.NewScanner(r)
	// The intr row after the CPU rows can exceed the scanner's token
	// limit. Stop on its prefix without buffering the whole row.
	lines.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		const prefix = "cpu"
		if len(data) < len(prefix) {
			return 0, nil, nil
		}
		if string(data[:len(prefix)]) != prefix {
			return 0, nil, bufio.ErrFinalToken
		}
		return bufio.ScanLines(data, atEOF)
	})
	if !lines.Scan() {
		return cpuSample{}
	}
	fields := strings.Fields(lines.Text())
	if len(fields) < len(sample.ticks)+1 || fields[0] != "cpu" {
		return cpuSample{}
	}
	for i := range sample.ticks {
		v, err := strconv.ParseUint(fields[i+1], 10, 64)
		if err != nil {
			return cpuSample{}
		}
		sample.ticks[i] = v
	}
	for lines.Scan() {
		sample.cores++
	}
	if lines.Err() != nil {
		return cpuSample{}
	}
	return sample
}

func (s cpuSample) millicores(previous cpuSample) *int64 {
	if s.cores == 0 || previous.cores != s.cores {
		return nil
	}
	var total, busy float64
	for i, current := range s.ticks {
		if current < previous.ticks[i] {
			return nil
		}
		elapsed := float64(current - previous.ticks[i])
		total += elapsed
		if i != 3 && i != 4 && i != 7 {
			busy += elapsed
		}
	}
	if total == 0 {
		return nil
	}
	return new(int64(math.Round(1000 * float64(s.cores) * busy / total)))
}

func readMemory() *int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	return parseMemory(f)
}

func parseMemory(r io.Reader) *int64 {
	total, available := int64(-1), int64(-1)
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) != 3 || fields[2] != "kB" || (fields[0] != "MemTotal:" && fields[0] != "MemAvailable:") {
			continue
		}
		v, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || v < 0 {
			return nil
		}
		if fields[0] == "MemTotal:" {
			total = v
		} else {
			available = v
		}
	}
	if lines.Err() != nil || total <= 0 || total > math.MaxInt64/1024 || available < 0 || available > total {
		return nil
	}
	return new((total - available) * 1024)
}
