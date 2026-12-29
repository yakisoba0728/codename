package cli

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json/v2"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/client/rest"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
	platformconfig "github.com/codename-dev/codename/internal/platform/config"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

// This is the public input to codename-agent install. In particular, it has
// neither a bearer credential nor an identity, sealing or signing private key.
type nodeInstallConfig struct {
	Role                                     string
	InstallationID, OrganizationID, TargetID client.UID
	TrustGeneration                          uint64
	SigningKeyID, SigningPublicKey           string
	CA, CAFingerprint                        string
	EnrollmentAddress, Gateway               string
	DockerSocket                             string                 `json:",omitempty"`
	DockerUplink                             *validate.DockerUplink `json:",omitempty"`
	WorkloadLogBytes                         int                    `json:",omitzero"`
	Edge                                     *validate.EdgeInstall  `json:",omitempty"`

	server client.UID
}

func (s *session) addNodeConfigFlags(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.String("node-config-file", "", s.t("node.config"))
	flags.String("installation-id", "", s.t("node.installation"))
	flags.Uint64("trust-generation", 0, s.t("node.trust"))
	flags.String("signing-public-key-file", "", s.t("node.key"))
	flags.String("signing-key-id", "work-initial", s.t("node.key-id"))
	flags.String("node-ca-file", "/etc/codename/node-ca.pem", s.t("node.ca"))
	flags.String("node-docker-socket", "/var/run/docker.sock", s.t("node.socket"))
	flags.String("gateway", "", s.t("node.gateway"))
	flags.Int("node-log-bytes", 0, s.message("Workload log spool bytes (0 default, -1 off, 65536–67108864)", "워크로드 로그 스풀 바이트 (0 기본값, -1 끄기, 65536~67108864)"))
	s.addEdgeFlags(cmd)
}

func nodeConfigSelected(cmd *cobra.Command) bool {
	for _, key := range []string{"node-config-file", "installation-id", "trust-generation", "signing-public-key-file", "signing-key-id", "node-ca-file", "node-docker-socket", "node-log-bytes", "gateway"} {
		if cmd.Flags().Changed(key) {
			return true
		}
	}
	return edgeOptionsSelected(cmd) || uplinkOptionsSelected(cmd)
}

func readNodeConfig(cmd *cobra.Command, org client.UID, body []byte) (*nodeInstallConfig, error) {
	flags := cmd.Flags()
	if !flags.Changed("node-config-file") || !flags.Changed("credential-file") || flags.Changed("credential-ref") {
		return nil, issue(errcode.CLI001, "node.outputs", "")
	}
	var grant client.EnrollmentTokenInput
	if !nonzeroID(org) {
		return nil, issue(errcode.CLI001, "invalid", "--org-id")
	}
	if json.Unmarshal(body, &grant) != nil || grant.TargetRef.Kind != client.TargetRefKindServer ||
		len(grant.Roles) != 1 {
		return nil, issue(errcode.CLI001, "node.role", "")
	}
	installation, _ := flags.GetString("installation-id")
	id, err := requiredID(installation, "--installation-id")
	if err != nil || !nonzeroID(id) {
		return nil, issue(errcode.CLI001, "invalid", "--installation-id")
	}
	config := &nodeInstallConfig{Role: string(grant.Roles[0]), OrganizationID: org, InstallationID: id, server: grant.TargetRef.Uid}
	config.TrustGeneration, _ = flags.GetUint64("trust-generation")
	if config.TrustGeneration == 0 {
		return nil, issue(errcode.CLI001, "invalid", "--trust-generation")
	}
	config.SigningKeyID, _ = flags.GetString("signing-key-id")
	config.CA, _ = flags.GetString("node-ca-file")
	if !nodePath(config.CA) {
		return nil, issue(errcode.CLI001, "invalid", "--node-ca-file")
	}
	if err := config.configureRole(cmd); err != nil {
		return nil, err
	}
	if flags.Changed("gateway") {
		origin, _ := flags.GetString("gateway")
		if !nodeOrigin(origin) {
			return nil, issue(errcode.CLI001, "invalid", "--gateway")
		}
		config.Gateway = origin
	}
	if !reviewedName.MatchString(config.SigningKeyID) {
		return nil, issue(errcode.CLI001, "invalid", "--signing-key-id")
	}
	key, _ := flags.GetString("signing-public-key-file")
	config.SigningPublicKey, err = readSigningPublicKey(key)
	if err != nil {
		return nil, err
	}
	// Before MFA, reject settings that cannot fit even with the shortest
	// possible enrollment origin. The actual origin arrives with the grant.
	if !config.fitsMinimumFile() {
		return nil, issue(errcode.CLI001, "node.size", "")
	}
	return config, nil
}

func (config nodeInstallConfig) fitsMinimumFile() bool {
	config.CAFingerprint = "sha256:" + strings.Repeat("0", 64)
	config.EnrollmentAddress = "https://a"
	if config.Gateway == "" {
		config.Gateway = "https://a:7443"
	}
	data, err := json.Marshal(config)
	return err == nil && len(data)+1 <= platformconfig.MaxFileBytes
}

func nodePath(value string) bool {
	return path.IsAbs(value) && path.Clean(value) == value && value != "/" &&
		validate.Text(value, 4096) == nil && !strings.ContainsAny(value, "'\r\n\x00")
}

func readSigningPublicKey(file string) (string, error) {
	invalid := issue(errcode.CLI001, "invalid", "--signing-public-key-file")
	// The installed Ed25519 public key and a private seed have the same
	// length. Require an explicit public-key filename and never read a seed.
	if filepath.Ext(file) != ".pub" {
		return "", invalid
	}
	root, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		return "", invalid
	}
	defer func() { _ = root.Close() }()
	raw, info, err := validate.OpenRegular(root, filepath.Base(file))
	if err != nil {
		return "", invalid
	}
	defer func() { _ = raw.Close() }()
	if info.Size() != ed25519.PublicKeySize || !validate.AllowsFile(raw, validate.IntegrityFile) {
		return "", invalid
	}
	var key [ed25519.PublicKeySize]byte
	if _, err := io.ReadFull(raw, key[:]); err != nil || key == [ed25519.PublicKeySize]byte{} {
		return "", invalid
	}
	return hex.EncodeToString(key[:]), nil
}

func nodeOrigin(value string) bool {
	origin, err := url.ParseRequestURI(value)
	if err != nil || origin.Scheme != "https" || origin.User != nil || origin.Hostname() == "" || origin.Path != "" ||
		origin.ForceQuery || origin.RawQuery != "" || origin.Fragment != "" || strings.HasSuffix(origin.Host, ":") ||
		strings.ContainsAny(value, "'\r\n\x00") {
		return false
	}
	if origin.Port() == "" {
		return true
	}
	_, err = validate.Port(origin.Port())
	return err == nil
}

// Resolve the Docker placement across all pages. A server UUID and a target
// UUID identify different resources, even when the names are identical.
func (config *nodeInstallConfig) resolveTarget(ctx context.Context, api client.ClientInterface, language string, guard protector) error {
	params := &client.ListTargetParams{Runtime: new(client.RuntimeDocker), AcceptLanguage: &language}
	seen := make(map[string]bool)
	for {
		response, err := rest.TakeResponse(api.ListTarget(ctx, config.OrganizationID, params))
		if err != nil {
			return executionError(err)
		}
		page, err := reviewedResource[client.TargetPage](replyFrom(response), guard)
		if err != nil {
			return err
		}
		if err := config.findPlacement(page.Items); err != nil {
			return err
		}
		if page.NextPageToken == nil {
			break
		}
		cursor := *page.NextPageToken
		if !validCursor(cursor) || seen[cursor] {
			return issue(errcode.PLATFORM001, "response", "")
		}
		seen[cursor] = true
		params.PageToken = page.NextPageToken
	}
	if !nonzeroID(config.TargetID) {
		return issue(errcode.RES002, "node.placement", "")
	}
	return nil
}

func (config *nodeInstallConfig) findPlacement(items []client.Target) error {
	for _, item := range items {
		if item.Spec.ServerRef == nil || *item.Spec.ServerRef != config.server {
			continue
		}
		if nonzeroID(config.TargetID) || item.Metadata.Org != config.OrganizationID || item.Spec.Runtime != client.RuntimeDocker ||
			item.Spec.ClusterRef != nil || !nonzeroID(item.Metadata.Uid) || item.Metadata.Uid == config.server ||
			item.Status == nil || item.Status.Phase == client.CommonPhaseDecommissioned || !item.Status.Phase.Valid() {
			return issue(errcode.RES002, "node.placement", "")
		}
		config.TargetID = item.Metadata.Uid
	}
	return nil
}

func (config *nodeInstallConfig) encode(issued client.TokenIssued, now func() time.Time) ([]byte, error) {
	invalid := issue(errcode.PLATFORM001, "node.issued", "")
	if now == nil {
		now = time.Now
	}
	if issued.Metadata.Kind != client.TokenMetadataKindEnrollment || !strings.HasPrefix(issued.Token, "cdn_et_") ||
		issued.Metadata.RevokedAt != nil || !issued.Metadata.ExpiresAt.After(now()) ||
		issued.CaFingerprint == nil || issued.EnrollmentURL == nil {
		return nil, invalid
	}
	fingerprint, prefixed := strings.CutPrefix(*issued.CaFingerprint, "sha256:")
	if _, valid := nodeDigest(fingerprint); !prefixed || !valid {
		return nil, invalid
	}
	config.CAFingerprint = *issued.CaFingerprint
	config.EnrollmentAddress = strings.TrimSuffix(*issued.EnrollmentURL, "/")
	if !nodeOrigin(config.EnrollmentAddress) {
		return nil, invalid
	}
	if config.Gateway == "" {
		endpoint, _ := url.ParseRequestURI(config.EnrollmentAddress)
		host := strings.TrimSuffix(endpoint.Host, ":"+endpoint.Port())
		config.Gateway = "https://" + host + ":7443"
	}
	if config.Gateway == config.EnrollmentAddress {
		return nil, invalid
	}
	data, err := json.Marshal(config, json.Deterministic(true))
	// secretOutput.stage appends a newline to the serialized document.
	if err != nil || len(data)+1 > platformconfig.MaxFileBytes {
		return nil, invalid
	}
	return data, nil
}

type tokenOutput struct {
	credential, config *secretOutput
}

func (out *tokenOutput) prepare(ctx context.Context, cmd *cobra.Command, api client.ClientInterface, config *nodeInstallConfig, language string, guard protector) error {
	var err error
	out.credential, err = newSecretOutput(cmd, "credential-file")
	if err != nil || config == nil {
		return err
	}
	out.config, err = newSecretOutput(cmd, "node-config-file")
	if err != nil {
		return err
	}
	return config.resolveTarget(ctx, api, language, guard)
}

func (out tokenOutput) write(issued client.TokenIssued, config *nodeInstallConfig, guard protector, now func() time.Time) error {
	if config == nil {
		return out.credential.write(issued.Token)
	}
	body, err := config.encode(issued, now)
	if err != nil {
		return err
	}
	if !guard.safe(body) {
		return issue(errcode.PLATFORM001, "node.issued", "")
	}
	if err := out.config.stage(string(body)); err != nil {
		return err
	}
	if err := out.credential.write(issued.Token); err != nil {
		return err
	}
	out.config.written = true
	return nil
}

func (out *tokenOutput) close() {
	if out.config != nil {
		out.config.close()
	}
	if out.credential != nil {
		out.credential.close()
	}
}
