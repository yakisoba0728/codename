package bootstrap

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json/v2"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/codename-dev/codename/internal/cp/rest"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

const previewConfigEnv = "CODENAME_PREVIEW_ACCESS_FILE"
const previewStateName = previewaccess.StateFilename

type previewAccessConfig struct {
	Scope     previewaccess.Scope `json:"scope"`
	Socket    string              `json:"socket"`
	PeerUID   uint32              `json:"peerUid"`
	PublicKey string              `json:"publicKey"`
	SeedFile  string              `json:"seedFile,omitempty"`
	StateFile string              `json:"stateFile,omitempty"`
}

func (p previewAccessConfig) endpoint() cpipc.Endpoint {
	return cpipc.Endpoint{Path: p.Socket, PeerUID: p.PeerUID}
}

func readPreviewConfig(installation work.ID, signer bool) (*previewAccessConfig, error) {
	path, present := os.LookupEnv(previewConfigEnv)
	if !present {
		return nil, nil
	}
	data, err := readSecretKeyFile(path, os.Geteuid(), 16<<10)
	if err != nil {
		return nil, cpipc.ErrConfig
	}
	defer clear(data)
	var cfg previewAccessConfig
	if json.Unmarshal(data, &cfg, json.RejectUnknownMembers(true)) != nil || !cfg.Scope.Valid() ||
		cfg.Scope.Installation != installation || cfg.endpoint().Validate() != nil {
		return nil, cpipc.ErrConfig
	}
	if err := cfg.validate(signer); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (p previewAccessConfig) validate(signer bool) error {
	key, err := hex.DecodeString(p.PublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize || [32]byte(key) == ([32]byte{}) || hex.EncodeToString(key) != p.PublicKey {
		return cpipc.ErrConfig
	}
	if signer {
		if !filepath.IsAbs(p.SeedFile) || filepath.Clean(p.SeedFile) != p.SeedFile ||
			!filepath.IsAbs(p.StateFile) || filepath.Clean(p.StateFile) != p.StateFile || filepath.Base(p.StateFile) != previewStateName ||
			filepath.Dir(p.StateFile) == filepath.Dir(p.SeedFile) || filepath.Dir(p.StateFile) == filepath.Dir(p.Socket) {
			return cpipc.ErrConfig
		}
	} else if p.SeedFile != "" || p.StateFile != "" {
		return cpipc.ErrConfig
	}
	return nil
}

func configuredPreviewAPI(installation work.ID, origin string) (*rest.PreviewAccess, error) {
	cfg, err := readPreviewConfig(installation, false)
	if err != nil || cfg == nil {
		return nil, err
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.Hostname() == cfg.Scope.Zone || strings.HasSuffix(u.Hostname(), "."+cfg.Scope.Zone) {
		return nil, cpipc.ErrConfig
	}
	call, err := cpipc.NewPreviewClient(cfg.endpoint())
	if err != nil {
		return nil, err
	}
	key, _ := hex.DecodeString(cfg.PublicKey)
	return &rest.PreviewAccess{Scope: cfg.Scope, Key: key, Sign: call}, nil
}
