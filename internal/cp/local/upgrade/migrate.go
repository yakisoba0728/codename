//go:build linux

package upgrade

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/codename-dev/codename/internal/platform/execargv"
	"github.com/codename-dev/codename/internal/ports"
)

// ErrMigrationDSN reports a migrator DSN that goose cannot receive unchanged.
var ErrMigrationDSN = errors.New(`the migrator DSN must be a postgres URL without spaces, quotes, '#', '$' or '\'`)

// GooseDSN returns the migrator URL that goose reads from a dotenv file. The
// role goes into the startup options and the migration lock wait bound into
// the startup parameters, replacing any that the DSN names. Characters that
// dotenv interprets are refused instead of escaped.
func GooseDSN(dsn, role string) (string, error) {
	parsed, err := url.Parse(dsn)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") || strings.ContainsAny(dsn, " \t\r\n'\"`#$\\") {
		return "", ErrMigrationDSN
	}
	// URL.Query silently drops malformed fields. Do not run migrations
	// against a connection with different options from the supplied DSN.
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return "", ErrMigrationDSN
	}
	query.Set("options", "-crole="+role)
	query.Set("lock_timeout", ports.MigrationLockTimeout)
	base, _, _ := strings.Cut(dsn, "?")
	return base + "?" + query.Encode(), nil
}

// ApplyMigrations applies the migrations in files with the pinned goose tool,
// which the binary does not link (12 §11). The DSN from GooseDSN reaches
// goose through a private env file instead of its argv.
func ApplyMigrations(ctx context.Context, goose, dsn string, files fs.FS) error {
	dir, err := os.MkdirTemp("", "codename-expand-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	sql, env := filepath.Join(dir, "sql"), filepath.Join(dir, "goose.env")
	if err := os.CopyFS(sql, files); err != nil {
		return err
	}
	if err := os.WriteFile(env, []byte("GOOSE_DRIVER=postgres\nGOOSE_DBSTRING="+dsn+"\n"), 0o600); err != nil {
		return err
	}
	args := []string{"-env", env, "-dir", sql, "-table", "codename_migrations.goose_db_version", "up"}
	program, err := execargv.Approve(execargv.Policy{
		Path: goose, Directory: dir, Timeout: ExpandTimeout, MaxOutput: 1 << 20,
		AllowArgs: func(v []string) bool { return slices.Equal(v, args) },
	})
	if err != nil {
		return err
	}
	result, err := program.RunWithOutput(ctx, nil, args...)
	defer clear(result.Stdout)
	defer clear(result.Stderr)
	if err == nil {
		return nil
	}
	return gooseFailure(err, result.Stderr)
}

var (
	gooseStep    = regexp.MustCompile(`ERROR ([0-9]{4})_[a-z0-9_]+\.sql: failed to run SQL migration:`)
	gooseState   = regexp.MustCompile(`\(SQLSTATE (55P03|55000|23502|23503|23505|23514|57014)\)\s*$`)
	expandReport = regexp.MustCompile(`^goose migration=([0-9]{4}|unknown) exit=([1-9][0-9]{0,2}|unknown) reason=([0-9A-Za-z-]+) `)
)

type migrationFailure struct {
	version, status, reason string
	cause                   error
}

func (e migrationFailure) Unwrap() error { return e.cause }

func (e migrationFailure) Error() string {
	return fmt.Sprintf("goose migration=%s exit=%s reason=%s %s", e.version, e.status, e.reason, migrationAdvice(e.reason))
}

func migrationAdvice(reason string) string {
	switch reason {
	case "55P03":
		return "잠금을 보유한 작업이 끝난 뒤 이관을 다시 실행하세요."
	case "55000":
		return "이관 대상 객체와 색인의 유효 상태를 확인한 뒤 다시 실행하세요."
	case "23502", "23503", "23505", "23514":
		return "데이터 제약 위반을 해결한 뒤 다시 실행하세요."
	case "57014", "deadline", "cancelled":
		return "중단된 DB 작업의 종료와 이관 이력을 확인하세요."
	case "unknown":
		return "이관 이력과 DB 로그를 확인하세요."
	default:
		return ""
	}
}

func gooseFailure(err error, stderr []byte) error {
	failure := migrationFailure{"unknown", execargv.ExitStatus(err), "unknown", err}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		failure.reason = "deadline"
	case errors.Is(err, context.Canceled):
		failure.reason = "cancelled"
	default:
		if step := gooseStep.FindSubmatch(stderr); step != nil {
			failure.version = string(step[1])
			if state := gooseState.FindSubmatch(stderr); state != nil {
				failure.reason = string(state[1])
			}
		}
	}
	return failure
}

// Only accept a complete, canonical report for the expected candidate.
// Rebuild it from the fixed vocabulary instead of forwarding any output.
func candidateFailure(err error, version string, stderr []byte) error {
	if execargv.ExitStatus(err) != "1" || len(stderr) > 512 {
		return err
	}
	line, ok := strings.CutPrefix(string(stderr), "upgrade expand "+version+": ")
	if !ok {
		return err
	}
	m := expandReport.FindStringSubmatch(line)
	if m == nil || migrationAdvice(m[3]) == "" {
		return err
	}
	failure := migrationFailure{m[1], m[2], m[3], err}
	if line != failure.Error()+"\n" {
		return err
	}
	return failure
}
