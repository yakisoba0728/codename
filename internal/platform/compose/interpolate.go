package compose

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Source names where an interpolated or injected value came from.
type Source string

const (
	// SourceDefault is the inline default or alternate of ${VAR:-x}, ${VAR-x}, ${VAR:+x} and ${VAR+x}.
	SourceDefault Source = "default"
	// SourceDotEnv is the explicitly submitted .env file, used for interpolation only.
	SourceDotEnv Source = "dotenv"
	// SourceProvided is a plain value Codename supplies for the stack.
	SourceProvided Source = "provided"
	// SourceSecret is a SecretRef. Its value never enters this package.
	SourceSecret Source = "secret"
	// SourceInline is a service's own environment entry.
	SourceInline Source = "inline"
	// SourceEnvFile is a service env_file entry.
	SourceEnvFile Source = "env_file"
)

var (
	ErrInterpolationSyntax = errors.New("invalid interpolation")
	ErrVariableUnset       = errors.New("variable is not set")
)

// Variable is one interpolation input. A secret carries only its reference.
type Variable struct {
	Value     string
	SecretRef string
	Source    Source
	Shadowed  []Source
}

// Variables resolves interpolation names. The host environment is never consulted.
type Variables map[string]Variable

// NewVariables layers interpolation inputs: provided values override .env as a
// shell would in Compose, and secret references override both. Every override
// is recorded so the plan can show the losing source.
func NewVariables(dotenv []EnvVar, provided, secrets map[string]string) Variables {
	vars := make(Variables, len(dotenv)+len(provided)+len(secrets))
	set := func(name string, next Variable) {
		if prior, ok := vars[name]; ok {
			next.Shadowed = append(slices.Clip(prior.Shadowed), prior.Source)
		}
		vars[name] = next
	}
	for _, entry := range dotenv {
		set(entry.Name, Variable{Value: entry.Value, Source: SourceDotEnv})
	}
	for _, name := range slices.Sorted(maps.Keys(provided)) {
		set(name, Variable{Value: provided[name], Source: SourceProvided})
	}
	for _, name := range slices.Sorted(maps.Keys(secrets)) {
		set(name, Variable{SecretRef: secrets[name], Source: SourceSecret})
	}
	return vars
}

// Reference records one variable read during interpolation.
type Reference struct {
	Name     string   `json:"name"`
	Source   Source   `json:"source"`
	Shadowed []Source `json:"shadowed,omitempty"`
}

// Interpolate expands $$, $VAR, ${VAR}, ${VAR:-x}, ${VAR-x}, ${VAR:?x}, ${VAR?x},
// ${VAR:+x} and ${VAR+x}. Unlike Compose, an unset variable without a default
// is an error and defaults cannot nest. A secret expands to the empty string;
// callers must reject or redact any result whose references include a secret.
func Interpolate(text string, vars Variables) (string, []Reference, error) {
	var out strings.Builder
	var refs []Reference
	for i := 0; i < len(text); {
		if text[i] != '$' {
			out.WriteByte(text[i])
			i++
			continue
		}
		if i+1 == len(text) {
			return "", nil, ErrInterpolationSyntax
		}
		var expr string
		switch next := text[i+1]; {
		case next == '$':
			out.WriteByte('$')
			i += 2
			continue
		case next == '{':
			end := strings.IndexByte(text[i+2:], '}')
			if end < 0 {
				return "", nil, ErrInterpolationSyntax
			}
			expr = text[i+2 : i+2+end]
			i += end + 3
		case nameStart(next):
			j := i + 1
			for j < len(text) && nameChar(text[j]) {
				j++
			}
			expr = text[i+1 : j]
			i = j
		default:
			return "", nil, ErrInterpolationSyntax
		}
		value, ref, err := expand(expr, vars)
		if err != nil {
			return "", nil, err
		}
		out.WriteString(value)
		refs = append(refs, ref)
	}
	return out.String(), refs, nil
}

func expand(expr string, vars Variables) (string, Reference, error) {
	n := 0
	for n < len(expr) && (n == 0 && nameStart(expr[n]) || n > 0 && nameChar(expr[n])) {
		n++
	}
	name, rest := expr[:n], expr[n:]
	if name == "" || strings.Contains(rest, "$") {
		return "", Reference{}, ErrInterpolationSyntax
	}
	variable, set := vars[name]
	present := Reference{Name: name, Source: variable.Source, Shadowed: variable.Shadowed}
	if rest == "" {
		if !set {
			return "", Reference{}, fmt.Errorf("%w: %s", ErrVariableUnset, name)
		}
		return variable.Value, present, nil
	}
	colon := rest[0] == ':'
	operator := strings.TrimPrefix(rest, ":")
	if operator == "" {
		return "", Reference{}, ErrInterpolationSyntax
	}
	missing := !set || colon && variable.SecretRef == "" && variable.Value == ""
	argument := operator[1:]
	fallback := Reference{Name: name, Source: SourceDefault}
	switch operator[0] {
	case '-':
		if missing {
			return argument, fallback, nil
		}
		return variable.Value, present, nil
	case '?':
		if missing {
			return "", Reference{}, fmt.Errorf("%w: %s", ErrVariableUnset, name)
		}
		return variable.Value, present, nil
	case '+':
		if missing {
			return "", fallback, nil
		}
		return argument, present, nil
	}
	return "", Reference{}, ErrInterpolationSyntax
}

func nameStart(c byte) bool { return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func nameChar(c byte) bool { return nameStart(c) || c >= '0' && c <= '9' }
