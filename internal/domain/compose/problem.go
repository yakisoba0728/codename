package compose

import (
	"strings"

	"github.com/codename-dev/codename/internal/platform/errcode"
)

// Rule is the stable reason a Compose input was rejected or changed. Problems
// carry a rule and a location only, never the offending value.
type Rule string

const (
	RuleSize            Rule = "compose.size"
	RuleSyntax          Rule = "compose.syntax"
	RuleDuplicateKey    Rule = "compose.duplicate-key"
	RuleYAMLFeature     Rule = "compose.yaml-feature"
	RuleUnknownKey      Rule = "compose.unknown-key"
	RuleBuild           Rule = "compose.build"
	RulePrivilege       Rule = "compose.privilege"
	RuleHostNamespace   Rule = "compose.host-namespace"
	RuleHostMount       Rule = "compose.host-mount"
	RuleHostPort        Rule = "compose.host-port"
	RuleHostEnv         Rule = "compose.host-env"
	RuleExternal        Rule = "compose.external-resource"
	RuleInvalidValue    Rule = "compose.invalid-value"
	RuleImage           Rule = "compose.image"
	RuleMountPath       Rule = "compose.mount-path"
	RuleReference       Rule = "compose.reference"
	RuleReservedLabel   Rule = "compose.reserved-label"
	RuleRoutingLabel    Rule = "compose.routing-label"
	RuleVariable        Rule = "compose.variable"
	RuleSecretPlacement Rule = "compose.secret-placement"
	RuleFilePath        Rule = "compose.file-path"
	RuleFile            Rule = "compose.file"
)

// Severity separates rejections from changes the operator must be told about.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Problem locates one finding by JSON pointer into the submitted document.
type Problem struct {
	Path     string       `json:"path"`
	Rule     Rule         `json:"rule"`
	Code     errcode.Code `json:"code"`
	Severity Severity     `json:"severity"`
}

// Problems lists findings in document order.
type Problems []Problem

// HasErrors reports whether any finding blocks the input.
func (p Problems) HasErrors() bool {
	for _, problem := range p {
		if problem.Severity == SeverityError {
			return true
		}
	}
	return false
}

// Err converts blocking findings into the registered problem response, or nil.
func (p Problems) Err() error {
	var paths []string
	for _, problem := range p {
		if problem.Severity != SeverityError {
			continue
		}
		if problem.Code == errcode.REQ003 {
			return errcode.New(errcode.REQ003, nil)
		}
		paths = append(paths, problem.Path)
	}
	if paths == nil {
		return nil
	}
	return errcode.Invalid(paths...)
}

func (p *Problems) reject(path string, rule Rule) {
	code := errcode.REQ006
	if rule == RuleSize {
		code = errcode.REQ003
	}
	*p = append(*p, Problem{Path: path, Rule: rule, Code: code, Severity: SeverityError})
}

func (p *Problems) warn(path string, rule Rule) {
	*p = append(*p, Problem{Path: path, Rule: rule, Code: errcode.REQ006, Severity: SeverityWarning})
}

var pointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

// child appends one RFC 6901 reference token.
func child(path, token string) string {
	return path + "/" + pointerEscaper.Replace(token)
}
