package buildkit

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
)

type countedArchive struct {
	*bytes.Reader
	read int
}

func (f *countedArchive) Read(p []byte) (int, error) {
	n, err := f.Reader.Read(p)
	f.read += n
	return n, err
}

func TestArchiveEntrySeeksPastLayersAndStillRejectsDuplicates(t *testing.T) {
	var data bytes.Buffer
	writer := tar.NewWriter(&data)
	write := func(name string, body []byte) {
		t.Helper()
		if err := writer.WriteHeader(&tar.Header{Name: name, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	write("index.json", []byte("{}"))
	write("layer", make([]byte, 128<<10))
	write("index.json", []byte("{}"))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	f := &countedArchive{Reader: bytes.NewReader(data.Bytes())}
	calls := 0
	err := archiveEntry(t.Context(), f, "index.json", func(io.Reader, int64) error {
		calls++
		return nil
	})
	if !errors.Is(err, ErrArchive) || calls != 1 || f.read > 8<<10 {
		t.Fatalf("duplicate index: calls=%d bytes read=%d error=%v", calls, f.read, err)
	}
}

func TestArchiveEntryCancellationIsNotCorruption(t *testing.T) {
	var data bytes.Buffer
	writeArchive(t, &data, false)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := archiveEntry(ctx, bytes.NewReader(data.Bytes()), "index.json", func(io.Reader, int64) error {
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrArchive) {
		t.Fatalf("archive cancellation = %v", err)
	}
}
