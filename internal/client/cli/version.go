package cli

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"slices"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

type buildDescription struct {
	Version   string `json:"version"`
	Revision  string `json:"revision"`
	GoVersion string `json:"goVersion"`
	Platform  string `json:"platform"`
}

func (s *session) addVersion(root *cobra.Command) {
	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: s.t("help.version"),
		Args:  noArgs,
		RunE: func(*cobra.Command, []string) error {
			if err := s.setOutput(""); err != nil {
				return err
			}
			build := s.build()
			switch s.output {
			case "json", "yaml":
				return s.writeValue(build, protector{s.Getenv("CODENAME_TOKEN")})
			case "ndjson":
				return issue(errcode.CLI001, "invalid", "--output")
			}
			if _, err := fmt.Fprintf(s.Stdout, "codename %s (%s, %s, %s)\n", build.Version, build.Revision, build.GoVersion, build.Platform); err != nil {
				return issue(errcode.PLATFORM001, "response", "")
			}
			return nil
		},
	})
}

// build describes this binary from the linker-provided version, falling back
// to the module build info. It never touches the network.
func (s *session) build() buildDescription {
	read := s.ReadBuildInfo
	if read == nil {
		read = debug.ReadBuildInfo
	}
	build := buildDescription{Version: "devel", Revision: "unknown", GoVersion: runtime.Version(), Platform: runtime.GOOS + "/" + runtime.GOARCH}
	info, ok := read()
	if ok {
		build.GoVersion = info.GoVersion
		if info.Main.Version != "" && info.Main.Version != "(devel)" {
			build.Version = info.Main.Version
		}
		build.Revision = revision(info.Settings)
	}
	if s.Version != "" && s.Version != "dev" {
		build.Version = s.Version
	}
	return build
}

func revision(settings []debug.BuildSetting) string {
	var commit string
	dirty := false
	for _, setting := range settings {
		switch setting.Key {
		case "vcs.revision":
			commit = setting.Value
		case "vcs.modified":
			dirty = setting.Value == "true"
		}
	}
	if commit == "" {
		return "unknown"
	}
	commit = commit[:min(len(commit), 12)]
	if dirty {
		commit += "-dirty"
	}
	return commit
}

func (s *session) addCompletion(root *cobra.Command) {
	shells := []string{"bash", "zsh", "fish", "powershell"}
	completion := &cobra.Command{
		Use:       "completion",
		Short:     s.t("help.completion"),
		ValidArgs: shells,
		Example:   "  source <(" + root.Name() + " completion bash)  # bash\n  " + root.Name() + " completion fish > ~/.config/fish/completions/" + root.Name() + ".fish",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 || !slices.Contains(shells, args[0]) {
				return issue(errcode.CLI001, "arguments", "")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			var err error
			switch args[0] {
			case "bash":
				err = root.GenBashCompletionV2(out, true)
			case "zsh":
				err = root.GenZshCompletion(out)
			case "fish":
				err = root.GenFishCompletion(out, true)
			default:
				err = root.GenPowerShellCompletionWithDesc(out)
			}
			if err != nil {
				return issue(errcode.PLATFORM001, "response", "")
			}
			return nil
		},
	}
	root.AddCommand(completion)
}

// addFlagCompletions registers only locally known enum values; completion
// never reads contexts or credentials and never calls the API.
func addFlagCompletions(root *cobra.Command) {
	for flag, values := range map[string][]string{"output": {"table", "json", "yaml", "ndjson"}, "lang": {"en", "ko"}} {
		_ = root.RegisterFlagCompletionFunc(flag, cobra.FixedCompletions(values, cobra.ShellCompDirectiveNoFileComp))
	}
}
