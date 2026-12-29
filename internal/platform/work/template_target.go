package work

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"
)

// Only the reviewed rootless image needs the data mount itself to be
// initialized for the runtime UID. A mirror must preserve the image index.
const (
	UptimeKumaIndex = "26b0f4875aba3fb320be37e797bf1f510c79354bf14e722d15146cb7fdf4de50"
	UptimeKumaMount = "/app/data"
)

// TemplateTarget is a short-lived observation from an enrolled workload
// agent. It contains no credentials, engine labels, paths or operator input.
type TemplateTarget struct {
	Version      int            `json:"version"`
	Organization ID             `json:"organizationId"`
	Installation ID             `json:"installationId"`
	Target       ID             `json:"targetId"`
	Agent        ID             `json:"agentId"`
	Enrollment   uint64         `json:"enrollmentGeneration"`
	Trust        uint64         `json:"trustGeneration"`
	Observed     time.Time      `json:"observedAt"`
	Expires      time.Time      `json:"certificateExpiresAt"`
	Product      string         `json:"workloadVersion"`
	Capabilities []string       `json:"capabilities"`
	Engine       TemplateEngine `json:"docker"`
}

type TemplateEngine struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	CPUs         int    `json:"cpus"`
	MemoryBytes  int64  `json:"memoryBytes"`
}

type TemplateTargetReport struct {
	Observation TemplateTarget `json:"observation"`
	PublicKey   []byte         `json:"publicKey"`
	Signature   []byte         `json:"signature"`
}

const TemplateTargetLifetime = 15 * time.Minute

var ErrTemplateTarget = errors.New("check the enrolled workload node and obtain a fresh template target report")

func (t TemplateTarget) SigningInput() ([]byte, error) {
	engine := t.Engine
	if t.Version != 1 || t.Organization == (ID{}) || t.Installation == (ID{}) || t.Target == (ID{}) ||
		t.Agent == (ID{}) || t.Enrollment == 0 || t.Trust == 0 || t.Observed.IsZero() || !t.Expires.After(t.Observed) ||
		t.Product == "" || len(t.Capabilities) == 0 || len(t.Capabilities) > 64 ||
		engine.OS != "linux" || (engine.Architecture != "amd64" && engine.Architecture != "arm64") ||
		engine.CPUs < 1 || engine.MemoryBytes < 1 {
		return nil, ErrTemplateTarget
	}
	body, err := json.Marshal(t)
	if err != nil {
		return nil, ErrTemplateTarget
	}
	return append([]byte("codename/template-target/v1\x00"), body...), nil
}

// Verify checks the signed statement, not its authority. The caller must
// match the returned fingerprint and generation to the live API agent.
func (r TemplateTargetReport) Verify(now time.Time) (string, error) {
	t := r.Observation
	input, err := t.SigningInput()
	if err != nil || len(r.PublicKey) != ed25519.PublicKeySize || !ed25519.Verify(r.PublicKey, input, r.Signature) ||
		t.Observed.After(now.Add(30*time.Second)) || !now.Before(t.Observed.Add(TemplateTargetLifetime)) || !now.Before(t.Expires) {
		return "", ErrTemplateTarget
	}
	return "sha256:" + Digest(sha256.Sum256(r.PublicKey)).String(), nil
}
