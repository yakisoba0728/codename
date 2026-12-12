package bootstrap

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"time"

	"github.com/codename-dev/codename/internal/platform/config"
	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/platform/work"
)

type nodeState struct {
	setup                nodeInstallConfig
	session              sessionConfig
	sessionMissing       bool
	env                  []byte
	configured           bool
	request, fingerprint string
	generation           uint64
	expires              time.Time
}

func (n nodeCommand) status() error {
	state, err := n.load()
	if err != nil {
		return err
	}
	return n.show(state)
}

func (n nodeCommand) show(state nodeState) error {
	report := n.report(state)
	if n.jsonStatus {
		raw, err := json.Marshal(report)
		if err != nil {
			return err
		}
		_, err = n.output.Write(append(raw, '\n'))
		return err
	}
	_, _ = fmt.Fprintf(n.output, "local status %s role=%s target=%s\n", report.Phase, report.Role, report.TargetID)
	if report.Generation != 0 {
		_, _ = fmt.Fprintf(n.output, "agent %s generation=%d certificate-expires=%s\n",
			report.AgentID, report.Generation, report.CertificateExpiresAt.Format(time.RFC3339))
		if report.Environment != "" {
			_, _ = fmt.Fprintf(n.output, "environment %s\n", report.Environment)
		} else {
			_, _ = fmt.Fprintln(n.output, "environment missing")
		}
	} else if report.EnrollmentID != "" {
		_, _ = fmt.Fprintf(n.output, "enrollment %s fingerprint %s request-expires=%s\n",
			report.EnrollmentID, report.Fingerprint, report.RequestExpiresAt.Format(time.RFC3339))
	}
	return nil
}

// Both output formats use the same public fields. The receipt retained for
// the initial sealing key is no longer a pending request after issuance.
type nodeStatusReport struct {
	Phase                string    `json:"phase"`
	Role                 string    `json:"role"`
	TargetID             work.ID   `json:"targetId"`
	AgentID              work.ID   `json:"agentId,omitzero"`
	Generation           uint64    `json:"generation,omitzero"`
	CertificateExpiresAt time.Time `json:"certificateExpiresAt,omitzero"`
	Environment          string    `json:"environment,omitempty"`
	EnrollmentID         string    `json:"enrollmentId,omitempty"`
	Fingerprint          string    `json:"fingerprint,omitempty"`
	RequestExpiresAt     time.Time `json:"requestExpiresAt,omitzero"`
}

func (n nodeCommand) report(state nodeState) nodeStatusReport {
	report := nodeStatusReport{Phase: state.phase(), Role: state.session.Role, TargetID: state.session.TargetID}
	if state.session.valid() {
		report.AgentID, report.Generation = state.session.AgentID, state.generation
		report.CertificateExpiresAt = state.expires.UTC()
		if state.configured {
			report.Environment = n.path("agent.env")
		}
	} else if state.request != "" {
		report.EnrollmentID, report.Fingerprint = state.request, "sha256:"+state.fingerprint
		report.RequestExpiresAt = state.expires.UTC()
	}
	return report
}

func (s nodeState) phase() string {
	switch {
	case s.sessionMissing:
		return "preparation-incomplete"
	case s.session.valid() && !time.Now().Before(s.expires):
		return "return-required"
	case s.session.valid() && !s.configured:
		return "configuration-missing"
	case s.session.valid():
		return "enrolled"
	case s.request != "":
		return "awaiting-result"
	default:
		return "prepared"
	}
}

// load is also used while a running installer waits for approval. It never
// takes the writer lock, creates keys, repairs files or contacts the CP.
func (n nodeCommand) load() (nodeState, error) {
	var state nodeState
	if checkReturnDirectory(n.dir) != nil || !execargv.TrustedDirectory(n.dir) {
		return state, errNodeState
	}
	if ok, err := readReturnState(n.path("install.json"), &state.setup); err != nil || !ok || state.setup.CA != n.path("ca.pem") {
		return state, errNodeState
	}
	ok, err := readReturnState(n.path("session.json"), &state.session)
	if err != nil {
		return state, errNodeState
	}
	if !ok {
		// install.json is published after the CA and before the session.
		// Only a writer may finish this interrupted first preparation.
		if !n.fresh() {
			return state, errNodeState
		}
		state.session = state.setup.session(n.dir)
		state.sessionMissing = true
	}
	c := state.session
	if !matchesNodeSetup(c, state.setup.session(n.dir)) || !state.setup.valid(c) {
		return state, errNodeState
	}
	root, pin, err := c.pinnedCA()
	if err != nil || !root.IsCA || sha256.Sum256(root.Raw) != pin || state.inspect(root) != nil {
		return state, errNodeState
	}
	state.env, err = state.setup.environment(c)
	if err != nil {
		return state, errNodeConfig
	}
	if exists(n.path("agent.env")) {
		saved, err := config.ReadPrivate(n.path("agent.env"))
		if err != nil || !c.valid() || !bytes.Equal(saved, state.env) {
			return state, errNodeState
		}
		state.configured = true
	}
	return state, nil
}

// Compare only the scope, trust pins and paths the installer owns. Other
// session settings belong to the operator and survive enrollment and reruns.
func matchesNodeSetup(c, want sessionConfig) bool {
	return (c.AgentID == (work.ID{})) == (c.EnrollmentGeneration == 0) &&
		c.Role == want.Role && c.InstallationID == want.InstallationID && c.OrganizationID == want.OrganizationID &&
		c.TargetID == want.TargetID && c.TrustGeneration == want.TrustGeneration &&
		c.SigningKeyID == want.SigningKeyID && c.SigningPublicKey == want.SigningPublicKey &&
		c.CA == want.CA && c.CAFingerprint == want.CAFingerprint && c.EnrollmentAddress == want.EnrollmentAddress &&
		c.Identity == want.Identity && c.Certificate == want.Certificate && c.Journal == want.Journal && c.ReturnDirectory == want.ReturnDirectory
}

func (s *nodeState) inspect(root *x509.Certificate) error {
	c := s.session
	var returned returnedCredential
	committed, err := readReturnState(filepath.Join(c.ReturnDirectory, "current.json"), &returned)
	defer clear(returned.SealingKey)
	if err != nil || committed && !c.valid() {
		return errNodeState
	}
	var key ed25519.PrivateKey
	if exists(c.Identity) {
		key, err = readEnrollmentIdentity(c.Identity)
		if err != nil {
			return errNodeState
		}
		defer clear(key)
	}
	if !committed {
		if err := s.inspectRequest(key); err != nil {
			return err
		}
	}
	if !c.valid() {
		if hasNodeHistory(c.ReturnDirectory) || exists(c.Certificate) && s.request == "" {
			return errNodeState
		}
		return nil
	}
	if len(key) == 0 || c.EnrollmentGeneration != 1 {
		return errNodeState
	}
	return s.inspectIssued(root, key, returned, committed)
}

func (s *nodeState) inspectIssued(root *x509.Certificate, key ed25519.PrivateKey, returned returnedCredential, committed bool) error {
	c := s.session
	s.generation = c.EnrollmentGeneration
	if committed {
		if returned.EnrollmentGeneration <= s.generation || len(returned.SealingKey) != 32 || len(returned.Certificate) == 0 {
			return errNodeState
		}
		s.generation = returned.EnrollmentGeneration
		c.Certificate = filepath.Join(c.ReturnDirectory, fmt.Sprintf("node-%d.pem", s.generation))
	}
	chain, err := config.ReadPrivate(c.Certificate)
	if committed && !exists(c.Certificate) {
		// The connected agent materializes this copy on its next start.
		chain, err = returned.Certificate, nil
	}
	if err != nil {
		return errNodeState
	}
	return s.inspectCertificate(root, key, chain)
}

func (s *nodeState) inspectRequest(key ed25519.PrivateKey) error {
	var request enrollmentState
	found, err := readReturnState(filepath.Join(s.session.ReturnDirectory, enrollmentStateFile), &request)
	defer clear(request.SealingKey)
	if err != nil || !found && s.session.valid() {
		return errNodeState
	}
	if !found {
		return nil
	}
	csr, err := x509.ParseCertificateRequest(request.CSR)
	if err != nil || len(key) == 0 || csr.CheckSignature() != nil || !key.Public().(ed25519.PublicKey).Equal(csr.PublicKey) || len(request.SealingKey) != 32 {
		return errNodeState
	}
	if request.EnrollmentID == "" && !s.session.valid() && len(request.PollChallenge) == 0 && request.RequestExpiresAt.IsZero() {
		return nil
	}
	id, err := work.ParseID(request.EnrollmentID)
	if err != nil || id == (work.ID{}) || len(request.PollChallenge) != sha256.Size || request.RequestExpiresAt.IsZero() {
		return errNodeState
	}
	s.request, s.expires = request.EnrollmentID, request.RequestExpiresAt
	s.fingerprint = work.Digest(sha256.Sum256(request.CSR)).String()
	return nil
}

func (s *nodeState) inspectCertificate(root *x509.Certificate, key ed25519.PrivateKey, chain []byte) error {
	identity, err := config.ReadPrivate(s.session.Identity)
	if err != nil {
		return errNodeState
	}
	defer clear(identity)
	pair, err := tls.X509KeyPair(chain, identity)
	if err != nil || pair.Leaf == nil {
		return errNodeState
	}
	s.expires = pair.Leaf.NotAfter
	// An expired but otherwise valid identity must go through the ordinary
	// return flow. Never spend another enrollment token to replace it.
	at := time.Now()
	if !at.Before(s.expires) {
		at = s.expires.Add(-time.Nanosecond)
	}
	uri := s.session.nodeURI(s.session.AgentID, s.generation)
	_, err = validateIssuedCertificateAt(root.Raw, key.Public().(ed25519.PublicKey), uri, pair.Certificate, s.expires, at)
	return err
}
