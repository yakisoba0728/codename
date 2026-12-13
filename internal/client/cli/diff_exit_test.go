package cli

import (
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

func TestSpecDiffRejectsMissingComparison(t *testing.T) {
	cmd := &cobra.Command{}
	cmd.Flags().Bool("exit-code", true, "")
	for _, data := range []string{`{}`, `null`, `{"baseGenerations":{},"diff":null}`, `{"diff":[]}`, `{"diff":"invalid"}`} {
		err := diffExit(cmd, operation{ID: "diffSpec"}, []byte(data))
		if !errors.Is(err, errcode.PLATFORM001) {
			t.Fatalf("invalid diff reported as clean: %s, %v", data, err)
		}
	}
	for _, tc := range []struct {
		body string
		want error
	}{
		{`{"baseGenerations":{},"diff":[]}`, nil},
		{`{"baseGenerations":{"Application/web":0},"diff":[{"path":"/Application/web","change":"add"}]}`, exitStatus(10)},
	} {
		if got := diffExit(cmd, operation{ID: "diffSpec"}, []byte(tc.body)); !errors.Is(got, tc.want) {
			t.Fatalf("diff result %v, want %v", got, tc.want)
		}
	}
}
