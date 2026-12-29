// Package compose parses the image-based single-host Compose subset.
// All file reads use an explicit, caller-confined filesystem.
package compose

import (
	"errors"
	"io/fs"
)

// Load reads exactly one source document, its explicitly selected dotenv
// file and the service env_files. It never consults the host environment.
func Load(fsys fs.FS, name, dotEnv string, secrets map[string]string) (*Project, Problems) {
	var findings Problems
	clean, ok := safeRelative(name)
	if !ok {
		findings.reject("", RuleFilePath)
		return nil, findings
	}
	data, err := readContained(fsys, clean, MaxSourceBytes)
	if err != nil {
		rule := RuleFile
		if errors.Is(err, ErrFileSize) {
			rule = RuleSize
		}
		findings.reject("", rule)
		return nil, findings
	}
	defer clear(data)
	options := Options{Secrets: secrets}
	if dotEnv != "" {
		options.DotEnv, err = ReadEnvFile(fsys, dotEnv)
		if err != nil {
			rule := RuleFile
			if errors.Is(err, ErrFilePath) || errors.Is(err, ErrUnsafeFile) {
				rule = RuleFilePath
			}
			if errors.Is(err, ErrEnvSyntax) {
				rule = RuleVariable
			}
			findings.reject("/env-file", rule)
			return nil, findings
		}
	}
	project, findings := Parse(data, options)
	if project != nil {
		findings = append(findings, CheckFiles(fsys, project)...)
	}
	if findings.HasErrors() {
		return nil, findings
	}
	return project, findings
}
