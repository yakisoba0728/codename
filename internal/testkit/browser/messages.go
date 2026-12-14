//go:build integration

package browser

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Messages is the web UI's message catalog for one locale, read from the source the shipped bundle is built from
// (web/src/i18n; CI keeps the embedded bundle equal to a build of that source). Tests find elements by the accessible
// names these messages give them, so a change of wording does not break them.
type Messages map[string]string

var messageLine = regexp.MustCompile(`^\s*"([A-Za-z0-9_.-]+)":\s*("(?:[^"\\]|\\.)*")\s*,?\s*$`)

// LoadMessages reads the catalog of locale ("ko" or "en") from the repository at root.
func LoadMessages(t testing.TB, root, locale string) Messages {
	t.Helper()
	dir := filepath.Join(root, "web", "src", "i18n")
	files, err := filepath.Glob(filepath.Join(dir, "screens", "*.ts"))
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, filepath.Join(dir, "messages.ts"))
	messages := Messages{}
	for _, file := range files {
		if err := readCatalog(file, locale, messages); err != nil {
			t.Fatalf("message catalog %s: %v", file, err)
		}
	}
	if len(messages) == 0 {
		t.Fatalf("no %s messages under %s", locale, dir)
	}
	return messages
}

// readCatalog reads the "key": "text" lines of the locale's object literals (`const ko = {`, `const baseEn: … = {`).
func readCatalog(file, locale string, into Messages) error {
	f, err := os.Open(file) // #nosec G304 -- A fixed file of this repository.
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	inside := false
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "const ") && strings.HasSuffix(line, "{") {
			name := strings.ToLower(strings.Fields(line)[1])
			name = strings.TrimSuffix(strings.TrimPrefix(name, "base"), ":")
			inside = name == locale
			continue
		}
		if strings.HasPrefix(line, "}") {
			inside = false
			continue
		}
		if !inside {
			continue
		}
		if match := messageLine.FindStringSubmatch(line); match != nil {
			// A message the Go unquoting cannot read (a JavaScript-only escape) is one no test looks up.
			if text, err := strconv.Unquote(match[2]); err == nil {
				into[match[1]] = text
			}
		}
	}
	return scanner.Err()
}

// Get returns the message of key, failing the test for an unknown key.
func (m Messages) Get(t testing.TB, key string) string {
	t.Helper()
	text, ok := m[key]
	if !ok {
		t.Fatalf("no message %q in the web UI catalog", key)
	}
	return text
}

// RepositoryRoot finds the module root above the working directory.
func RepositoryRoot(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the working directory")
		}
		dir = parent
	}
}
