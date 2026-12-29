package bootstrap

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"
	"time"

	dockerexec "github.com/codename-dev/codename/internal/adapters/docker"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/workcodec"
)

const templateTargetUsage = "usage: codename-agent template-target --state-dir NODE"

func runTemplateTarget(ctx context.Context, args []string, output io.Writer) int {
	flags := flag.NewFlagSet("template-target", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("state-dir", "", "")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || !nodePath(*dir) {
		_, _ = fmt.Fprintln(output, templateTargetUsage)
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if err := writeTemplateTarget(ctx, *dir, output, dockerexec.ObserveTemplateEngine); err != nil {
		_, _ = fmt.Fprintln(output, work.ErrTemplateTarget)
		return 1
	}
	return 0
}

type templateEngineObserver func(context.Context, string) (work.TemplateEngine, error)

func writeTemplateTarget(ctx context.Context, dir string, out io.Writer, observe templateEngineObserver) error {
	state, err := (nodeCommand{dir: dir}).load()
	if err != nil || state.setup.Role != "workload" || state.phase() != "enrolled" {
		return work.ErrTemplateTarget
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	engine, err := observe(ctx, state.setup.DockerSocket)
	if err != nil || engine.Architecture != runtime.GOARCH || ctx.Err() != nil {
		return work.ErrTemplateTarget
	}
	c := state.session
	compatibility := workcodec.DockerCompatibility()
	report := work.TemplateTargetReport{Observation: work.TemplateTarget{
		Version: 1, Installation: c.InstallationID, Organization: c.OrganizationID, Target: c.TargetID,
		Agent: c.AgentID, Enrollment: state.generation, Trust: c.TrustGeneration, Observed: time.Now().UTC(),
		Expires: state.expires.UTC(), Engine: engine,
		Product: compatibility.Version, Capabilities: compatibility.Capabilities,
	}}
	message, err := report.Observation.SigningInput()
	if err != nil {
		return work.ErrTemplateTarget
	}
	key, err := readEnrollmentIdentity(c.Identity)
	if err != nil {
		return work.ErrTemplateTarget
	}
	defer clear(key)
	report.PublicKey = key.Public().(ed25519.PublicKey)
	report.Signature = ed25519.Sign(key, message)
	return json.NewEncoder(out).Encode(report)
}
