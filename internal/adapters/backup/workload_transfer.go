package backup

import (
	"context"
	"crypto/ed25519"
	jsonv2 "encoding/json/v2"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/codename-dev/codename/internal/platform/backupstream"
	"github.com/codename-dev/codename/internal/platform/config"
	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

var ErrTransferConfig = errors.New("check the workload archive ID, private paths, scope and S3 credential file")

// WorkloadTransfer selects one immutable archive. There are no ambient AWS
// credentials or command line overrides for the credential's destination.
type WorkloadTransfer struct {
	Action, Directory, CredentialFile, VerificationKeyFile, ID string
	MaxBytes                                                   int64
}

type workloadCredential struct {
	Installation work.ID `json:"installation"`
	Organization work.ID `json:"organization"`
	Endpoint     string  `json:"endpoint"`
	Bucket       string  `json:"bucket"`
	Prefix       string  `json:"prefix"`
	Region       string  `json:"region"`
	AccessKey    string  `json:"access_key_id"`
	Secret       string  `json:"secret_key"`
	Token        string  `json:"session_token,omitempty"`
}

func (w WorkloadTransfer) readFile(path string) ([]byte, error) {
	dir := filepath.Dir(path)
	if !execargv.TrustedDirectory(dir) || !privateDirectory(dir) || dir == w.Directory ||
		strings.HasPrefix(dir+string(filepath.Separator), w.Directory+string(filepath.Separator)) ||
		strings.HasPrefix(w.Directory+string(filepath.Separator), dir+string(filepath.Separator)) {
		return nil, ErrTransferConfig
	}
	return config.ReadPrivate(path)
}

func (w WorkloadTransfer) credentials() (workloadCredential, backupstream.WorkloadTrust, error) {
	var c workloadCredential
	var trust backupstream.WorkloadTrust
	raw, err := w.readFile(w.CredentialFile)
	defer clear(raw)
	if err != nil || jsonv2.Unmarshal(raw, &c, jsonv2.RejectUnknownMembers(true)) != nil || c.Secret == "" ||
		c.Installation == (work.ID{}) || c.Organization == (work.ID{}) || len(c.Prefix) > 128 || !ports.BackupObjectPath(c.Prefix) {
		return c, trust, ErrTransferConfig
	}
	endpoint, err := url.Parse(c.Endpoint)
	if err != nil || endpoint.Path != "" && endpoint.Path != "/" {
		return c, trust, ErrTransferConfig
	}
	pub, err := w.readFile(w.VerificationKeyFile)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return c, trust, ErrTransferConfig
	}
	trust = backupstream.WorkloadTrust{Installation: c.Installation, Organization: c.Organization, Key: ed25519.PublicKey(pub)}
	return c, trust, nil
}

func (w WorkloadTransfer) Run(ctx context.Context, outbound ports.Egress) (int64, error) {
	id, ok := backupstream.ParseDigest(w.ID)
	if !ok || outbound == nil || w.MaxBytes < 1 || w.MaxBytes > 1<<40 || !privateDirectory(w.Directory) ||
		!execargv.TrustedDirectory(w.Directory) {
		return 0, ErrTransferConfig
	}
	c, trust, err := w.credentials()
	if err != nil {
		return 0, err
	}
	key := secretvalue.New([]byte(c.Secret))
	defer key.Destroy()
	var token secretvalue.Value
	if c.Token != "" {
		token = secretvalue.New([]byte(c.Token))
	}
	defer token.Destroy()
	// Bind even the outbound URL validator to the one selected archive.
	store, err := NewS3(workloadEgress{outbound}, S3Config{
		Endpoint: c.Endpoint, Bucket: c.Bucket, Prefix: c.Prefix + "/workloads-v1/archives/" + w.ID,
		Region: c.Region, AccessKeyID: c.AccessKey, SecretKey: key, SessionToken: token,
	})
	if err != nil {
		return 0, ErrTransferConfig
	}
	remote, err := NewArchive(&workloadObjects{store: store, id: id}, w.Directory, w.MaxBytes)
	if err != nil {
		return 0, ErrTransferConfig
	}
	if w.Action == "verify" {
		return remote.VerifyTransfer(ctx, id, trust)
	}
	return w.copy(ctx, id, trust, remote)
}

func (w WorkloadTransfer) copy(ctx context.Context, id work.Digest, trust backupstream.WorkloadTrust, remote *Archive) (int64, error) {
	root, err := os.OpenRoot(w.Directory)
	if err != nil {
		return 0, ErrTransferConfig
	}
	defer func() { _ = root.Close() }()
	local, err := NewArchive(backupstream.ImportDirectory{DirectoryObjects: &backupstream.DirectoryObjects{Root: root}}, w.Directory, w.MaxBytes)
	if err != nil {
		return 0, ErrTransferConfig
	}
	switch w.Action {
	case "upload":
		return local.TransferWorkload(ctx, remote, id, trust)
	case "download":
		return remote.TransferWorkload(ctx, local, id, trust)
	default:
		return 0, ErrTransferConfig
	}
}
