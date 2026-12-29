package compose

import (
	"io/fs"

	input "github.com/codename-dev/codename/internal/platform/compose"
)

// The domain and the standalone CLI share the same pure allowlist parser.
// Keep the domain API stable for callers and the existing compatibility corpus.
type Options = input.Options
type Rule = input.Rule
type Severity = input.Severity
type Problem = input.Problem
type Problems = input.Problems
type Source = input.Source
type Variable = input.Variable
type Variables = input.Variables
type Reference = input.Reference
type Project = input.Project
type Service = input.Service
type Image = input.Image
type EnvVar = input.EnvVar
type FileRef = input.FileRef
type Mount = input.Mount
type Healthcheck = input.Healthcheck
type Dependency = input.Dependency
type Limits = input.Limits
type Substitution = input.Substitution

const (
	MaxSourceBytes      = input.MaxSourceBytes
	MaxEnvFileBytes     = input.MaxEnvFileBytes
	RuleSize            = input.RuleSize
	RuleSyntax          = input.RuleSyntax
	RuleDuplicateKey    = input.RuleDuplicateKey
	RuleYAMLFeature     = input.RuleYAMLFeature
	RuleUnknownKey      = input.RuleUnknownKey
	RuleBuild           = input.RuleBuild
	RulePrivilege       = input.RulePrivilege
	RuleHostNamespace   = input.RuleHostNamespace
	RuleHostMount       = input.RuleHostMount
	RuleHostPort        = input.RuleHostPort
	RuleHostEnv         = input.RuleHostEnv
	RuleExternal        = input.RuleExternal
	RuleInvalidValue    = input.RuleInvalidValue
	RuleImage           = input.RuleImage
	RuleMountPath       = input.RuleMountPath
	RuleReference       = input.RuleReference
	RuleReservedLabel   = input.RuleReservedLabel
	RuleRoutingLabel    = input.RuleRoutingLabel
	RuleVariable        = input.RuleVariable
	RuleSecretPlacement = input.RuleSecretPlacement
	RuleFilePath        = input.RuleFilePath
	RuleFile            = input.RuleFile
	SeverityError       = input.SeverityError
	SeverityWarning     = input.SeverityWarning
	SourceDefault       = input.SourceDefault
	SourceDotEnv        = input.SourceDotEnv
	SourceProvided      = input.SourceProvided
	SourceSecret        = input.SourceSecret
	SourceInline        = input.SourceInline
	SourceEnvFile       = input.SourceEnvFile
)

var (
	ErrFilePath            = input.ErrFilePath
	ErrUnsafeFile          = input.ErrUnsafeFile
	ErrFileSize            = input.ErrFileSize
	ErrEnvSyntax           = input.ErrEnvSyntax
	ErrInterpolationSyntax = input.ErrInterpolationSyntax
	ErrVariableUnset       = input.ErrVariableUnset
)

func Parse(src []byte, opts Options) (*Project, Problems)   { return input.Parse(src, opts) }
func CheckFiles(fsys fs.FS, project *Project) Problems      { return input.CheckFiles(fsys, project) }
func ReadEnvFile(fsys fs.FS, name string) ([]EnvVar, error) { return input.ReadEnvFile(fsys, name) }
func NewVariables(dotenv []EnvVar, provided, secrets map[string]string) Variables {
	return input.NewVariables(dotenv, provided, secrets)
}
func Interpolate(text string, vars Variables) (string, []Reference, error) {
	return input.Interpolate(text, vars)
}
