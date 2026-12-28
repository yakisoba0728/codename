package bootstrap

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/client/rest"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/validate"
)

const contextsName = "contexts.json"
const maxContextBytes = 64 << 10
const maxCABytes = 1 << 20

var (
	errContext = errors.New("invalid context configuration")
	contextKey = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
)

type contextFile struct {
	Active   string                  `json:"active,omitempty"`
	Contexts map[string]contextEntry `json:"contexts"`
}

type contextEntry struct {
	SSH    *cli.SSHConnection `json:"ssh,omitempty"`
	Server string             `json:"server"`
	// Organization is part of the keyring account. A scope selected after an
	// unscoped login must leave that account and its credential untouched.
	Organization        string `json:"organization,omitempty"`
	DefaultOrganization string `json:"defaultOrganization,omitempty"`
	Project             string `json:"project,omitempty"`
	Environment         string `json:"environment,omitempty"`
	Output              string `json:"output,omitempty"`
	CredentialRef       string `json:"credentialRef,omitempty"`
	CAFile              string `json:"caFile,omitempty"`
}

type contextStore struct {
	dir      string
	selected contextEntry
	// The exact CA bytes passed to the transport, never a second read
	// from the caller's potentially short-lived provisioning path.
	sessionCA []byte
}

func (entry contextEntry) scopeOrganization() string {
	if entry.Organization != "" {
		return entry.Organization
	}
	return entry.DefaultOrganization
}

func (entry contextEntry) saved(name string) cli.SavedContext {
	var ssh cli.SSHConnection
	if entry.SSH != nil {
		ssh = *entry.SSH
	}
	return cli.SavedContext{SSH: ssh,
		Name: name, Server: entry.Server, Organization: entry.scopeOrganization(), Project: entry.Project,
		Environment: entry.Environment, Output: entry.Output, CredentialRef: entry.CredentialRef,
	}
}

func (store *contextStore) Active(ctx context.Context) (string, error) {
	file, err := store.read(ctx)
	return file.Active, err
}

func (store *contextStore) Load(ctx context.Context, name string) (cli.SavedContext, error) {
	file, err := store.read(ctx)
	if err != nil {
		return cli.SavedContext{}, err
	}
	entry, found := file.Contexts[name]
	if !found {
		return cli.SavedContext{}, errContext
	}
	store.selected = entry
	return entry.saved(name), nil
}

func (store *contextStore) prepareLogin(ctx context.Context, name string) (cli.SavedContext, error) {
	if !validContextKey(name) {
		return cli.SavedContext{}, errContext
	}
	file, err := store.read(ctx)
	if err != nil {
		return cli.SavedContext{}, err
	}
	store.selected = file.Contexts[name]
	return store.selected.saved(name), nil
}

func (store *contextStore) List(ctx context.Context) ([]cli.SavedContext, error) {
	file, err := store.read(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]cli.SavedContext, 0, len(file.Contexts))
	for name, entry := range file.Contexts {
		list = append(list, entry.saved(name))
	}
	return list, nil
}

func (store *contextStore) Use(ctx context.Context, name string) error {
	root, err := store.open()
	if err != nil {
		return errContext
	}
	defer func() { _ = root.Close() }()
	file, err := readContexts(ctx, root)
	if _, found := file.Contexts[name]; err != nil || !found {
		return errContext
	}
	file.Active = name
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil || len(data)+1 > maxContextBytes {
		return errContext
	}
	return writeContexts(ctx, root, append(data, '\n'))
}

func (store *contextStore) saveSSH(ctx context.Context, saved cli.SavedContext, ssh cli.SSHConnection) error {
	if ssh.Endpoint == "" {
		return nil
	}
	ssh, err := storedSSH(ssh)
	if err != nil {
		return err
	}
	if store.selected.SSH != nil && *store.selected.SSH == ssh {
		return nil
	}
	entry := store.selected
	entry.SSH = &ssh
	return store.replaceSelected(ctx, saved, entry)
}

// Save only resource defaults. Never replace the login, CA, SSH settings,
// credential reference, active context or another command's newer selection.
func (store *contextStore) saveScope(ctx context.Context, saved, next cli.SavedContext) error {
	entry := store.selected
	if next.Organization == "" || next.Project == "" && next.Environment != "" ||
		saved.Organization != "" && !strings.EqualFold(saved.Organization, next.Organization) {
		return errContext
	}
	if entry.Organization == "" {
		entry.DefaultOrganization = next.Organization
	}
	entry.Project, entry.Environment = next.Project, next.Environment
	if !entry.valid() || entry.saved(saved.Name) != next {
		return errContext
	}
	return store.replaceSelected(ctx, saved, entry)
}

func (store *contextStore) replaceSelected(ctx context.Context, saved cli.SavedContext, replacement contextEntry) error {
	root, err := store.open()
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	file, err := readContexts(ctx, root)
	entry, found := file.Contexts[saved.Name]
	if err != nil || !found || !reflect.DeepEqual(entry, store.selected) || entry.saved(saved.Name) != saved {
		return errContext
	}
	file.Contexts[saved.Name] = replacement
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil || len(data)+1 > maxContextBytes {
		return errContext
	}
	return writeContexts(ctx, root, append(data, '\n'))
}

func (store *contextStore) open() (*os.Root, error) {
	if store.dir == "" {
		return nil, errContext
	}
	root, err := os.OpenRoot(store.dir)
	if err != nil {
		return nil, err
	}
	if !validate.AllowsDirectory(root, validate.UserConfigDir) {
		_ = root.Close()
		return nil, errContext
	}
	return root, nil
}

func (store *contextStore) read(ctx context.Context) (contextFile, error) {
	root, err := store.open()
	switch {
	case errors.Is(err, os.ErrNotExist):
		return contextFile{}, nil
	case err != nil:
		return contextFile{}, errContext
	}
	defer func() { _ = root.Close() }()
	return readContexts(ctx, root)
}

func readContexts(ctx context.Context, root *os.Root) (contextFile, error) {
	if err := ctx.Err(); err != nil {
		return contextFile{}, err
	}
	data, err := readFile(root, contextsName, maxContextBytes, 0o600)
	if errors.Is(err, os.ErrNotExist) {
		return contextFile{}, nil
	}
	var file contextFile
	if err != nil || jsonv2.Unmarshal(data, &file, jsonv2.RejectUnknownMembers(true)) != nil || file.Contexts == nil {
		return contextFile{}, errContext
	}
	if _, found := file.Contexts[file.Active]; file.Active != "" && !found {
		return contextFile{}, errContext
	}
	for name, entry := range file.Contexts {
		server, err := rest.Origin(entry.Server)
		if !validContextKey(name) || err != nil || !strings.HasPrefix(server, "https://") || !entry.valid() {
			return contextFile{}, errContext
		}
		entry.Server = server
		file.Contexts[name] = entry
	}
	return file, nil
}

func (entry contextEntry) valid() bool {
	if entry.CredentialRef != "" && !validContextKey(entry.CredentialRef) {
		return false
	}
	if entry.Organization != "" && entry.DefaultOrganization != "" {
		return false
	}
	for _, scope := range []string{entry.scopeOrganization(), entry.Project, entry.Environment} {
		if scope != "" && validate.UUID(scope) != nil {
			return false
		}
	}
	return entry.CAFile == "" || validate.RelativePath(entry.CAFile) == nil
}

func validContextKey(value string) bool {
	return contextKey.MatchString(value) && !strings.HasPrefix(value, "cdn_")
}

func readFile(root *os.Root, name string, limit int64, mode os.FileMode) ([]byte, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errContext
	}
	file, err := root.OpenFile(name, readFlags, 0)
	if err != nil {
		return nil, errContext
	}
	defer func() { _ = file.Close() }()
	access := validate.IntegrityFile
	if mode == 0o600 {
		access = validate.UserConfigFile
	}
	opened, err := file.Stat()
	if err != nil || opened.Size() > limit || !os.SameFile(info, opened) || !validate.AllowsFile(file, access) {
		return nil, errContext
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errContext
	}
	return data, nil
}

func writeContexts(ctx context.Context, root *os.Root, data []byte) error {
	return writePrivate(ctx, root, data, func(name string) error { return root.Rename(name, contextsName) })
}

func writePrivate(ctx context.Context, root *os.Root, data []byte, publish func(string) error) error {
	key, _ := (id.Random{}).New()
	name := ".contexts-" + key.String()
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errContext
	}
	defer func() { _ = root.Remove(name) }()
	writeErr := file.Chmod(0o600)
	if writeErr == nil && !validate.AllowsFile(file, validate.UserConfigFile) {
		writeErr = errContext
	}
	if writeErr == nil {
		_, writeErr = file.Write(data)
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil || ctx.Err() != nil || publish(name) != nil {
		return errContext
	}
	return nil
}

func saveCA(ctx context.Context, root *os.Root, ca []byte) (string, error) {
	digest := sha256.Sum256(ca)
	name := "management-ca-" + hex.EncodeToString(digest[:]) + ".pem"
	err := writePrivate(ctx, root, ca, func(tmp string) error {
		if err := root.Link(tmp, name); !errors.Is(err, os.ErrExist) {
			return err
		}
		existing, err := readFile(root, name, maxCABytes, 0)
		if err != nil || !bytes.Equal(existing, ca) {
			return errContext
		}
		return nil
	})
	return name, err
}

func (store *contextStore) connectionCA(link cli.Connection, getenv func(string) string) ([]byte, error) {
	if link.CAFile == "" {
		return store.ca(link.Origin, getenv)
	}
	installed, err := readAbsoluteCA(link.CAFile)
	if err != nil {
		return nil, err
	}
	if store.selected.CAFile != "" {
		saved, err := store.ca(link.Origin, getenv)
		if err != nil || !bytes.Equal(installed, saved) {
			return nil, errContext
		}
	}
	return installed, nil
}

func (store *contextStore) ca(server string, getenv func(string) string) ([]byte, error) {
	if store.selected.CAFile != "" {
		root, err := store.open()
		if err != nil {
			return nil, errContext
		}
		defer func() { _ = root.Close() }()
		return readFile(root, store.selected.CAFile, maxCABytes, 0)
	}
	path := getenv("CODENAME_CA_FILE")
	if path == "" {
		return nil, nil
	}
	bound, err := rest.Origin(getenv("CODENAME_SERVER"))
	if err != nil || bound != server {
		return nil, errContext
	}
	return readAbsoluteCA(path)
}

func readAbsoluteCA(path string) ([]byte, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errContext
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, errContext
	}
	defer func() { _ = root.Close() }()
	return readFile(root, filepath.Base(path), maxCABytes, 0)
}

func (store *contextStore) saveSession(ctx context.Context, saved cli.SavedContext, link cli.Connection, credentials credentialStore, value secretvalue.Value) error {
	name := saved.Name
	if name == "" {
		name = "default"
	}
	if err := os.MkdirAll(store.dir, 0o700); err != nil {
		return err
	}
	root, err := store.open()
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	file, err := readContexts(ctx, root)
	if err != nil {
		return err
	}
	if file.Contexts == nil {
		file.Contexts = make(map[string]contextEntry)
	}
	entry := file.Contexts[name]
	if !validContextKey(name) || !reflect.DeepEqual(entry, store.selected) {
		return errContext
	}
	entry, err = store.sessionEntry(ctx, root, link)
	if err != nil {
		return err
	}
	file.Contexts[name], file.Active = entry, name
	data, err := json.Marshal(file)
	if err != nil || len(data)+1 > maxContextBytes {
		return errContext
	}
	if err := credentials.store(ctx, entry, value); err != nil {
		return err
	}
	err = writeContexts(ctx, root, append(data, '\n'))
	if err != nil && entry.CredentialRef != store.selected.CredentialRef && credentials.delete != nil {
		_ = credentials.delete(credentialService, entry.account())
	}
	return err
}

func (store *contextStore) sessionEntry(ctx context.Context, root *os.Root, link cli.Connection) (contextEntry, error) {
	entry := store.selected
	if entry.Server != "" && (entry.Server != link.Origin || entry.scopeOrganization() != "" && !strings.EqualFold(entry.scopeOrganization(), link.Organization)) {
		return contextEntry{}, errContext
	}
	entry.Server = link.Origin
	if entry.DefaultOrganization == "" {
		entry.Organization = link.Organization
	}
	if link.SSH.Endpoint != "" {
		ssh, err := storedSSH(link.SSH)
		if err != nil {
			return contextEntry{}, err
		}
		entry.SSH = &ssh
	}
	if entry.CAFile == "" && len(store.sessionCA) != 0 {
		name, err := saveCA(ctx, root, store.sessionCA)
		if err != nil {
			return contextEntry{}, err
		}
		entry.CAFile = name
	}
	// Distinct installations can share an HTTPS loopback origin. A new
	// context must not replace another context's keyring credential.
	suffix, prefixed := strings.CutPrefix(entry.CredentialRef, "session-")
	if entry.CredentialRef != "session" && (!prefixed || validate.UUID(suffix) != nil) {
		key, _ := (id.Random{}).New()
		entry.CredentialRef = "session-" + key.String()
	}
	return entry, nil
}

func storedSSH(ssh cli.SSHConnection) (cli.SSHConnection, error) {
	if ssh.IdentityPath != "" {
		path, err := filepath.Abs(ssh.IdentityPath)
		if err != nil {
			return cli.SSHConnection{}, errContext
		}
		ssh.IdentityPath = path
	}
	ssh.Fingerprint = ""
	ssh.NonInteractive = false
	return ssh, nil
}
