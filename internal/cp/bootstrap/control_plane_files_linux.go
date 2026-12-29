package bootstrap

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/adapters/pki"
	local "github.com/codename-dev/codename/internal/cp/local/install"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/update"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

const (
	workKeyID   = "work-initial"
	planeRecord = "control-plane-install.json"
	planeKit    = "recovery-master.age"
	planeLogins = "install-database.json"
)

type planeFile struct {
	name string
	data []byte
	mode os.FileMode
	uid  int
}

type planeDigest struct {
	SHA256 [32]byte
	Mode   os.FileMode
	UID    int
}

type planeState struct {
	Options     planeOptions
	UIDs        local.UIDs
	Expires     time.Time
	Target      [32]byte
	Files       map[string]planeDigest
	Phase       string
	ManagedBoot bool `json:",omitempty"`
}

func (s planeState) databaseConfig(dir string) recoveryDatabaseConfig {
	config := recoveryDatabaseConfig{
		DSNFile: s.Options.AdminFile, Directory: filepath.Join(dir, "db"),
		Roles: map[string]recoveryLoginFile{"backup": {}, "migrator": {}, "recovery": {}},
	}
	for role, uid := range s.UIDs {
		config.Roles[role] = recoveryLoginFile{UID: int(uid)}
	}
	return config
}

func (s planeState) roleFiles(dir string) ([]planeFile, error) {
	db := s.databaseConfig(dir)
	if !db.valid() {
		return nil, errors.New("four distinct service UIDs are required")
	}
	inventory, err := json.Marshal(db, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	worker, err := (id.Random{}).New()
	if err != nil {
		return nil, err
	}
	addresses := s.Options.listeners()
	peer := func(name, role string) cpipc.Endpoint {
		return cpipc.Endpoint{Path: "/run/codename/" + name, PeerUID: s.UIDs[role]}
	}
	edge := peer("edge-relay/work.sock", "gateway")
	relay := peer("edge-relay/work.sock", "worker")
	supply := peer("supply/intake.sock", "api")
	configs := map[string]productConfig{
		"worker": {
			WorkerPrincipal: worker, WorkerSocket: peer("sign/work.sock", "signer"),
			EdgeRelay: &edge, SupplyIntake: &supply, ReleaseRollouts: true,
		},
		"signer": {
			SigningKeyID: workKeyID, SigningSeed: dir + "/signer/work.seed", NodeCA: dir + "/ca.pem",
			NodeCAKey: dir + "/signer/node-ca.seed", EnrollmentTokenKey: dir + "/signer/enrollment-token.key",
			EnrollmentLookupSocket: peer("enrollment-lookup/lookup.sock", "api"),
			WorkerSocket:           peer("sign/work.sock", "worker"), GatewaySocket: peer("session/agent.sock", "gateway"),
		},
		"gateway": {
			Listen: addresses.Gateway, EnrollmentListen: addresses.Enrollment,
			TLSCertificate: dir + "/gateway/tls.crt", TLSKey: dir + "/gateway/tls.key", NodeCA: dir + "/ca.pem",
			GatewaySocket: peer("session/agent.sock", "signer"), EdgeRelay: &relay,
		},
	}
	files := []planeFile{{planeLogins, inventory, 0o400, 0}}
	files = append(files, s.roleEnvironment(dir)...)
	for role, cfg := range configs {
		cfg.Installation = s.Options.ID
		cfg.DatabaseDSNFile = filepath.Join(db.Directory, "initial", role+".dsn")
		data, err := json.Marshal(cfg, json.OmitZeroStructFields(true))
		if err != nil {
			return nil, err
		}
		files = append(files, planeFile{role + "/server.json", data, 0o400, int(s.UIDs[role])})
	}
	return files, nil
}

func (s planeState) roleEnvironment(dir string) []planeFile {
	addresses := s.Options.listeners()
	peers := fmt.Sprintf(`CODENAME_API_UID=%[1]d
CODENAME_WORKER_UID=%[2]d
CODENAME_GATEWAY_UID=%[3]d
CODENAME_PROVIDER_MATERIAL_SOCKET=/run/codename/provider-material/accept.sock
CODENAME_PROVIDER_MATERIAL_API_UID=%[1]d
CODENAME_PROVIDER_MATERIAL_WORKER_UID=%[2]d
CODENAME_ROUTE_COMPLETION_SOCKET=/run/codename/supply/route.sock
CODENAME_ROUTE_COMPLETION_API_UID=%[1]d
CODENAME_ROUTE_COMPLETION_WORKER_UID=%[2]d
`, s.UIDs["api"], s.UIDs["worker"], s.UIDs["gateway"])
	api := fmt.Sprintf(`CODENAME_INSTALLATION_ID=%[1]s
CODENAME_DATABASE_DSN_FILE=%[2]s/db/initial/api.dsn
CODENAME_IDENTITY_KEY_FILE=%[2]s/api/identity.key
CODENAME_MANAGEMENT_ADDRESS=%[3]s
CODENAME_MANAGEMENT_CERT_FILE=%[2]s/api/tls.crt
CODENAME_MANAGEMENT_KEY_FILE=%[2]s/api/tls.key
CODENAME_MANAGEMENT_TLS_TERMINATION=local
CODENAME_BOOTSTRAP_SOCKET=/run/codename/bootstrap/local.sock
CODENAME_ENROLLMENT_LOOKUP_SOCKET=/run/codename/enrollment-lookup/lookup.sock
CODENAME_ENROLLMENT_LOOKUP_SIGNER_UID=%[4]d
CODENAME_ENROLLMENT_URL=https://%[5]s
CODENAME_ENROLLMENT_TOKEN_KEY_FILE=%[2]s/api/enrollment-token.key
CODENAME_ENROLLMENT_CA_FILE=%[2]s/api/node-ca.pem
CODENAME_SUPPLY_INTAKE=1
CODENAME_GITHUB_INTAKE_SOCKET=/run/codename/supply/intake.sock
CODENAME_GITHUB_WORKER_UID=%[6]d
CODENAME_TRANSITION_SIGNER_SOCKET=/run/codename/transition/review.sock
CODENAME_TRANSITION_SIGNER_UID=%[4]d
`, s.Options.ID, dir, addresses.Management, s.UIDs["signer"], addresses.Enrollment, s.UIDs["worker"])
	// Without an explicit role config the edge socket selects the standalone
	// route signer, which does not serve enrollment or normal work signing.
	signer := fmt.Sprintf(`CODENAME_ROLE_CONFIG=%s/signer/server.json
CODENAME_TRANSITION_SIGNER_SOCKET=/run/codename/transition/review.sock
CODENAME_TRANSITION_SIGNER_API_UID=%d
CODENAME_EDGE_SIGNER_SOCKET=/run/codename/sign/edge.sock
CODENAME_EDGE_SIGNER_WORKER_UID=%d
`, dir, s.UIDs["api"], s.UIDs["worker"])
	workerEnv := fmt.Sprintf(`CODENAME_EDGE_SIGNER_SOCKET=/run/codename/sign/edge.sock
CODENAME_EDGE_SIGNER_UID=%d
`, s.UIDs["signer"])
	return []planeFile{
		{"peers.env", []byte(peers), 0o644, 0},
		{"api/environment", []byte(api), 0o400, int(s.UIDs["api"])},
		{"signer/environment", []byte(signer), 0o400, int(s.UIDs["signer"])},
		{"worker/environment", []byte(workerEnv), 0o400, int(s.UIDs["worker"])},
	}
}

func serverPair(ip string, from, until time.Time, parent *x509.Certificate, signer ed25519.PrivateKey) ([]byte, []byte, error) {
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	defer clear(key)
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	cert := &x509.Certificate{
		Subject: pkix.Name{CommonName: ip}, SerialNumber: serial.Add(serial, big.NewInt(1)),
		NotBefore: from, NotAfter: until, IPAddresses: []net.IP{net.ParseIP(ip)},
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, parent, public, signer)
	if err != nil {
		return nil, nil, err
	}
	pkcs, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	defer clear(pkcs)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs}), nil
}

func (s planeState) trustFiles(now time.Time) ([]planeFile, error) {
	from := now.Add(-time.Minute)
	der, caKey, err := pki.CreateRoot(from, 5*365*24*time.Hour)
	if err != nil {
		return nil, err
	}
	defer clear(caKey)
	ca, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	root := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	managementDER, issuer, err := pki.CreateManagementRoot(from, s.Expires.Sub(from))
	if err != nil {
		return nil, err
	}
	defer clear(issuer)
	managementCA, err := x509.ParseCertificate(managementDER)
	if err != nil {
		return nil, err
	}
	managementRoot := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: managementDER})
	management, apiKey, err := serverPair("127.0.0.1", from, s.Expires, managementCA, issuer)
	if err != nil {
		return nil, err
	}
	gateway, gatewayKey, err := serverPair(s.Options.GatewayIP, from, s.Expires, ca, caKey)
	if err != nil {
		return nil, err
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	defer clear(private)
	identity, enrollment := make([]byte, 32), make([]byte, 32)
	rand.Read(identity)
	rand.Read(enrollment)
	api, gw, signer := int(s.UIDs["api"]), int(s.UIDs["gateway"]), int(s.UIDs["signer"])
	return []planeFile{
		{"identity.key", identity, 0o600, 0}, {"api/identity.key", identity, 0o400, api},
		{"api/enrollment-token.key", enrollment, 0o400, api}, {"signer/enrollment-token.key", enrollment, 0o400, signer},
		{"ca.pem", root, 0o644, 0}, {"api/node-ca.pem", root, 0o400, api}, {"signer/node-ca.seed", caKey.Seed(), 0o400, signer},
		{"work.pub", public, 0o600, 0}, {"signer/work.seed", private.Seed(), 0o400, signer},
		{"management-ca.pem", managementRoot, 0o644, 0}, {"api/tls.crt", management, 0o400, api}, {"api/tls.key", apiKey, 0o400, api},
		{"gateway/tls.crt", gateway, 0o400, gw}, {"gateway/tls.key", gatewayKey, 0o400, gw},
	}, nil
}

func (s planeState) save(dir string) error {
	body, err := json.Marshal(s, json.Deterministic(true))
	if err != nil {
		return err
	}
	return update.WriteFile(filepath.Join(dir, planeRecord), body, 0o400)
}

func (s *planeState) stage(dir string, now time.Time) error {
	s.Expires = now.UTC().Truncate(time.Second).Add(365 * 24 * time.Hour)
	files, err := s.roleFiles(dir)
	if err != nil {
		return err
	}
	keys, err := s.trustFiles(now)
	if err != nil {
		return err
	}
	defer func() {
		for _, key := range keys {
			clear(key.data)
		}
	}()
	stage, err := os.MkdirTemp(filepath.Dir(dir), ".codename-setup-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	if err := s.writeFiles(stage, append(files, keys...)); err != nil {
		return err
	}
	storage := secretKeyFilesIn(stage, int(s.UIDs["api"]), int(s.UIDs["worker"]))
	if err := storage.initialize(filepath.Join(stage, planeKit)); err != nil {
		return errors.New("could not initialize storage keys and recovery copy")
	}
	s.Phase = "configured"
	if err := s.save(stage); err != nil {
		return err
	}
	if err := os.Chmod(stage, 0o755); err != nil {
		return err
	}
	if !absent(dir) {
		return errors.New("configuration appeared during installation, refusing to replace it")
	}
	if err := os.Rename(stage, dir); err != nil {
		return err
	}
	return syncCredentialDirectory(filepath.Dir(dir))
}

func (s *planeState) writeFiles(stage string, files []planeFile) error {
	if err := os.Mkdir(filepath.Join(stage, "db"), 0o755); err != nil {
		return err
	}
	if err := os.Chmod(filepath.Join(stage, "db"), 0o755); err != nil {
		return err
	}
	for role := range s.UIDs {
		if err := os.Mkdir(filepath.Join(stage, role), 0o700); err != nil {
			return err
		}
	}
	s.Files = make(map[string]planeDigest, len(files))
	for _, f := range files {
		path := filepath.Join(stage, f.name)
		if err := update.WriteFile(path, f.data, f.mode); err != nil {
			return err
		}
		if err := os.Chown(path, f.uid, -1); err != nil {
			return err
		}
		s.Files[f.name] = planeDigest{sha256.Sum256(f.data), f.mode, f.uid}
	}
	for role, uid := range s.UIDs {
		if err := os.Chown(filepath.Join(stage, role), int(uid), -1); err != nil {
			return err
		}
	}
	return nil
}

func (s planeState) verifyFiles(dir string) error {
	for role, uid := range s.UIDs {
		info, err := os.Lstat(filepath.Join(dir, role))
		if err != nil || info.Mode() != os.ModeDir|0o700 || !validate.OwnerIs(info, int64(uid)) {
			return fmt.Errorf("check owner and mode of %s/%s", dir, role)
		}
	}
	for name, digest := range s.Files {
		if !filepath.IsLocal(name) || filepath.Clean(name) != name || strings.Count(name, "/") > 2 {
			return errors.New("invalid installation record")
		}
		actual, err := readPlaneDigest(filepath.Join(dir, name), digest.Mode, digest.UID)
		if err != nil || actual != digest {
			return fmt.Errorf("existing %s/%s changed or is missing, restore the original file before retrying", dir, name)
		}
	}
	return nil
}

func readPlaneDigest(path string, mode os.FileMode, uid int) (planeDigest, error) {
	parent, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return planeDigest{}, err
	}
	defer func() { _ = parent.Close() }()
	f, info, err := validate.OpenRegular(parent, filepath.Base(path))
	if err != nil {
		return planeDigest{}, err
	}
	defer func() { _ = f.Close() }()
	if !validate.OwnedByUID(info, uid) || info.Mode() != mode || info.Size() < 1 || info.Size() > 64<<10 {
		return planeDigest{}, os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, (64<<10)+1))
	defer clear(data)
	if err != nil || int64(len(data)) != info.Size() {
		return planeDigest{}, os.ErrInvalid
	}
	return planeDigest{sha256.Sum256(data), mode, uid}, nil
}
