package bootstrap

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/codename-dev/codename/internal/client/rest"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/redact"
	"github.com/codename-dev/codename/internal/platform/validate"
)

type diagnosticOptions struct {
	configRoot, stateDir, kitFile, format, file string
	minFree                                     uint64
	related                                     diagnosticReferences
}

// Only explicitly supplied UUIDs and a registered error code can identify
// an incident. Do not infer resource identifiers from the active context.
type diagnosticReferences struct {
	Operation string `json:"operationId,omitempty"`
	Release   string `json:"releaseId,omitempty"`
	Server    string `json:"serverId,omitempty"`
	Code      string `json:"errorCode,omitempty"`
}

// Keep the export schema separate from the inputs and the underlying errors.
type diagnosticReport struct {
	Kind    string                `json:"kind"`
	Version string                `json:"version"`
	OS      string                `json:"os"`
	Arch    string                `json:"arch"`
	Failed  int                   `json:"failed"`
	Checks  []diagnosticCheck     `json:"checks"`
	Related *diagnosticReferences `json:"related,omitempty"`
}

type diagnosticCheck struct {
	ID        string  `json:"id"`
	Status    string  `json:"status"`
	Action    string  `json:"nextAction,omitempty"`
	Available *uint64 `json:"availableBytes,omitempty"`
	Required  uint64  `json:"requiredBytes,omitempty"`
}

func (o Options) diagnostics(ctx context.Context, store *contextStore, args []string) int {
	bundle := args[0] == "support-bundle"
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		o.diagnosticHelp(args[0], bundle)
		return 0
	}
	flags, ok := o.parseDiagnostics(args, bundle)
	if !ok {
		return o.fail(2, "diagnostic.args")
	}
	report := o.localChecks(ctx, store, flags)
	if bundle {
		report.Kind = "SupportBundle"
		if flags.related != (diagnosticReferences{}) {
			report.Related = &flags.related
		}
	}
	if err := report.write(o.Stdout, flags); err != nil {
		return o.fail(1, "diagnostic.output")
	}
	if !bundle && report.Failed != 0 {
		return 1
	}
	return 0
}

func (o Options) diagnosticHelp(command string, bundle bool) {
	output := "[-o table|json]"
	if bundle {
		output = "[--operation-id UUID] [--release-id UUID] [--server-id UUID] [--error-code CODE] [--file PATH]"
	}
	_, _ = fmt.Fprintln(o.Stdout, "codename", command, "[--config-root DIR] [--state-dir DIR [--min-free-bytes N]] [--recovery-kit-file PATH]", output)
	_, _ = fmt.Fprintln(o.Stdout, o.text("diagnostic.local"))
	if bundle {
		_, _ = fmt.Fprintln(o.Stdout, o.text("diagnostic.bundle"))
	}
}

func (o Options) parseDiagnostics(args []string, bundle bool) (diagnosticOptions, bool) {
	var opt diagnosticOptions
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&opt.configRoot, "config-root", "", "")
	f.StringVar(&opt.stateDir, "state-dir", "", "")
	f.StringVar(&opt.kitFile, "recovery-kit-file", "", "")
	f.Uint64Var(&opt.minFree, "min-free-bytes", 0, "")
	if bundle {
		opt.format = "json"
		f.StringVar(&opt.file, "file", "", "")
		f.StringVar(&opt.related.Operation, "operation-id", "", "")
		f.StringVar(&opt.related.Release, "release-id", "", "")
		f.StringVar(&opt.related.Server, "server-id", "", "")
		f.StringVar(&opt.related.Code, "error-code", "", "")
	} else {
		format := o.Getenv("CODENAME_OUTPUT")
		f.StringVar(&opt.format, "output", format, "")
		f.StringVar(&opt.format, "o", format, "")
	}
	if f.Parse(args[1:]) != nil || f.NArg() != 0 {
		return opt, false
	}
	valid := opt.format == "" || opt.format == "table" || opt.format == "json"
	f.Visit(func(option *flag.Flag) {
		switch option.Name {
		case "config-root", "state-dir", "recovery-kit-file", "file":
			path := option.Value.String()
			valid = valid && filepath.IsAbs(path) && filepath.Clean(path) == path
		case "min-free-bytes":
			valid = valid && opt.stateDir != ""
		case "operation-id", "release-id", "server-id":
			valid = valid && validate.UUID(option.Value.String()) == nil
		case "error-code":
			_, known := errcode.Lookup(errcode.Code(opt.related.Code))
			valid = valid && known
		}
	})
	return opt, valid
}

var publicBuild = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(-(alpha|beta|rc)(\.[0-9]+)?)?$`)

func diagnosticVersion(version string) string {
	if version == "" || version == "dev" {
		return "dev"
	}
	if len(version) > 64 || !publicBuild.MatchString(version) {
		return "custom"
	}
	return redact.New().Text(version, 64)
}

func (o Options) localChecks(ctx context.Context, store *contextStore, opts diagnosticOptions) diagnosticReport {
	report := diagnosticReport{Kind: "LocalDiagnostics", Version: diagnosticVersion(o.Version), OS: runtime.GOOS, Arch: runtime.GOARCH}
	o.managementChecks(ctx, store, &report)
	o.roleChecks(&report, opts.configRoot)
	report.space(opts, o.text("diagnostic.space"))
	report.add("recovery.kitMetadata", opts.kitFile != "", kitMetadata(opts.kitFile), o.text("diagnostic.kit"))
	return report
}

func (o Options) managementChecks(ctx context.Context, store *contextStore, report *diagnosticReport) {
	saved, err := selectContext(ctx, store, o.Getenv)
	report.add("context", true, err == nil, o.text("diagnostic.context"))
	if err != nil {
		report.add("management.origin", false, false, "")
		report.add("management.ca", false, false, "")
		return
	}
	server := o.Getenv("CODENAME_SERVER")
	if server == "" {
		server = saved.Server
	}
	origin, originErr := rest.Origin(server)
	org := o.Getenv("CODENAME_ORG")
	sameOrg := org == "" || validate.UUID(org) == nil && (saved.Organization == "" || saved.Organization == org)
	validOrigin := originErr == nil && strings.HasPrefix(origin, "https://") &&
		(saved.Server == "" || saved.Server == origin)
	hasCA := store.selected.CAFile != "" || o.Getenv("CODENAME_CA_FILE") != ""
	action := o.text("diagnostic.origin")
	if server == "" {
		action = o.text("diagnostic.missing-server")
	} else if validOrigin && !sameOrg {
		action = o.text("diagnostic.org")
	}
	report.add("management.origin", server != "" || org != "" || hasCA, validOrigin && sameOrg, action)
	if !validOrigin || !sameOrg || !hasCA {
		report.add("management.ca", false, false, "")
		return
	}
	valid, action := o.checkDiagnosticCA(store, origin)
	report.add("management.ca", true, valid, action)
}

func (o Options) checkDiagnosticCA(store *contextStore, origin string) (bool, string) {
	if store.selected.CAFile == "" && o.Getenv("CODENAME_SERVER") == "" {
		return false, o.text("diagnostic.missing-server")
	}
	data, err := store.ca(origin, o.Getenv)
	if err != nil {
		return false, o.text("diagnostic.ca-file")
	}
	if !x509.NewCertPool().AppendCertsFromPEM(data) {
		return false, o.text("diagnostic.ca")
	}
	return true, ""
}

func (r *diagnosticReport) add(id string, requested, valid bool, action string) {
	check := diagnosticCheck{ID: id, Status: "pass"}
	switch {
	case !requested:
		check.Status = "skipped"
	case !valid:
		check.Status, check.Action = "fail", action
		r.Failed++
	}
	r.Checks = append(r.Checks, check)
}

func (o Options) roleChecks(r *diagnosticReport, dir string) {
	if dir == "" {
		r.add("installation.roles", false, false, "")
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		r.add("installation.roles", true, false, o.text("diagnostic.config-root"))
		return
	}
	defer func() { _ = root.Close() }()
	for _, role := range []string{"api", "gateway", "signer", "worker"} {
		file := "server.json"
		if role == "api" {
			file = "environment"
		}
		info, err := root.Lstat(filepath.Join(role, file))
		valid, action := o.checkRoleFile(role, info, err)
		r.add("installation."+role, true, valid, action)
	}
}

func (o Options) checkRoleFile(role string, info os.FileInfo, err error) (bool, string) {
	// config.ReadPrivate bounds server.json. The API uses a systemd environment file.
	const maxRoleJSONBytes = 64 << 10
	switch {
	case errors.Is(err, os.ErrNotExist):
		return false, o.text("diagnostic.role-missing")
	case err != nil:
		return false, o.text("diagnostic.role-access")
	case !info.Mode().IsRegular():
		return false, o.text("diagnostic.role-type")
	case info.Mode() != 0o400 && info.Mode() != 0o600:
		return false, o.text("diagnostic.role-mode")
	case info.Size() == 0:
		return false, o.text("diagnostic.role-empty")
	case role != "api" && info.Size() > maxRoleJSONBytes:
		return false, o.text("diagnostic.role-size")
	default:
		return true, ""
	}
}

func kitMetadata(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode() == 0o400 && info.Size() > 0 && validate.OwnedByRoot(info) && validate.SingleLink(info)
}

func (r *diagnosticReport) space(opts diagnosticOptions, action string) {
	if opts.stateDir == "" {
		r.add("storage", false, false, "")
		return
	}
	free, ok := availableDiskBytes(opts.stateDir)
	r.add("storage", true, ok && free > 0 && free >= opts.minFree, action)
	check := &r.Checks[len(r.Checks)-1]
	check.Required = opts.minFree
	if ok {
		check.Available = &free
	}
}

func (r diagnosticReport) write(out io.Writer, opts diagnosticOptions) error {
	if opts.format != "json" {
		return r.table(out)
	}
	if opts.file == "" {
		return json.NewEncoder(out).Encode(r)
	}
	file, err := os.OpenFile(opts.file, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if !validate.AllowsFile(file, validate.PrivateFile) {
		_ = file.Close()
		_ = os.Remove(opts.file)
		return os.ErrPermission
	}
	if err := errors.Join(json.NewEncoder(file).Encode(r), file.Close()); err != nil {
		_ = os.Remove(opts.file)
		return err
	}
	return nil
}

func (r diagnosticReport) table(out io.Writer) error {
	var lines strings.Builder
	fmt.Fprintf(&lines, "codename %s  %s/%s\n", r.Version, r.OS, r.Arch)
	for _, c := range r.Checks {
		fmt.Fprintf(&lines, "%-8s %s", c.Status, c.ID)
		if c.Available != nil {
			fmt.Fprintf(&lines, "  availableBytes=%d  requiredBytes=%d", *c.Available, c.Required)
		}
		if c.Action != "" {
			fmt.Fprintf(&lines, "  %s", c.Action)
		}
		lines.WriteByte('\n')
	}
	_, err := io.WriteString(out, lines.String())
	return err
}
