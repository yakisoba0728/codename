package session

import (
	"bufio"
	"io"
	"os"
	"strconv"
	"strings"
)

const (
	maxNetworkRead  = 128 << 10
	maxNetworkRows  = 512
	maxNetworkBytes = 1<<53 - 1
)

func readNetwork() (*int64, *int64) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return nil, nil
	}
	defer func() { _ = f.Close() }()
	return parseNetwork(f)
}

// Discard the interface names in the reader. Never emit partial totals when
// a row is malformed, the counters overflow, or either read budget is hit.
func parseNetwork(r io.Reader) (*int64, *int64) {
	input := &io.LimitedReader{R: r, N: maxNetworkRead + 1}
	lines := bufio.NewScanner(input)
	if !lines.Scan() || !strings.Contains(lines.Text(), "Receive") || !strings.Contains(lines.Text(), "Transmit") ||
		!lines.Scan() || strings.Count(lines.Text(), "bytes") != 2 {
		return nil, nil
	}
	var rx, tx int64
	var rows int
	for lines.Scan() {
		line := lines.Text()
		colon := strings.LastIndexByte(line, ':')
		if colon < 1 || strings.TrimSpace(line[:colon]) == "" {
			return nil, nil
		}
		if strings.TrimSpace(line[:colon]) == "lo" {
			continue
		}
		rows++
		fields := strings.Fields(line[colon+1:])
		if rows > maxNetworkRows || len(fields) != 16 {
			return nil, nil
		}
		in, inErr := strconv.ParseUint(fields[0], 10, 53)
		out, outErr := strconv.ParseUint(fields[8], 10, 53)
		if inErr != nil || outErr != nil || int64(in) > maxNetworkBytes-rx || int64(out) > maxNetworkBytes-tx {
			return nil, nil
		}
		rx += int64(in)
		tx += int64(out)
	}
	if rows == 0 || lines.Err() != nil || input.N == 0 {
		return nil, nil
	}
	return &rx, &tx
}
