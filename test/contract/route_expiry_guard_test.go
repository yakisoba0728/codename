package contract_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestEveryRouteGenerationRiseClearsTheServingExpiry guards the D-014 (2026-12-08) rule that a route's recorded
// certificate expiry is NULL from the moment its generation rises until a probe of the new generation reports a
// leaf. Any statement that raises routes.route_generation must also clear certificate_expires_at.
func TestEveryRouteGenerationRiseClearsTheServingExpiry(t *testing.T) {
	rise := regexp.MustCompile(`(?s)UPDATE routes\b[^;` + "`" + `]*?route_generation\s*=\s*(?:\w+\.)?route_generation\s*\+\s*1[^;` + "`" + `]*`)
	var found int
	for _, root := range []string{"../../db/queries", "../../internal/adapters/postgres"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || strings.HasSuffix(path, "_test.go") || !strings.HasSuffix(path, ".sql") && !strings.HasSuffix(path, ".go") {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, statement := range rise.FindAllString(string(data), -1) {
				found++
				if !strings.Contains(statement, "certificate_expires_at=NULL") {
					t.Errorf("%s: a route generation rise keeps the previous certificate expiry:\n%s", path, statement)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if found < 3 {
		t.Fatalf("found %d route generation rises, want the three known statements", found)
	}
}
