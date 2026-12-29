package bootstrap

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	dockerexec "github.com/codename-dev/codename/internal/adapters/docker"
	"github.com/codename-dev/codename/internal/adapters/traefik"
	"github.com/codename-dev/codename/internal/agent/spool"
	"github.com/codename-dev/codename/internal/platform/config"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/update"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

const nodeUsage = `usage: codename-agent install --state-dir DIR [--config FILE] [--prepare-only] < ENROLLMENT_TOKEN
       codename-agent status --state-dir DIR [--json]
       codename-agent uninstall --state-dir DIR [--apply]`

// Generated files must fit the same limit on the next config.ReadPrivate.
const nodeFileLimit = config.MaxFileBytes

var (
	errNodeConfig = errors.New("invalid node configuration, runtime or trust pins")
	errNodeState  = errors.New("incomplete or conflicting node state; check the private state directory")
	errNodeLock   = errors.New("cannot lock the private node directory; check permissions and other installers")
	errNodeSocket = errors.New("cannot query Docker Engine on the configured Unix socket")
	errNodeEngine = errors.New("unsupported Docker Engine; require Linux and API 1.57 or later")
	errNodeRoutes = errors.New("cannot prepare the dedicated Traefik route directory, check the path and permissions")
)

// nodeInstallConfig carries public inputs only. The installer owns every local
// path, and only enrollment can supply an agent ID and enrollment generation.
type nodeInstallConfig struct {
	Role                                     string
	InstallationID, OrganizationID, TargetID work.ID
	TrustGeneration                          uint64
	SigningKeyID, SigningPublicKey           string
	CA, CAFingerprint                        string
	EnrollmentAddress, Gateway               string
	DockerSocket                             string                 `json:",omitempty"`
	DockerUplink                             *validate.DockerUplink `json:",omitempty"`
	WorkloadLogBytes                         int                    `json:",omitzero"`
	Kubernetes                               jsontext.Value         `json:",omitempty"`
	Edge                                     *validate.EdgeInstall  `json:",omitempty"`
}

type nodeCommand struct {
	dir, file   string
	prepareOnly bool
	jsonStatus  bool
	apply       bool
	output      io.Writer
}

func runNodeCommand(ctx context.Context, args []string, stdin io.Reader, output io.Writer) int {
	n := nodeCommand{output: output}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&n.dir, "state-dir", "", "private node directory")
	switch args[0] {
	case "install":
		flags.StringVar(&n.file, "config", "", "public node configuration")
		flags.BoolVar(&n.prepareOnly, "prepare-only", false, "prepare without enrollment")
	case "status":
		flags.BoolVar(&n.jsonStatus, "json", false, "print local status as JSON")
	case "uninstall":
		flags.BoolVar(&n.apply, "apply", false, "remove the verified environment after stopping the agent")
	default:
		_, _ = fmt.Fprintln(output, nodeUsage)
		return 2
	}
	err := flags.Parse(args[1:])
	if errors.Is(err, flag.ErrHelp) {
		_, _ = fmt.Fprintln(output, nodeUsage)
		return 0
	}
	if err != nil || flags.NArg() != 0 || !nodePath(n.dir) || n.file != "" && !nodePath(n.file) {
		_, _ = fmt.Fprintln(output, nodeUsage)
		return 2
	}
	switch args[0] {
	case "install":
		err = n.install(ctx, stdin)
	case "status":
		err = n.status()
	case "uninstall":
		err = n.uninstall(ctx)
	}
	if err != nil {
		_, _ = fmt.Fprintln(output, err)
		return 2
	}
	return 0
}

func nodePath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && path != "/" && !strings.ContainsAny(path, "'\r\n\x00")
}

func (n nodeCommand) path(name string) string { return filepath.Join(n.dir, name) }

func (n nodeCommand) install(ctx context.Context, stdin io.Reader) error {
	if n.file == "" && !exists(n.path("install.json")) {
		return errors.New("first installation requires --config FILE")
	}
	unlock, err := update.Lock(n.dir)
	if err != nil {
		return errNodeLock
	}
	defer unlock()
	if n.file != "" {
		if err := n.prepare(ctx); err != nil {
			return err
		}
	}
	state, err := n.load()
	if err != nil {
		return err
	}
	if !state.session.valid() && state.request == "" {
		if err := n.finishPreparation(ctx, &state); err != nil {
			return err
		}
	}
	if !state.session.valid() {
		if n.prepareOnly {
			return n.show(state)
		}
		e := newEnrollment(n.path("session.json"), n.output)
		if err := e.run(ctx, stdin); err != nil {
			return err
		}
		state, err = n.load()
		if err != nil {
			return err
		}
	}
	// Once issuance is committed, restoring a missing environment is purely
	// local preparation. It must also work with --prepare-only.
	return n.finishEnvironment(state)
}

func (n nodeCommand) finishEnvironment(state nodeState) error {
	if !state.session.valid() {
		return errNodeState
	}
	if !state.configured {
		if installOnce(n.path("agent.env"), state.env) != nil {
			return errNodeState
		}
		state.configured = true
	}
	return n.show(state)
}

func (s nodeInstallConfig) preflight(ctx context.Context) error {
	if s.Role == "edge" && (s.Edge == nil || traefik.PrepareDirectory(s.Edge.Directory) != nil) {
		return errNodeRoutes
	}
	if s.Role == "workload" {
		bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := dockerexec.CheckEngine(bounded, s.DockerSocket); errors.Is(err, errcode.RUN001) {
			return errNodeEngine
		} else if err != nil {
			return errNodeSocket
		}
	}
	return nil
}

// prepare never adopts an orphaned certificate, journal, or unfinished request.
// A valid existing identity key may be provisioned before first installation.
func (n nodeCommand) prepare(ctx context.Context) error {
	raw, err := config.ReadPublic(n.file)
	if err != nil {
		return errNodeConfig
	}
	var setup nodeInstallConfig
	if json.Unmarshal(raw, &setup, json.RejectUnknownMembers(true)) != nil {
		return errNodeConfig
	}
	setup.CAFingerprint = strings.TrimPrefix(setup.CAFingerprint, "sha256:")
	setup.Gateway = strings.TrimSuffix(setup.Gateway, "/")
	setup.EnrollmentAddress = strings.TrimSuffix(setup.EnrollmentAddress, "/")
	if setup.Role == "" {
		setup.Role = "workload"
	}
	if setup.Role == "workload" && setup.DockerSocket == "" {
		setup.DockerSocket = "/var/run/docker.sock"
	}
	session := setup.session(n.dir)
	root, pin, err := session.pinnedCA()
	if err != nil || !root.IsCA || sha256.Sum256(root.Raw) != pin || !setup.valid(session) {
		return errNodeConfig
	}
	setup.CA = n.path("ca.pem")
	session.CA = setup.CA
	// Check all generated files before pinning the setup to the directory.
	// Issuing the first generation leaves the UUID and generation widths unchanged.
	if _, err := setup.environment(session); err != nil {
		return err
	}
	if _, err := marshalNodeFile(session); err != nil {
		return err
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root.Raw})
	return n.saveSetup(ctx, setup, ca)
}

func marshalNodeFile(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > nodeFileLimit {
		return nil, errNodeConfig
	}
	return raw, nil
}

func (n nodeCommand) saveSetup(ctx context.Context, setup nodeInstallConfig, ca []byte) error {
	snapshot, err := marshalNodeFile(setup)
	if err != nil {
		return err
	}
	path := n.path("install.json")
	if saved, err := config.ReadPrivate(path); err == nil {
		if !bytes.Equal(saved, snapshot) {
			return errNodeState
		}
		if exists(n.path("session.json")) {
			return nil
		}
	} else if exists(path) {
		return errNodeState
	}
	if !n.fresh() {
		return errNodeState
	}
	if err := setup.preflight(ctx); err != nil {
		return err
	}
	if installOnce(setup.CA, ca) != nil || installOnce(path, snapshot) != nil {
		return errNodeState
	}
	return nil
}

// Only fresh setups with --config have just passed preflight. A pending
// request or an issued session skips this step entirely, even offline.
func (n nodeCommand) finishPreparation(ctx context.Context, state *nodeState) error {
	if n.file == "" || !state.sessionMissing {
		if err := state.setup.preflight(ctx); err != nil {
			return err
		}
	}
	if !state.sessionMissing {
		return nil
	}
	raw, err := marshalNodeFile(state.session)
	if err != nil || !n.fresh() || installOnce(n.path("session.json"), raw) != nil {
		return errNodeState
	}
	state.sessionMissing = false
	return nil
}

func (n nodeCommand) fresh() bool {
	for _, name := range []string{"session.json", "node.pem", "agent.env", enrollmentStateFile} {
		if exists(n.path(name)) {
			return false
		}
	}
	return !hasNodeHistory(n.dir)
}

// A node without an issued session cannot have run a journal or returned
// from an expired certificate, even if the primary state file is gone.
func hasNodeHistory(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	for _, entry := range entries {
		name := entry.Name()
		switch name {
		case "current.json", "pending.json", "return-request.json", "journal.db", "journal.db-wal", "journal.db-shm", "journal.db-journal":
			return true
		}
		if number, ok := strings.CutPrefix(name, "node-"); ok && strings.HasSuffix(number, ".pem") {
			if _, err := strconv.ParseUint(strings.TrimSuffix(number, ".pem"), 10, 64); err == nil {
				return true
			}
		}
	}
	return false
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, os.ErrNotExist)
}

func (s nodeInstallConfig) session(dir string) sessionConfig {
	return sessionConfig{
		Role: s.Role, InstallationID: s.InstallationID, OrganizationID: s.OrganizationID, TargetID: s.TargetID,
		SigningKeyID: s.SigningKeyID, SigningPublicKey: s.SigningPublicKey, TrustGeneration: s.TrustGeneration,
		CA: s.CA, CAFingerprint: s.CAFingerprint, EnrollmentAddress: s.EnrollmentAddress,
		ReturnDirectory: dir, Identity: filepath.Join(dir, "node.key"), Certificate: filepath.Join(dir, "node.pem"),
		Journal: filepath.Join(dir, "journal.db"),
	}
}

func (s nodeInstallConfig) valid(c sessionConfig) bool {
	if !c.scoped() || !nodeOrigin(s.Gateway) || !nodeOrigin(s.EnrollmentAddress) || s.Gateway == s.EnrollmentAddress {
		return false
	}
	if s.DockerUplink != nil && (s.Role != "workload" || s.DockerUplink.InvalidField() != "") {
		return false
	}
	if s.Role != "edge" && s.Edge != nil {
		return false
	}
	switch s.Role {
	case "edge":
		return s.DockerSocket == "" && s.WorkloadLogBytes == 0 && len(s.Kubernetes) == 0 &&
			s.Edge != nil && s.Edge.InvalidField() == "" &&
			!strings.HasPrefix(s.Edge.Directory+"/", c.ReturnDirectory+"/") &&
			!strings.HasPrefix(c.ReturnDirectory+"/", s.Edge.Directory+"/")
	case "workload":
		return nodePath(s.DockerSocket) && len(s.Kubernetes) == 0 &&
			(s.WorkloadLogBytes == 0 || s.WorkloadLogBytes == WorkloadLogsOff || s.WorkloadLogBytes >= spool.MinBytes && s.WorkloadLogBytes <= spool.MaxBytes)
	case clusterConnector:
		var kube KubernetesRuntimeConfig
		if s.DockerSocket != "" || s.WorkloadLogBytes != 0 || json.Unmarshal(s.Kubernetes, &kube, json.RejectUnknownMembers(true)) != nil {
			return false
		}
		account := kube.ServiceAccount
		return nodeOrigin(account.Server) && nodePath(account.CAFile) && nodePath(account.TokenFile) &&
			kube.Routing.Namespace != "" && kube.Routing.Controller != "" && kube.Routing.Class != "" &&
			kube.Routing.TLSSecret != "" && kubernetesGatewayRoutes(kube.Routing).Accepts()
	default:
		return false
	}
}

func nodeOrigin(value string) bool {
	_, err := gatewayConfiguration([]string{"--gateway", value})
	return err == nil && !strings.HasSuffix(value, "/") && !strings.ContainsAny(value, "'\r\n\x00")
}

// The existing workload startup reads a session path from the environment.
// Edge and Kubernetes agents read enrollmentFile and forbid a second session.
func (s nodeInstallConfig) environment(c sessionConfig) ([]byte, error) {
	session := filepath.Join(c.ReturnDirectory, "session.json")
	registration := map[string]any{"role": c.Role, "installationId": c.InstallationID, "targetId": c.TargetID}
	var env bytes.Buffer
	fmt.Fprintf(&env, "CODENAME_GATEWAY='%s'\nSTATE_DIRECTORY='%s'\n", s.Gateway, c.ReturnDirectory)
	if c.workloadRole() {
		registration["runtime"], registration["agentId"], registration["dockerSocket"] = "docker", c.AgentID, s.DockerSocket
		if s.DockerUplink != nil {
			registration["dockerUplink"] = s.DockerUplink
		}
		if s.WorkloadLogBytes != 0 {
			registration["workloadLogBytes"] = s.WorkloadLogBytes
		}
		fmt.Fprintf(&env, "%s='%s'\n", sessionConfigEnv, session)
	} else if c.Role == "edge" {
		registration["runtime"], registration["enrollmentFile"], registration["edge"] = "docker", session, s.Edge
	} else {
		registration["runtime"], registration["enrollmentFile"], registration["kubernetes"] = "kubernetes", session, s.Kubernetes
	}
	raw, err := json.Marshal(registration, json.Deterministic(true))
	if err != nil || bytes.ContainsAny(raw, "'\r\n\x00") {
		return nil, errNodeConfig
	}
	fmt.Fprintf(&env, "%s='%s'\n", runtimeConfigEnv, raw)
	if env.Len() > nodeFileLimit {
		return nil, errNodeConfig
	}
	return env.Bytes(), nil
}
