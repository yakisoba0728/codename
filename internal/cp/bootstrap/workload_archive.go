package bootstrap

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/codename-dev/codename/internal/adapters/backup"
	"github.com/codename-dev/codename/internal/transport/egress"
)

const workloadArchiveUsage = `usage: codename-server workload-archive inspect --directory STORE --credential-file S3_JSON --verification-key-file SIGNING_PUB
       codename-server workload-archive upload|verify|download --directory STORE --credential-file S3_JSON --verification-key-file SIGNING_PUB --id ARCHIVE [--max-bytes N] [--destination-digest SHA256]
Inspect checks only the local destination configuration. For upload, --id - reads one successful codename-agent backup create result from stdin.`

func runWorkloadArchive(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cmd, err := parseWorkloadArchive(args, os.Stdin)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, workloadArchiveUsage)
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if cmd.Action == "inspect" {
		destination, err := cmd.Destination()
		if err != nil {
			_, _ = fmt.Fprintln(stderr, workloadTransferFailure(err))
			return 1
		}
		if json.NewEncoder(stdout).Encode(map[string]any{"destination": destination, "destinationDigest": destination.Digest()}) != nil {
			return 1
		}
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Hour)
	defer cancel()
	size, err := cmd.Run(ctx, egress.New())
	if err != nil {
		_, _ = fmt.Fprintln(stderr, workloadTransferFailure(err))
		return 1
	}
	result := map[string]any{"id": cmd.ID, "bytes": size, "action": cmd.Action, "status": "ciphertext-verified"}
	if cmd.DestinationDigest != "" {
		result["destinationDigest"] = cmd.DestinationDigest
	}
	if json.NewEncoder(stdout).Encode(result) != nil {
		return 1
	}
	return 0
}

func parseWorkloadArchive(args []string, stdin io.Reader) (backup.WorkloadTransfer, error) {
	var c backup.WorkloadTransfer
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return c, flag.ErrHelp
	}
	c.Action = args[0]
	switch c.Action {
	case "upload", "verify", "download", "inspect":
	default:
		return c, errUsage
	}
	f := flag.NewFlagSet(c.Action, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	if c.Action != "inspect" {
		f.StringVar(&c.ID, "id", "", "")
		f.StringVar(&c.DestinationDigest, "destination-digest", "", "")
	}
	f.StringVar(&c.Directory, "directory", "", "")
	f.StringVar(&c.CredentialFile, "credential-file", "", "")
	f.StringVar(&c.VerificationKeyFile, "verification-key-file", "", "")
	f.Int64Var(&c.MaxBytes, "max-bytes", 32<<30, "")
	if err := f.Parse(args[1:]); err != nil {
		return c, err
	}
	if f.NArg() != 0 || c.Action != "inspect" && c.ID == "" || c.CredentialFile == "" || c.VerificationKeyFile == "" || c.Directory == "" || c.MaxBytes < 1 || c.MaxBytes > 1<<40 {
		return c, errUsage
	}
	if c.ID == "-" {
		if c.Action != "upload" {
			return c, errUsage
		}
		id, err := capturedArchiveID(stdin)
		if err != nil {
			return c, err
		}
		c.ID = id
	}
	return c, nil
}

// Only the archive selector comes from the capture process. The signed
// receipt and the operator's configuration determine scope and size.
func capturedArchiveID(input io.Reader) (string, error) {
	var result struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	raw, err := io.ReadAll(io.LimitReader(input, 4097))
	if err != nil || len(raw) > 4096 || jsonv2.Unmarshal(raw, &result) != nil || len(result.ID) != 64 ||
		result.Status != "created" && result.Status != "already-captured" {
		return "", errUsage
	}
	return result.ID, nil
}

func workloadTransferFailure(err error) string {
	switch {
	case errors.Is(err, backup.ErrTransferConfig):
		return backup.ErrTransferConfig.Error()
	case errors.Is(err, backup.ErrObjectConflict):
		return "storage object differs, no overwrite allowed"
	case errors.Is(err, backup.ErrArchiveSize):
		return backup.ErrArchiveSize.Error()
	case errors.Is(err, backup.ErrIntegrity), errors.Is(err, backup.ErrManifest):
		return "workload archive signature, scope or ciphertext did not match"
	case errors.Is(err, backup.ErrObjectMissing):
		return "remote workload archive is incomplete or missing"
	default:
		return "workload ciphertext transfer failed, check storage and retry the same archive ID"
	}
}
