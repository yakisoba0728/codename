//go:build integration

package execargv

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// StartFixtureBrowser starts the headless browser of the web UI browser tests (ruling web-ui-v02 R-6 5 to 7). The
// browser speaks the DevTools protocol over two pipes (--remote-debugging-pipe), reading commands from descriptor 3
// and writing replies to descriptor 4, so it opens no debugging port. path is the browser's native executable, which
// the policy checks like any other; profile is the run's empty profile directory, also its home and working directory.
func StartFixtureBrowser(ctx context.Context, path, profile string, args []string, commands, replies *os.File,
	output io.Writer) (*os.Process, func() error, error) {
	if !filepath.IsAbs(profile) || commands == nil || replies == nil ||
		!slices.Contains(args, "--remote-debugging-pipe") || !slices.Contains(args, "--user-data-dir="+profile) {
		return nil, nil, ErrPolicy
	}
	if !validArgs(args) {
		return nil, nil, ErrArgs
	}
	executable, err := Approve(Policy{
		Path: path, Directory: profile, Timeout: time.Hour, MaxOutput: 16 << 20,
		AllowArgs: func(candidate []string) bool { return slices.Equal(candidate, args) },
	})
	if err != nil {
		return nil, nil, err
	}
	if err := executable.checkUnchanged(); err != nil {
		return nil, nil, err
	}
	command := executable.command(ctx, args)
	command.Dir = executable.policy.Directory
	command.Env = []string{"HOME=" + profile, "TMPDIR=" + profile, "LANG=en_US.UTF-8", "TZ=UTC"}
	command.ExtraFiles = []*os.File{commands, replies}
	command.Stdout, command.Stderr = output, output
	command.WaitDelay = 2 * time.Second
	configureCancel(command)
	if err := command.Start(); err != nil {
		return nil, nil, failure{err}
	}
	return command.Process, command.Wait, nil
}
