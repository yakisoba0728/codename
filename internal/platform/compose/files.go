package compose

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strings"
)

// MaxEnvFileBytes bounds one .env or env_file.
const MaxEnvFileBytes = 64 << 10

var (
	ErrFilePath   = errors.New("file path leaves the source root")
	ErrUnsafeFile = errors.New("file is a link, not a regular file, or links cannot be checked")
	ErrFileSize   = errors.New("file exceeds its size limit")
	ErrEnvSyntax  = errors.New("unsupported env file syntax")
)

// ReadEnvFile reads a dotenv-style file inside fsys. fsys should be the FS of
// an os.Root opened at the source root, so nothing outside the root can be
// reached; links inside the root are refused as well. Values are literal:
// interpolation inside env files is refused rather than resolved from the host.
func ReadEnvFile(fsys fs.FS, name string) ([]EnvVar, error) {
	clean, ok := safeRelative(name)
	if !ok {
		return nil, ErrFilePath
	}
	data, err := readContained(fsys, clean, MaxEnvFileBytes)
	if err != nil {
		return nil, err
	}
	return parseEnv(data, clean)
}

// CheckFiles reads every env_file of p through fsys and merges it into the
// service environment with Compose precedence: later files override earlier
// ones and the service's own environment overrides all files.
func CheckFiles(fsys fs.FS, p *Project) Problems {
	var problems Problems
	for i := range p.Services {
		service := &p.Services[i]
		merged := map[string]EnvVar{}
		for _, ref := range service.EnvFiles {
			vars, err := ReadEnvFile(fsys, ref.Path)
			switch {
			case errors.Is(err, ErrFilePath):
				problems.reject(ref.Pointer, RuleFilePath)
			case errors.Is(err, ErrEnvSyntax):
				problems.reject(ref.Pointer, RuleVariable)
			case err != nil:
				problems.reject(ref.Pointer, RuleFile)
			}
			for _, entry := range vars {
				override(merged, entry)
			}
		}
		for _, entry := range service.Environment {
			override(merged, entry)
		}
		service.Environment = slices.SortedFunc(maps.Values(merged), func(a, b EnvVar) int { return strings.Compare(a.Name, b.Name) })
	}
	return problems
}

func override(merged map[string]EnvVar, next EnvVar) {
	if prior, ok := merged[next.Name]; ok {
		next.Shadowed = append(slices.Clip(prior.Shadowed), prior.Source)
	}
	merged[next.Name] = next
}

// readContained refuses any path whose components include a link or a
// non-directory, then reads the regular file within limit.
func readContained(fsys fs.FS, name string, limit int64) ([]byte, error) {
	links, ok := fsys.(fs.ReadLinkFS)
	if !ok {
		return nil, ErrUnsafeFile
	}
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := links.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil {
			return nil, err
		}
		if last := i == len(parts)-1; last && !info.Mode().IsRegular() || !last && !info.IsDir() {
			return nil, ErrUnsafeFile
		}
	}
	file, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrUnsafeFile
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrFileSize
	}
	return data, nil
}

// parseEnv accepts KEY=VALUE lines with optional export, comments, and
// single- or double-quoted values on one line. Escapes, multi-line values and
// unquoted or double-quoted $ are refused so no value depends on expansion.
func parseEnv(data []byte, file string) ([]EnvVar, error) {
	var vars []EnvVar
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimSuffix(scanner.Text(), "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		name, value, assigned := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !assigned || !envName.MatchString(name) {
			return nil, ErrEnvSyntax
		}
		value, ok := envFileValue(strings.TrimSpace(value))
		if !ok {
			return nil, ErrEnvSyntax
		}
		vars = append(vars, EnvVar{Name: name, Value: value, Source: SourceEnvFile, File: file})
	}
	if scanner.Err() != nil {
		return nil, ErrEnvSyntax
	}
	return vars, nil
}

func envFileValue(raw string) (string, bool) {
	if quote := raw[:min(len(raw), 1)]; quote == `'` || quote == `"` {
		inner, rest, closed := strings.Cut(raw[1:], quote)
		rest = strings.TrimSpace(rest)
		if !closed || rest != "" && !strings.HasPrefix(rest, "#") || quote == `"` && strings.ContainsAny(inner, `$\`) {
			return "", false
		}
		return inner, true
	}
	if comment := strings.Index(raw, " #"); comment >= 0 {
		raw = strings.TrimSpace(raw[:comment])
	}
	return raw, !strings.ContainsAny(raw, `$"'\`)
}
