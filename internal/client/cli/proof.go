package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

func stepUpFromFile(cmd *cobra.Command) (string, error) {
	proof, err := privateInput(cmd, "step-up-file", 45)
	if err != nil {
		return "", err
	}
	if !stepUpPattern.MatchString(proof) {
		return "", issue(errcode.CLI001, "invalid", "--step-up-file")
	}
	return proof, nil
}

func privateInput(cmd *cobra.Command, flag string, limit int64) (string, error) {
	path, _ := cmd.Flags().GetString(flag)
	if path == "" {
		return "", issue(errcode.CLI001, "required", "--"+flag)
	}
	invalid := issue(errcode.CLI001, "invalid", "--"+flag)
	if os.IsPathSeparator(path[len(path)-1]) {
		return "", invalid
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return "", invalid
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(path)
	file, opened, err := validate.OpenRegular(root, name)
	if err != nil {
		return "", invalid
	}
	if !validate.AllowsFile(file, validate.PrivateFile) {
		_ = file.Close()
		return "", invalid
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	defer clear(data)
	if file.Close() != nil {
		return "", invalid
	}
	value := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if err != nil || int64(len(data)) > limit {
		return "", invalid
	}
	if flag == "step-up-file" && stepUpPattern.MatchString(value) {
		current, statErr := root.Lstat(name)
		if statErr != nil || !os.SameFile(opened, current) || root.Remove(name) != nil {
			return "", invalid
		}
	}
	return value, nil
}

type secretOutput struct {
	file     *os.File
	root     *os.Root
	name     string
	written  bool
	identity os.FileInfo
}

func newSecretOutput(cmd *cobra.Command, flag string) (*secretOutput, error) {
	path, _ := cmd.Flags().GetString(flag)
	if path == "" {
		return nil, issue(errcode.CLI001, "required", "--"+flag)
	}
	if os.IsPathSeparator(path[len(path)-1]) {
		return nil, issue(errcode.CLI001, "invalid", "--"+flag)
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, issue(errcode.CLI001, "invalid", "--"+flag)
	}
	name := filepath.Base(path)
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		_ = root.Close()
		return nil, issue(errcode.CLI001, "invalid", "--"+flag)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		_ = root.Close()
		return nil, issue(errcode.PLATFORM001, "credential-output", "")
	}
	output := &secretOutput{file: file, root: root, name: name, identity: info}
	if !validate.AllowsFile(file, validate.PrivateFile) {
		output.close()
		return nil, invalidOption(flag)
	}
	return output, nil
}

func (output *secretOutput) write(value string) error {
	if err := output.stage(value); err != nil {
		return err
	}
	output.written = true
	return nil
}

func (output *secretOutput) stage(value string) error {
	if _, err := io.WriteString(output.file, value+"\n"); err != nil {
		return issue(errcode.PLATFORM001, "credential-output", "")
	}
	return output.seal()
}

func (output *secretOutput) seal() error {
	if err := output.file.Sync(); err != nil {
		return issue(errcode.PLATFORM001, "credential-output", "")
	}
	if err := output.file.Close(); err != nil {
		return issue(errcode.PLATFORM001, "credential-output", "")
	}
	if !output.ownsFile() {
		return issue(errcode.PLATFORM001, "credential-output", "")
	}
	return nil
}

func (output *secretOutput) ownsFile() bool {
	info, err := output.root.Lstat(output.name)
	return err == nil && os.SameFile(output.identity, info)
}

func (output *secretOutput) close() {
	defer func() { _ = output.root.Close() }()
	if !output.written {
		_ = output.file.Close()
		if output.ownsFile() {
			_ = output.root.Remove(output.name)
		}
	}
}
