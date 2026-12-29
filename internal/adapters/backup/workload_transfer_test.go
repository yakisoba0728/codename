package backup

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/codename-dev/codename/internal/platform/backupstream"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type transferDump []byte

func (d transferDump) Dump(_ context.Context, dst io.Writer) error {
	_, err := dst.Write(d)
	return err
}
func (d transferDump) DumpVolume(ctx context.Context, dst io.Writer) (work.VolumeEvidence, error) {
	return work.VolumeEvidence{Claim: work.ID{8}, Content: work.Digest{7}, Entries: 1}, d.Dump(ctx, dst)
}
func (d transferDump) Restore(_ context.Context, src io.Reader) error {
	got, err := io.ReadAll(src)
	if err != nil || !bytes.Equal(d, got) {
		return ErrIntegrity
	}
	return nil
}

type transferFixture struct {
	command    WorkloadTransfer
	trust      backupstream.WorkloadTrust
	credential workloadCredential
	payload    transferDump
	identity   secretvalue.Value
	origin     work.BackupOrigin
	archive    Manifest
}

func testDirectoryArchive(t *testing.T, dir string) *Archive {
	t.Helper()
	root, err := os.OpenRoot(dir)
	must(t, err)
	t.Cleanup(func() { _ = root.Close() })
	archive, err := NewArchive(&backupstream.DirectoryObjects{Root: root}, dir, 4*ObjectSize)
	must(t, err)
	return archive
}

func makeTransferFixture(t *testing.T, volume bool) *transferFixture {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	must(t, err)
	defer clear(priv)
	sign := func(b []byte) ([]byte, error) { return ed25519.Sign(priv, b), nil }
	recipient, identity, err := GenerateRecoveryKey()
	must(t, err)
	t.Cleanup(identity.Destroy)
	f := &transferFixture{identity: identity, trust: backupstream.WorkloadTrust{Installation: work.ID{1}, Organization: work.ID{2}, Key: pub},
		command: WorkloadTransfer{Action: "upload", Directory: privateDir(t), CredentialFile: filepath.Join(privateDir(t), "config.json"),
			VerificationKeyFile: filepath.Join(privateDir(t), "signing.pub"), MaxBytes: 4 * ObjectSize},
		payload: bytes.Repeat([]byte("private-workload-data"), ObjectSize/20)}
	f.credential = workloadCredential{Installation: f.trust.Installation, Organization: f.trust.Organization,
		Endpoint: "https://s3.example.test", Bucket: "backup-bucket", Prefix: "project/nightly", Region: "us-east-1", AccessKey: "fixture-id", Secret: "fixture-secret", Token: "fixture-session"}
	f.writeCredential(t, f.credential)
	must(t, os.WriteFile(f.command.VerificationKeyFile, pub, 0o600))
	f.origin = work.BackupOrigin{Installation: f.trust.Installation, Organization: f.trust.Organization, Target: work.ID{3}, Environment: work.ID{4}, Application: work.ID{5}, Resource: work.ID{6}, Revision: work.ID{7}, Claim: work.ID{8}, Generation: 1, Fence: 1, Image: work.Digest{9}}
	source := backupstream.WorkloadDump{}
	if volume {
		source.Volume = f.payload
	} else {
		source.Database = f.payload
		f.origin.Database = "postgres"
	}
	source.Origin = f.origin
	archive := testDirectoryArchive(t, f.command.Directory)
	f.archive, err = archive.CreateWorkload(t.Context(), source, time.Now().UTC(), recipient, sign)
	must(t, err)
	must(t, archive.SealWorkload(t.Context(), f.archive, f.trust, sign))
	f.command.ID = f.archive.Digest.String()
	return f
}

func (f *transferFixture) writeCredential(t *testing.T, c workloadCredential) {
	t.Helper()
	raw, err := json.Marshal(c)
	must(t, err)
	must(t, os.WriteFile(f.command.CredentialFile, raw, 0o600))
}

type mockWorkloadStore struct {
	t                                 *testing.T
	prefix                            string
	objects                           map[string][]byte
	put, transient, failed, conflicts int
	block, loseAck                    string
	hideMissing                       bool
}

func (f *transferFixture) storage(t *testing.T) *mockWorkloadStore {
	return &mockWorkloadStore{t: t, prefix: "/backup-bucket/project/nightly/workloads-v1/archives/" + f.command.ID + "/", objects: map[string][]byte{}}
}

func (s *mockWorkloadStore) Do(_ context.Context, scope ports.ApprovedDestination, request ports.BoundedRequest) (ports.BoundedResponse, error) {
	s.t.Helper()
	u, err := scope.ResolveURL(request.URL)
	if err != nil || u.Host != "s3.example.test" || !strings.HasPrefix(u.Path, s.prefix) || u.Query().Get("X-Amz-Signature") == "" || request.FollowRedirects {
		s.t.Fatal("unsigned or misdirected request")
	}
	if _, err := scope.ResolveURL("https://s3.example.test/backup-bucket/project/nightly/workloads-v1/archives/other/0"); err == nil {
		s.t.Fatal("allowed a sibling archive")
	}
	part := strings.TrimPrefix(u.Path, s.prefix)
	if strings.Contains(part, "/") || part == "" {
		s.t.Fatal("unexpected remote path")
	}
	if s.transient > 0 {
		s.transient--
		s.failed++
		return ports.BoundedResponse{Status: 503}, nil
	}
	data, exists := s.objects[part]
	if request.Method == http.MethodGet {
		if !exists {
			if s.hideMissing {
				return ports.BoundedResponse{Status: 403}, nil
			}
			return ports.BoundedResponse{Status: 404}, nil
		}
		return ports.BoundedResponse{Status: 200, Body: bytes.Clone(data)}, nil
	}
	return s.write(part, u, request, exists), nil
}

func (s *mockWorkloadStore) write(part string, u *url.URL, r ports.BoundedRequest, exists bool) ports.BoundedResponse {
	s.t.Helper()
	if r.Method != "PUT" || http.Header(r.Header).Get("If-None-Match") != "*" || !strings.Contains(u.Query().Get("X-Amz-SignedHeaders"), "if-none-match") {
		s.t.Fatal("mutable upload")
	}
	if bytes.Contains(r.Body, []byte("private-workload-data")) || bytes.Contains(r.Body, []byte("fixture-secret")) {
		s.t.Fatal("plaintext upload")
	}
	if part == s.block {
		return ports.BoundedResponse{Status: 403}
	}
	if exists {
		s.conflicts++
		return ports.BoundedResponse{Status: 412}
	}
	s.put++
	s.objects[part] = bytes.Clone(r.Body)
	if s.loseAck == part {
		s.loseAck = ""
		return ports.BoundedResponse{Status: 503}
	}
	return ports.BoundedResponse{Status: 200}
}

func TestWorkloadS3RoundTripDatabaseAndVolume(t *testing.T) {
	for _, volume := range []bool{false, true} {
		f := makeTransferFixture(t, volume)
		s := f.storage(t)
		cmd := f.command
		for _, action := range []string{"upload", "upload", "verify", "download", "download"} {
			if action == "download" && cmd.Action != "download" {
				cmd.Directory = privateDir(t)
			}
			cmd.Action = action
			n, err := cmd.Run(t.Context(), s)
			must(t, err)
			if n != f.archive.Size || s.put != 4 || s.conflicts != 0 {
				t.Fatal("incomplete archive, duplicate write or remote mutation during read")
			}
		}
		a := testDirectoryArchive(t, cmd.Directory)
		m, err := a.LoadManifest(t.Context(), f.archive.Digest, f.trust.Installation, f.trust.Key, f.identity)
		must(t, err)
		must(t, a.ReadWorkload(t.Context(), m, f.origin, f.trust.Key, f.identity, f.payload))
	}
}

func TestWorkloadS3RetriesAndCommitsOnlyAfterReadback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := makeTransferFixture(t, false)
		s := f.storage(t)
		s.block = "1"
		s.transient = 2
		if _, err := f.command.Run(t.Context(), s); err == nil || s.failed != 2 || s.put != 1 || s.objects["manifest"] != nil || s.objects["transfer"] != nil {
			t.Fatal("committed partial upload")
		}
		s.block = ""
		_, err := f.command.Run(t.Context(), s)
		must(t, err)
		if s.conflicts != 0 || s.put != 4 {
			t.Fatal("retry failed to reuse the first part")
		}
		s.objects["0"][0] ^= 1
		_, err = f.command.Run(t.Context(), s)
		requireError(t, err, ErrObjectConflict)
		cmd := f.command
		cmd.Action = "download"
		cmd.Directory = privateDir(t)
		_, err = cmd.Run(t.Context(), s)
		requireError(t, err, ErrIntegrity)
		if _, err = os.Lstat(filepath.Join(cmd.Directory, cmd.ID)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("corrupt remote archive published locally")
		}
	})
}

func TestWorkloadS3LostAcknowledgementRetainsConditionalWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := makeTransferFixture(t, true)
		s := f.storage(t)
		// Missing keys are indistinguishable from denied reads for this
		// role. Acknowledge the final PUT only after its retry conflicts.
		s.hideMissing, s.loseAck = true, "transfer"
		n, err := f.command.Run(t.Context(), s)
		must(t, err)
		if n != f.archive.Size || s.conflicts != 1 || s.put != 4 {
			t.Fatal("lost acknowledgement caused an incomplete or mutable upload")
		}
		s.objects["transfer"][0] ^= 1
		_, err = f.command.Run(t.Context(), s)
		requireError(t, err, ErrObjectConflict)
		if s.conflicts != 1 || s.put != 4 {
			t.Fatal("replayed conflicting data")
		}
	})
}

func TestWorkloadS3ConfinesCredentialAndArchivePaths(t *testing.T) {
	f := makeTransferFixture(t, true)
	ctx := t.Context()
	offline := outboundFunc(func(ports.BoundedRequest) (ports.BoundedResponse, error) {
		t.Fatal("invalid input reached egress")
		return ports.BoundedResponse{}, nil
	})
	for _, id := range []string{"../other", f.command.ID + "/0", strings.ToUpper(f.command.ID), strings.Repeat("0", 64)} {
		cmd := f.command
		cmd.ID = id
		_, err := cmd.Run(ctx, offline)
		requireError(t, err, ErrTransferConfig)
	}
	for _, edit := range []func(*workloadCredential){
		func(c *workloadCredential) { c.Prefix = "sibling/../other" },
		func(c *workloadCredential) { c.Prefix = "" },
		func(c *workloadCredential) { c.Endpoint = "http://s3.example.test" },
		func(c *workloadCredential) { c.Endpoint = "https://127.0.0.1" },
		func(c *workloadCredential) { c.Endpoint = "https://s3.example.test/other" },
		func(c *workloadCredential) { c.Secret = "" },
		func(c *workloadCredential) { c.Organization = work.ID{10} },
	} {
		c := f.credential
		edit(&c)
		f.writeCredential(t, c)
		if _, err := f.command.Run(ctx, offline); err == nil {
			t.Fatal("invalid destination or scope accepted")
		}
	}
	f.writeCredential(t, f.credential)
	must(t, os.Chmod(f.command.CredentialFile, 0o644))
	_, err := f.command.Run(ctx, offline)
	requireError(t, err, ErrTransferConfig)
	o := workloadObjects{id: f.archive.Digest}
	for _, part := range []string{"00", "../other", "transfer/1", "0?redirect", "1048576"} {
		if _, err := o.part("archives/" + f.command.ID + "/" + part); err == nil {
			t.Fatal("bad object key")
		}
	}
}

func TestWorkloadS3RequiresUnambiguousSeparatePrivateFiles(t *testing.T) {
	f := makeTransferFixture(t, false)
	cmd := f.command
	raw, err := json.Marshal(f.credential)
	must(t, err)
	for _, extra := range []string{`"prefix":"elsewhere"`, `"use_ambient_credentials":true`} {
		invalid := append([]byte("{"+extra+","), raw[1:]...)
		must(t, os.WriteFile(cmd.CredentialFile, invalid, 0o600))
		_, _, err = cmd.credentials()
		requireError(t, err, ErrTransferConfig)
	}
	f.writeCredential(t, f.credential)
	must(t, os.Chmod(cmd.CredentialFile, 0o400))
	_, _, err = cmd.credentials()
	must(t, err)
	inside := filepath.Join(cmd.Directory, "credentials.json")
	must(t, os.WriteFile(inside, raw, 0o600))
	cmd.CredentialFile = inside
	_, _, err = cmd.credentials()
	requireError(t, err, ErrTransferConfig)
	cmd = f.command
	must(t, os.Chmod(cmd.VerificationKeyFile, 0o644))
	_, _, err = cmd.credentials()
	requireError(t, err, ErrTransferConfig)
}

func TestWorkloadWriteRequiresOneCreateOnlyCondition(t *testing.T) {
	if !createOnly(map[string][]string{"if-none-match": {"*"}, "other": {"x"}}) {
		t.Fatal("single create-only condition was rejected")
	}
	for _, header := range []map[string][]string{
		nil,
		{"If-None-Match": nil},
		{"If-None-Match": {"etag"}},
		{"If-None-Match": {"*", "etag"}},
		{"If-None-Match": {"*"}, "if-none-match": {"*"}},
	} {
		if createOnly(header) {
			t.Fatal("absent or ambiguous create-only condition accepted")
		}
	}
}

func TestScheduledTransferPinsTheReviewedDestinationAndNotTheSecret(t *testing.T) {
	f := makeTransferFixture(t, false)
	approved, err := f.command.Destination()
	must(t, err)
	view, err := json.Marshal(approved)
	must(t, err)
	if approved.Installation != f.trust.Installation || approved.Organization != f.trust.Organization ||
		approved.Endpoint != f.credential.Endpoint || approved.Prefix != f.credential.Prefix ||
		approved.Bucket != f.credential.Bucket || approved.Region != f.credential.Region ||
		len(approved.KeySHA256) != 64 || bytes.Contains(view, []byte("fixture-")) {
		t.Fatal("inspection exposed a credential or omitted reviewed storage coordinates")
	}
	f.command.DestinationDigest = approved.Digest()
	offline := outboundFunc(func(ports.BoundedRequest) (ports.BoundedResponse, error) {
		t.Fatal("storage contacted after a change to the reviewed destination")
		return ports.BoundedResponse{}, nil
	})
	for _, edit := range []func(*workloadCredential){
		func(c *workloadCredential) { c.Installation = work.ID{2} },
		func(c *workloadCredential) { c.Organization = work.ID{3} },
		func(c *workloadCredential) { c.Endpoint = "https://another.example.test" },
		func(c *workloadCredential) { c.Endpoint += "?token=private" },
		func(c *workloadCredential) { c.Bucket = "other-bucket" },
		func(c *workloadCredential) { c.Prefix = "project/elsewhere" },
		func(c *workloadCredential) { c.Region = "other" },
	} {
		c := f.credential
		edit(&c)
		f.writeCredential(t, c)
		_, err = f.command.Run(t.Context(), offline)
		requireError(t, err, ErrTransferConfig)
	}
	rotated := f.credential
	rotated.Secret, rotated.Token, rotated.AccessKey = "rotated-value", "rotated-token", "rotated-id"
	f.writeCredential(t, rotated)
	other, _, err := ed25519.GenerateKey(nil)
	must(t, err)
	must(t, os.WriteFile(f.command.VerificationKeyFile, other, 0o600))
	_, err = f.command.Run(t.Context(), offline)
	requireError(t, err, ErrTransferConfig)
	must(t, os.WriteFile(f.command.VerificationKeyFile, f.trust.Key, 0o600))
	size, err := f.command.Run(t.Context(), f.storage(t))
	must(t, err)
	if size != f.archive.Size {
		t.Fatal("rotated credentials did not upload the approved ciphertext")
	}
}
