package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/spf13/cobra"
)

func TestSecretFileRejectsTrailingSeparator(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keys")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{}
	cmd.Flags().String("secret", dir+string(os.PathSeparator), "")
	if output, err := newSecretOutput(cmd, "secret"); err == nil {
		output.close()
		t.Error("directory path was accepted for secret output")
	}
	if err := os.WriteFile(filepath.Join(dir, "keys"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := privateInput(cmd, "secret", 64); err == nil {
		t.Error("directory path selected a same-named secret file inside it")
	}
}

func TestNodeConfigRollsBackOnTokenWriteFailure(t *testing.T) {
	dir := t.TempDir()
	create := func(name string) *secretOutput {
		t.Helper()
		cmd := &cobra.Command{}
		cmd.Flags().String(name, filepath.Join(dir, name), "")
		file, err := newSecretOutput(cmd, name)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	output := tokenOutput{credential: create("token"), config: create("node.json")}
	if err := output.credential.file.Close(); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(10, 0)
	issued := client.TokenIssued{
		Metadata:      client.TokenMetadata{Kind: client.TokenMetadataKindEnrollment, ExpiresAt: now.Add(time.Minute)},
		CaFingerprint: new("sha256:" + strings.Repeat("1", 64)), EnrollmentURL: new("https://[::1]:7444"),
		Token: "cdn_et_" + strings.Repeat("A", 43),
	}
	config := &nodeInstallConfig{}
	err := output.write(issued, config, protector{issued.Token}, func() time.Time { return now })
	info, statErr := os.Lstat(filepath.Join(dir, "node.json"))
	output.close()
	if err == nil || statErr != nil || info.Size() == 0 || config.Gateway != "https://[::1]:7443" {
		t.Fatal("failed to exercise partial output after staging the installation configuration")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("failed write left a partial enrollment result")
	}
}

func TestSecretOutputPreservesReplacedFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "config")
	cmd := &cobra.Command{}
	cmd.Flags().String("config", file, "")
	output, err := newSecretOutput(cmd, "config")
	if err != nil {
		t.Fatal(err)
	}
	if err := output.stage("initial"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(file, filepath.Join(dir, "original")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	output.close()
	if body, err := os.ReadFile(file); err != nil || string(body) != "keep" {
		t.Fatal("cleanup removed a replacement file")
	}
}
