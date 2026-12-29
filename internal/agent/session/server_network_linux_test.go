package session

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestServerNetworkTotals(t *testing.T) {
	const heading = "Inter-| Receive | Transmit\n face |bytes packets errs drop fifo frame compressed multicast|bytes packets errs drop fifo colls carrier compressed\n"
	row := func(name, in, out string) string {
		return name + ": " + in + " 0 0 0 0 0 0 0 " + out + " 0 0 0 0 0 0 0\n"
	}
	read := func(body string) (*int64, *int64) {
		return parseNetwork(iotest.OneByteReader(strings.NewReader(heading + body)))
	}
	rx, tx := read(row(" lo", "999", "500") + row("eth0", "4000000000", "0") + row("test-id", "10", "18"))
	if rx == nil || *rx != 4000000010 || tx == nil || *tx != 18 {
		t.Fatal("wrong aggregate or loopback included")
	}
	zero := row("zone", "0", "0")
	rx, tx = read(zero)
	if rx == nil || *rx != 0 || tx == nil || *tx != 0 {
		t.Fatal("measured zero was omitted")
	}
	for _, body := range []string{"", row("lo", "4", "5"), zero + "bad\n", zero + row("eth", "-1", "2"),
		row("eth", "1", "-3"), row("eth", "9007199254740991", "0") + row("another", "1", "0"),
		strings.Repeat(zero, maxNetworkRows+1), strings.Repeat(row(strings.Repeat("x", 300), "9", "1"), 450)} {
		if a, b := read(body); a != nil || b != nil {
			t.Fatal("incomplete or unbounded total")
		}
	}
	partial := io.MultiReader(strings.NewReader(heading+zero), iotest.ErrReader(errors.New("interrupted")))
	if a, b := parseNetwork(partial); a != nil || b != nil {
		t.Fatal("read error yielded partial totals")
	}
}
