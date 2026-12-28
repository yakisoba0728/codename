//go:build linux

package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"path/filepath"
	"testing"
)

func TestDetachedP256Root(t *testing.T) {
	f := setup(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	must(t, err)
	keys := filepath.Join(f.dir, "p256")
	must(t, writeNew(filepath.Join(keys, "root.pem"), pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
	for _, name := range []string{"root-spare.pem", "targets.pem", "targets-spare.pem", "snapshot.pem", "timestamp.pem"} {
		must(t, writeNew(filepath.Join(keys, name), read(t, filepath.Join(f.dir, name))))
	}
	anchor := filepath.Join(keys, "root.json")
	args := []string{"root", "-keys", keys, "-work", f.o.work, "-out", anchor, "-plan", filepath.Join(f.dir, "init.json")}
	if err := run(t.Context(), args); !errors.Is(err, errPending) {
		t.Fatalf("P-256 request: %v", err)
	}
	hash := sha256.Sum256(read(t, filepath.Join(f.o.work, "root.payload")))
	sig, err := ecdsa.SignASN1(rand.Reader, key, hash[:])
	must(t, err)
	must(t, writeNew(filepath.Join(f.o.work, "root.sig"), sig))
	must(t, run(t.Context(), args))
	_, _, err = readRoot(anchor, digest(read(t, anchor)), f.now)
	must(t, err)
}
