package compose_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/codename-dev/codename/internal/domain/compose"
)

func TestInterpolate(t *testing.T) {
	t.Parallel()
	vars := compose.NewVariables(
		[]compose.EnvVar{{Name: "TAG", Value: "1.4"}, {Name: "EMPTY", Value: ""}, {Name: "MODE", Value: "base"}},
		map[string]string{"MODE": "override"},
		map[string]string{"TOKEN": "api-token"},
	)
	dotenv := compose.Reference{Name: "TAG", Source: compose.SourceDotEnv}
	cases := []struct {
		text, want string
		refs       []compose.Reference
		err        error
	}{
		{text: "plain", want: "plain"},
		{text: "$$TAG costs $$5", want: "$TAG costs $5"},
		{text: "v$TAG", want: "v1.4", refs: []compose.Reference{dotenv}},
		{text: "${TAG}-${TAG}", want: "1.4-1.4", refs: []compose.Reference{dotenv, dotenv}},
		{text: "${MODE}", want: "override", refs: []compose.Reference{{Name: "MODE", Source: compose.SourceProvided, Shadowed: []compose.Source{compose.SourceDotEnv}}}},
		{text: "${MISSING:-none}", want: "none", refs: []compose.Reference{{Name: "MISSING", Source: compose.SourceDefault}}},
		{text: "${EMPTY:-none}", want: "none", refs: []compose.Reference{{Name: "EMPTY", Source: compose.SourceDefault}}},
		{text: "${EMPTY-none}", want: "", refs: []compose.Reference{{Name: "EMPTY", Source: compose.SourceDotEnv}}},
		{text: "${TAG:+set}", want: "set", refs: []compose.Reference{dotenv}},
		{text: "${MISSING+set}", want: "", refs: []compose.Reference{{Name: "MISSING", Source: compose.SourceDefault}}},
		{text: "${TAG:?need tag}", want: "1.4", refs: []compose.Reference{dotenv}},
		{text: "${TOKEN}", want: "", refs: []compose.Reference{{Name: "TOKEN", Source: compose.SourceSecret}}},
		{text: "${EMPTY:?need it}", err: compose.ErrVariableUnset},
		{text: "${MISSING?need it}", err: compose.ErrVariableUnset},
		{text: "$MISSING", err: compose.ErrVariableUnset},
		{text: "${A:-${B}}", err: compose.ErrInterpolationSyntax},
		{text: "${TAG", err: compose.ErrInterpolationSyntax},
		{text: "${}", err: compose.ErrInterpolationSyntax},
		{text: "${TAG:}", err: compose.ErrInterpolationSyntax},
		{text: "${TAG/x/y}", err: compose.ErrInterpolationSyntax},
		{text: "${1X}", err: compose.ErrInterpolationSyntax},
		{text: "5$", err: compose.ErrInterpolationSyntax},
		{text: "$-", err: compose.ErrInterpolationSyntax},
	}
	for _, tc := range cases {
		got, refs, err := compose.Interpolate(tc.text, vars)
		if !errors.Is(err, tc.err) || got != tc.want || !reflect.DeepEqual(refs, tc.refs) {
			t.Errorf("Interpolate(%q) = %q, %+v, %v; want %q, %+v, %v", tc.text, got, refs, err, tc.want, tc.refs, tc.err)
		}
	}
}

func TestNewVariablesLayersSources(t *testing.T) {
	t.Parallel()
	vars := compose.NewVariables(
		[]compose.EnvVar{{Name: "A", Value: "dotenv"}},
		map[string]string{"A": "provided"},
		map[string]string{"A": "secret-a"},
	)
	want := compose.Variable{SecretRef: "secret-a", Source: compose.SourceSecret, Shadowed: []compose.Source{compose.SourceDotEnv, compose.SourceProvided}}
	if !reflect.DeepEqual(vars["A"], want) {
		t.Fatalf("A = %+v", vars["A"])
	}
}
