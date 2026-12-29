package backupstream

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"runtime"
	"strconv"
	"time"

	"filippo.io/age"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
)

var (
	ErrManifest          = errors.New("invalid backup manifest")
	ErrIntegrity         = errors.New("backup integrity check failed")
	ErrObjectRead        = errors.New("backup object could not be read")
	ErrArchiveSize       = errors.New("backup archive exceeded configured size")
	ErrIncompleteRestore = errors.New("restore target did not consume the complete dump")
)

const ObjectSize = 1 << 20

const manifestPurpose = "codename/cp-backup-manifest/1\x00"

type Manifest struct {
	Workload        *work.BackupOrigin `json:",omitempty"`
	Installation    work.ID
	Organization    *work.ID    `json:",omitempty"`
	EncryptedDigest work.Digest `json:"-"`
	CreatedAt       time.Time
	Size            int64
	Digest          work.Digest
	Signature       []byte
	KeyFiles        *KeyFileManifest             `json:",omitempty"`
	Database        *work.BackupDatabaseEvidence `json:",omitempty"`
	Volume          *work.VolumeEvidence         `json:",omitempty"`
}

func (m Manifest) signingInput() []byte {
	m.Signature = nil
	m.CreatedAt = m.CreatedAt.UTC()
	encoded, _ := json.Marshal(m)
	if m.Workload != nil {
		return append([]byte(workloadPurpose), encoded...)
	}
	return append([]byte(manifestPurpose), encoded...)
}

type Objects interface {
	Put(context.Context, string, []byte) error
	Get(context.Context, string) ([]byte, error)
}

type DumpSource interface {
	Dump(context.Context, io.Writer) error
}
type RestoreTarget interface {
	// Restore must consume the complete dump before reporting success.
	Restore(context.Context, io.Reader) error
}

// VolumeSource writes a stopped named volume as a tar stream.
type VolumeSource interface {
	DumpVolume(context.Context, io.Writer) (work.VolumeEvidence, error)
}

// VolumeTarget restores a tar stream into a new named volume. PreflightVolume
// reads a separate copy of the authenticated archive before anything is written.
type VolumeTarget interface {
	PreflightVolume(context.Context, io.Reader, work.VolumeEvidence) error
	RestoreVolume(context.Context, io.Reader, work.VolumeEvidence) error
}

type dumper func(context.Context, io.Writer, *Manifest) error

func databaseDump(source DumpSource) dumper {
	if source == nil {
		return nil
	}
	return func(ctx context.Context, out io.Writer, m *Manifest) (err error) {
		if withEvidence, ok := source.(interface {
			DumpWithEvidence(context.Context, io.Writer) (*work.BackupDatabaseEvidence, error)
		}); ok {
			m.Database, err = withEvidence.DumpWithEvidence(ctx, out)
			return err
		}
		return source.Dump(ctx, out)
	}
}

func volumeDump(source VolumeSource) dumper {
	if source == nil {
		return nil
	}
	return func(ctx context.Context, out io.Writer, m *Manifest) error {
		evidence, err := source.DumpVolume(ctx, out)
		if err != nil {
			return err
		}
		if !evidence.Valid() {
			return ErrManifest
		}
		m.Volume = &evidence
		return nil
	}
}

type Archive struct {
	objects Objects
	dir     string
	maxSize int64
}

func NewArchive(objects Objects, dir string, maxSize int64) (*Archive, error) {
	if objects == nil || maxSize <= 0 {
		return nil, ErrManifest
	}
	if err := CheckPrivateDirectory(dir); err != nil {
		return nil, errors.Join(ErrManifest, err)
	}
	return &Archive{objects: objects, dir: dir, maxSize: maxSize}, nil
}

func (a *Archive) Create(ctx context.Context, source DumpSource, installation work.ID, at time.Time,
	recipientKey string, sign func([]byte) ([]byte, error)) (Manifest, error) {
	return a.create(ctx, databaseDump(source), installation, nil, at, recipientKey, sign, nil)
}

func (a *Archive) CreateForOrganization(ctx context.Context, source DumpSource, installation, organization work.ID, at time.Time,
	recipientKey string, sign func([]byte) ([]byte, error)) (Manifest, error) {
	if organization == (work.ID{}) {
		return Manifest{}, ErrManifest
	}
	return a.create(ctx, databaseDump(source), installation, &organization, at, recipientKey, sign, nil)
}

// CreateVolume archives an organization's stopped named volume. The signed
// manifest carries the volume evidence, so a CP restore refuses it.
func (a *Archive) CreateVolume(ctx context.Context, source VolumeSource, installation, organization work.ID, at time.Time,
	recipientKey string, sign func([]byte) ([]byte, error)) (Manifest, error) {
	if organization == (work.ID{}) {
		return Manifest{}, ErrManifest
	}
	return a.create(ctx, volumeDump(source), installation, &organization, at, recipientKey, sign, nil)
}

// CreateWithKeyFiles captures the two metadata files only after the database dump finishes.
func (a *Archive) CreateWithKeyFiles(ctx context.Context, source DumpSource, installation work.ID, at time.Time,
	recipientKey string, sign func([]byte) ([]byte, error), keys KeyFileSource) (Manifest, error) {
	if keys == nil {
		return Manifest{}, ErrManifest
	}
	return a.create(ctx, databaseDump(source), installation, nil, at, recipientKey, sign, keys)
}

// CreateForOrganizationWithKeyFiles includes installation key metadata in the organization's CP backup.
func (a *Archive) CreateForOrganizationWithKeyFiles(ctx context.Context, source DumpSource, installation, organization work.ID, at time.Time,
	recipientKey string, sign func([]byte) ([]byte, error), keys KeyFileSource) (Manifest, error) {
	if organization == (work.ID{}) || keys == nil {
		return Manifest{}, ErrManifest
	}
	return a.create(ctx, databaseDump(source), installation, &organization, at, recipientKey, sign, keys)
}

func (a *Archive) create(ctx context.Context, dump dumper, installation work.ID, organization *work.ID, at time.Time,
	recipientKey string, sign func([]byte) ([]byte, error), keys KeyFileSource) (Manifest, error) {
	m := Manifest{Installation: installation, Organization: organization, CreatedAt: at.UTC()}
	recipient, err := age.ParseHybridRecipient(recipientKey)
	if dump == nil || err != nil || sign == nil || installation == (work.ID{}) || !validTime(at) {
		return Manifest{}, ErrManifest
	}
	if err := ctx.Err(); err != nil {
		return Manifest{}, err
	}
	var keyMember []byte
	err = a.withScratch(func(file *os.File) error {
		digest := sha256.New()
		bounded := &sizeWriter{dst: io.MultiWriter(file, digest), remaining: a.maxSize}
		if err := encryptDump(ctx, dump, recipient, bounded, &m); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		m.Size = a.maxSize - bounded.remaining
		digest.Sum(m.Digest[:0])
		var err error
		keyMember, err = archiveKeyMember(ctx, &m, recipient, keys)
		if err != nil {
			return err
		}
		if m.Signature, err = sign(m.signingInput()); err != nil || len(m.Signature) != ed25519.SignatureSize {
			return ErrManifest
		}
		return a.upload(ctx, m, file)
	})
	if err != nil {
		return Manifest{}, err
	}
	if m.KeyFiles != nil {
		if err := a.putKeyFiles(ctx, m, keyMember); err != nil {
			return Manifest{}, err
		}
	}
	encoded, err := sealManifest(m, recipient)
	if err != nil {
		return Manifest{}, err
	}
	m.EncryptedDigest = sha256.Sum256(encoded)
	if err := a.putObject(ctx, manifestKey(m.Digest), encoded); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func (a *Archive) upload(ctx context.Context, m Manifest, file *os.File) error {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return a.transfer(ctx, m, func(key string, size int) error {
		part := make([]byte, size)
		if _, err := io.ReadFull(file, part); err != nil {
			return err
		}
		return a.putObject(ctx, key, part)
	})
}

func archiveKeyMember(ctx context.Context, m *Manifest, recipient age.Recipient, keys KeyFileSource) ([]byte, error) {
	var delegated *work.BackupCheckpointKey
	if m.Database != nil {
		delegated = m.Database.CheckpointSigning
		m.Database.CheckpointSigning = nil
	}
	if delegated != nil && (keys == nil || delegated.Installation != m.Installation) {
		return nil, ErrManifest
	}
	if keys == nil {
		return nil, nil
	}
	member, err := sealKeyFiles(ctx, keys, recipient, delegated)
	if err != nil {
		return nil, err
	}
	m.KeyFiles = &KeyFileManifest{Digest: sha256.Sum256(member), Size: len(member)}
	return member, nil
}

func sealManifest(m Manifest, recipient age.Recipient) ([]byte, error) {
	var buf bytes.Buffer
	writer, err := age.Encrypt(&buf, recipient)
	if err != nil {
		return nil, err
	}
	if err := json.NewEncoder(writer).Encode(m); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func manifestKey(digest work.Digest) string { return "archives/" + digest.String() + "/manifest" }

func GenerateRecoveryKey() (string, secretvalue.Value, error) {
	key, err := age.GenerateHybridIdentity()
	if err != nil {
		return "", secretvalue.Value{}, err
	}
	raw := []byte(key.String())
	defer clear(raw)
	return key.Recipient().String(), secretvalue.New(raw), nil
}

func recoveryIdentity(key secretvalue.Value) (identity *age.HybridIdentity, err error) {
	err = key.Reveal(func(raw []byte) error {
		key, err := age.ParseHybridIdentity(string(raw))
		if err == nil {
			identity = key
		}
		return err
	})
	if err != nil {
		return nil, ErrIntegrity
	}
	return identity, nil
}

// LoadManifest locates the encrypted manifest using the artifact digest from the backup catalog.
func (a *Archive) LoadManifest(ctx context.Context, digest work.Digest, installation work.ID,
	key ed25519.PublicKey, recoveryKey secretvalue.Value) (Manifest, error) {
	identity, err := recoveryIdentity(recoveryKey)
	if err != nil {
		return Manifest{}, err
	}
	encoded, err := a.readObject(ctx, manifestKey(digest))
	if err != nil {
		return Manifest{}, err
	}
	plain, err := age.Decrypt(bytes.NewReader(encoded), identity)
	if err != nil {
		return Manifest{}, ErrIntegrity
	}
	raw, err := io.ReadAll(io.LimitReader(plain, 4097))
	defer clear(raw)
	var m Manifest
	if err != nil || len(raw) > 4096 || json.Unmarshal(raw, &m) != nil || m.Digest != digest {
		return Manifest{}, ErrManifest
	}
	if err := a.checkManifest(m, installation, key); err != nil {
		return Manifest{}, err
	}
	m.EncryptedDigest = sha256.Sum256(encoded)
	return m, nil
}

func encryptDump(ctx context.Context, dump dumper, recipient age.Recipient, out io.Writer, m *Manifest) error {
	writer, err := age.Encrypt(out, recipient)
	if err != nil {
		return err
	}
	if err := dump(ctx, writer, m); err != nil {
		return err
	}
	return writer.Close()
}

func (a *Archive) Verify(ctx context.Context, m Manifest, installation work.ID, key ed25519.PublicKey, recoveryKey secretvalue.Value) error {
	if m.Workload != nil {
		return ErrManifest
	}
	return a.open(ctx, m, installation, key, recoveryKey, nil, nil)
}

func (a *Archive) Restore(ctx context.Context, m Manifest, installation work.ID, key ed25519.PublicKey,
	recoveryKey secretvalue.Value, target RestoreTarget) error {
	if target == nil || m.Workload != nil || m.Volume != nil {
		return ErrManifest
	}
	return a.open(ctx, m, installation, key, recoveryKey, target, nil)
}

// RestoreVolume restores a signed volume archive only for the organization and
// claim it was taken from. The target receives the evidence to verify against.
func (a *Archive) RestoreVolume(ctx context.Context, m Manifest, installation, organization, claim work.ID,
	key ed25519.PublicKey, recoveryKey secretvalue.Value, target VolumeTarget) error {
	if target == nil || m.Workload != nil || m.Volume == nil || m.Organization == nil || *m.Organization != organization ||
		organization == (work.ID{}) || m.Volume.Claim != claim {
		return ErrManifest
	}
	return a.open(ctx, m, installation, key, recoveryKey, volumeRestore{target, *m.Volume}, nil)
}

type volumeRestore struct {
	target   VolumeTarget
	evidence work.VolumeEvidence
}

func (r volumeRestore) PreflightRestore(ctx context.Context, archive io.Reader) error {
	return r.target.PreflightVolume(ctx, archive, r.evidence)
}

func (r volumeRestore) Restore(ctx context.Context, archive io.Reader) error {
	return r.target.RestoreVolume(ctx, archive, r.evidence)
}

// VerifiedKeyFiles returns the metadata from a signed and hash-verified archive.
func (a *Archive) VerifiedKeyFiles(ctx context.Context, m Manifest, installation work.ID, key ed25519.PublicKey,
	recoveryKey secretvalue.Value,
) (KeyFiles, error) {
	if err := a.checkManifest(m, installation, key); err != nil {
		return KeyFiles{}, err
	}
	if m.Workload != nil || m.KeyFiles == nil {
		return KeyFiles{}, ErrManifest
	}
	identity, err := recoveryIdentity(recoveryKey)
	if err != nil {
		return KeyFiles{}, err
	}
	return a.openKeyFiles(ctx, m, identity)
}

// RestoreWithKeyFiles restores the two encrypted metadata files with the dump.
func (a *Archive) RestoreWithKeyFiles(ctx context.Context, m Manifest, installation work.ID, key ed25519.PublicKey,
	recoveryKey secretvalue.Value, target RestoreTarget, keys KeyFileTarget) error {
	if target == nil || m.Workload != nil || keys == nil || m.KeyFiles == nil || m.Volume != nil {
		return ErrManifest
	}
	return a.open(ctx, m, installation, key, recoveryKey, target, keys)
}

func (a *Archive) open(ctx context.Context, m Manifest, installation work.ID, key ed25519.PublicKey,
	recoveryKey secretvalue.Value, target RestoreTarget, keys KeyFileTarget) error {
	if err := a.checkManifest(m, installation, key); err != nil {
		return err
	}
	if m.KeyFiles != nil && target != nil && keys == nil {
		return ErrManifest
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	identity, err := recoveryIdentity(recoveryKey)
	if err != nil {
		return err
	}
	return a.withScratch(func(file *os.File) error {
		return a.restoreFile(ctx, m, file, identity, target, keys)
	})
}

func (a *Archive) restoreFile(ctx context.Context, m Manifest, file *os.File, identity age.Identity,
	target RestoreTarget, keys KeyFileTarget) error {
	if err := checkScratchSpace(file, m.Size); err != nil {
		return err
	}
	if err := a.download(ctx, m, file); err != nil {
		return err
	}
	plain, err := decryptFile(ctx, file, identity)
	if err != nil {
		return err
	}
	if err := authenticateArchive(plain); err != nil {
		return err
	}
	keyFiles, err := a.openKeyFiles(ctx, m, identity)
	if err != nil {
		return err
	}
	if target == nil {
		return ctx.Err()
	}
	// Preflight gets a separate read of the authenticated dump. Never
	// hand the target a partially consumed stream or refetch remote parts.
	if inspector, ok := target.(interface {
		PreflightRestore(context.Context, io.Reader) error
	}); ok {
		inspection, err := decryptFile(ctx, file, identity)
		if err != nil {
			return err
		}
		if err := inspector.PreflightRestore(ctx, inspection); err != nil {
			return err
		}
	}
	// Authenticate the final age chunk before allowing any restore SQL to run.
	plain, err = decryptFile(ctx, file, identity)
	if err != nil {
		return err
	}
	if err := target.Restore(ctx, plain); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Preflight may inspect only a prefix. The database import itself must
	// consume the entire dump before we can install the matching key files.
	// Volume targets verify their own read-back against the signed evidence.
	if m.Volume == nil {
		if err := checkRestoreEnd(plain); err != nil {
			return err
		}
	}
	if keys != nil {
		return keys(ctx, keyFiles)
	}
	return nil
}

func checkRestoreEnd(plain io.Reader) error {
	_, err := io.CopyN(io.Discard, plain, 1)
	if err == nil {
		return ErrIncompleteRestore
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	return archiveReadFailure(err)
}

func (a *Archive) checkManifest(m Manifest, installation work.ID, key ed25519.PublicKey) error {
	if !m.validOrigin() || installation == (work.ID{}) || m.Installation != installation || m.Size <= 0 ||
		m.Digest == (work.Digest{}) || !validTime(m.CreatedAt) || len(key) != ed25519.PublicKeySize ||
		!ed25519.Verify(key, m.signingInput(), m.Signature) {
		return ErrManifest
	}
	// A valid signed dump may have been created with a larger local budget.
	if m.Size > a.maxSize {
		return ErrArchiveSize
	}
	return nil
}

func (a *Archive) download(ctx context.Context, m Manifest, file io.Writer) error {
	digest := sha256.New()
	out := io.MultiWriter(file, digest)
	err := a.transfer(ctx, m, func(key string, size int) error {
		part, err := a.readObject(ctx, key)
		if err != nil {
			return err
		}
		if len(part) != size {
			return ErrIntegrity
		}
		_, err = out.Write(part)
		return err
	})
	if err != nil {
		return err
	}
	var actual work.Digest
	digest.Sum(actual[:0])
	if actual != m.Digest {
		return ErrIntegrity
	}
	return nil
}

func (a *Archive) transfer(ctx context.Context, m Manifest, part func(string, int) error) error {
	prefix := "archives/" + hex.EncodeToString(m.Digest[:]) + "/"
	for index, remaining := int64(0), m.Size; remaining > 0; index++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		size := min(remaining, ObjectSize)
		if err := part(prefix+strconv.FormatInt(index, 10), int(size)); err != nil {
			return err
		}
		remaining -= size
	}
	return nil
}

type archiveReader struct {
	ctx  context.Context
	file *os.File
}

func (r archiveReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(p)
}

func decryptFile(ctx context.Context, file *os.File, identity age.Identity) (io.Reader, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return decryptArchive(archiveReader{ctx, file}, identity)
}

func decryptArchive(source io.Reader, identity age.Identity) (io.Reader, error) {
	reader, err := age.Decrypt(source, identity)
	return reader, archiveReadFailure(err)
}

func authenticateArchive(plain io.Reader) error {
	_, err := io.Copy(io.Discard, plain)
	return archiveReadFailure(err)
}

func archiveReadFailure(err error) error {
	var file *os.PathError
	if err == nil || errors.As(err, &file) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return ErrIntegrity
}

func (a *Archive) putObject(ctx context.Context, key string, body []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return a.objects.Put(ctx, key, body)
}

func (a *Archive) readObject(ctx context.Context, key string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	body, err := a.objects.Get(ctx, key)
	if canceled := ctx.Err(); canceled != nil {
		return nil, canceled
	}
	if errors.Is(err, ErrIntegrity) {
		return nil, ErrIntegrity
	}
	if err != nil {
		return nil, errors.Join(ErrObjectRead, err)
	}
	return body, nil
}

func validTime(at time.Time) bool { return !at.IsZero() && at.Year() > 0 && at.Year() <= 9999 }

func (a *Archive) withScratch(use func(*os.File) error) (resultErr error) {
	file, err := os.CreateTemp(a.dir, "archive-")
	if err != nil {
		return err
	}
	// Windows requires closing the file before removing it.
	if runtime.GOOS == "windows" {
		defer func() { resultErr = errors.Join(resultErr, os.Remove(file.Name())) }()
	}
	defer func() {
		if err := file.Close(); err != nil {
			resultErr = errors.Join(resultErr, err)
		}
	}()
	// Only this descriptor needs the encrypted dump. Unlink before writing so
	// even an abrupt process exit releases the space without a cleanup pass.
	if runtime.GOOS != "windows" {
		if err := os.Remove(file.Name()); err != nil {
			return err
		}
	}
	return use(file)
}

type sizeWriter struct {
	dst       io.Writer
	remaining int64
}

func (w *sizeWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.remaining {
		return 0, ErrArchiveSize
	}
	n, err := w.dst.Write(p)
	w.remaining -= int64(n)
	return n, err
}
