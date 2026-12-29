package bootstrap

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/codename-dev/codename/internal/agent/secretfiles"
	"github.com/codename-dev/codename/internal/agent/session"
	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/platform/log"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/transport/egress/probe"
	"github.com/codename-dev/codename/internal/transport/egress/uplink"
)

const usage = "usage: codename-agent --gateway https://HOST[:PORT]"

var errUsage = errors.New(usage)

// Run dispatches local commands or starts the gateway-connected agent.
func Run(ctx context.Context, args []string, output io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case connectorTokenCommand:
			if os.Geteuid() == 0 || connectorTokenInput(args[1:], os.Stdin) != nil {
				return 2
			}
			return 0
		case enrollCommand:
			return runEnrollment(ctx, args[1:], os.Stdin, output)
		case "install", "status", "uninstall":
			return runNodeCommand(ctx, args, os.Stdin, output)
		case "backup":
			return runNodeBackup(ctx, args[1:], output)
		case "template-target":
			return runTemplateTarget(ctx, args[1:], output)
		case "upgrade":
			return runAgentUpgrade(ctx, args[1:], output)
		case "runtime-probe":
			if probe.RunRuntime(ctx, args[1:]) != nil {
				return 2
			}
			return 0
		case "docker-entrypoint":
			return runDockerEntrypoint(ctx, args[1:], output)
		case "runtime-uplink":
			if err := uplink.Run(ctx, args[1:]); err != nil {
				_, _ = fmt.Fprintln(output, "workload uplink failed")
				return 2
			}
			return 0
		}
	}
	return runAgent(ctx, args, output)
}

func runDockerEntrypoint(ctx context.Context, args []string, output io.Writer) int {
	program, env, err := secretfiles.PrepareDockerEntrypoint(args)
	code := 2
	if err == nil {
		code, err = execargv.RunContainerWorkload(ctx, program, env)
	}
	if err != nil {
		_, _ = fmt.Fprintln(output, "workload secret initialization failed")
		return 2
	}
	return code
}

func runAgent(ctx context.Context, args []string, output io.Writer) int {
	gateway, err := gatewayConfiguration(args)
	if errors.Is(err, flag.ErrHelp) {
		_, _ = fmt.Fprintln(output, usage)
		_, _ = fmt.Fprintln(output, nodeUsage)
		_, _ = fmt.Fprintln(output, backupUsage)
		_, _ = fmt.Fprintln(output, templateTargetUsage)
		_, _ = fmt.Fprintln(output, enrollUsage)
		return 0
	} else if err != nil {
		_, _ = fmt.Fprintln(output, err)
		return 2
	}

	node, err := lockRunningNode()
	if err != nil {
		_, _ = fmt.Fprintln(output, err)
		return 2
	}
	if node != nil {
		defer func() { _ = node.Close() }()
	}

	runtime, err := openConfiguredRuntime(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(output, err)
		return 2
	}
	defer func() { _ = runtime.Close() }()

	return runtime.startAgent(ctx, gateway, args, output)
}

func (c RuntimeComponents) startAgent(ctx context.Context, gateway string, args []string, output io.Writer) int {
	if c.builder != nil {
		if err := c.runBuilder(ctx, gateway, output); err != nil {
			_, _ = fmt.Fprintln(output, err)
			return 2
		}
		return 0
	}
	if path := os.Getenv(sessionConfigEnv); path != "" {
		if c.preview != nil {
			_, _ = fmt.Fprintln(output, "preview access requires an edge session")
			return 2
		}
		if err := runConfiguredSession(ctx, gateway, path, c.Executor, c.workloadLogs); err != nil {
			_, _ = fmt.Fprintln(output, err)
			return 2
		}
		return 0
	}
	if file := os.Getenv(edgeSessionConfigEnv); file != "" {
		if err := runEdgeSession(ctx, args, file, c); err != nil {
			_, _ = fmt.Fprintln(output, "edge session startup or serving failed")
			return 1
		}
		return 0
	}
	if c.session != nil {
		if err := c.Serve(ctx, gateway); err != nil && ctx.Err() == nil {
			// The reason is a fixed label (session.FailureReason), never the raw error.
			_, _ = fmt.Fprintln(output, "agent session failed: reason="+session.FailureReason(err))
			return 2
		}
		return 0
	}
	if os.Getenv("CODENAME_BOOT_SMOKE") == "1" {
		log.WaitForShutdown(ctx, output, "agent")
		return 0
	}
	_, _ = fmt.Fprintln(output, "agent session configuration is required")
	return 2
}

func gatewayConfiguration(args []string) (string, error) {
	flags := flag.NewFlagSet("codename-agent", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	gateway := flags.String("gateway", "", "outbound gateway origin")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return "", flag.ErrHelp
	} else if err != nil || flags.NArg() != 0 {
		return "", errUsage
	}

	endpoint, err := url.ParseRequestURI(*gateway)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil ||
		(endpoint.Path != "" && endpoint.Path != "/") || endpoint.ForceQuery || endpoint.RawQuery != "" ||
		endpoint.Fragment != "" || strings.HasSuffix(endpoint.Host, ":") || !validPort(endpoint.Port()) {
		return "", errUsage
	}
	return *gateway, nil
}

func validPort(raw string) bool {
	if raw == "" {
		return true
	}
	_, err := validate.Port(raw)
	return err == nil
}
