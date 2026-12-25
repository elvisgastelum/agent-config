// Package credentials stores Kaneo API tokens per instance URL in
// <config root>/agent-config/credentials.json (paths.CredentialsPath). The file is mode 0600
// in a 0700 directory, or carries an owner-only protected DACL on Windows, attached when the temp file is created. It is written
// atomically (a temp file in the same directory, then a rename). Concurrent writers are not
// locked: the last writer wins.
//
// Instances are keyed by the URL NormalizeURL returns: the scheme and host are lowercased, the
// default port (:443 for https, :80 for http) is dropped, trailing slashes are stripped, and
// userinfo, query and fragment are rejected. Callers must key every lookup through it.
// NormalizeURL enforces CheckScheme.
//
// No error from this package ever contains a token or the raw URL given by the caller.
package credentials

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

type file struct {
	Instances map[string]entry `json:"instances"`
}

type entry struct {
	Token string `json:"token"`
}

// Store reads and writes one credentials file.
type Store struct{ path string }

// New returns a Store for the credentials file at path.
func New(path string) Store { return Store{path: path} }

// ForPaths returns the Store at the credentials path of p.
func ForPaths(p paths.Paths) Store { return New(p.CredentialsPath()) }

// Path is the credentials file location.
func (s Store) Path() string { return s.path }

// CheckScheme is the Kaneo URL rule: https always, http only for localhost and 127.0.0.1. The error never echoes raw.
func CheckScheme(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return errors.New("invalid Kaneo URL: not a valid URL")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if scheme == "https" || (scheme == "http" && (host == "localhost" || host == "127.0.0.1")) {
		return nil
	}
	return errors.New("invalid Kaneo URL: must use https (http is allowed only for localhost and 127.0.0.1)")
}

// NormalizeURL returns the canonical key for a Kaneo instance URL. The error never echoes raw.
func NormalizeURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", errors.New("invalid Kaneo URL: not a valid URL")
	}
	if err := CheckScheme(raw); err != nil {
		return "", err
	}
	scheme := strings.ToLower(u.Scheme)
	if u.Hostname() == "" {
		return "", errors.New("invalid Kaneo URL: host is required")
	}
	if u.User != nil {
		return "", errors.New("invalid Kaneo URL: must not contain credentials")
	}
	if u.RawQuery != "" || u.ForceQuery {
		return "", errors.New("invalid Kaneo URL: must not contain a query")
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return "", errors.New("invalid Kaneo URL: must not contain a fragment")
	}
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host += ":" + port
	}
	return scheme + "://" + host + strings.TrimRight(u.EscapedPath(), "/"), nil
}

// Get returns the token stored for instanceURL; ok is false when there is none.
func (s Store) Get(instanceURL string) (token string, ok bool, err error) {
	key, err := NormalizeURL(instanceURL)
	if err != nil {
		return "", false, err
	}
	f, err := s.load()
	if err != nil {
		return "", false, err
	}
	e, ok := f.Instances[key]
	if !ok {
		return "", false, nil
	}
	return e.Token, true, nil
}

// Set stores token for instanceURL, replacing any previous one.
func (s Store) Set(instanceURL, token string) error {
	key, err := NormalizeURL(instanceURL)
	if err != nil {
		return err
	}
	if token == "" {
		return errors.New("credentials: token is empty")
	}
	f, err := s.load()
	if err != nil {
		return err
	}
	f.Instances[key] = entry{Token: token}
	return s.save(f)
}

// Tokens returns every stored token, ordered by instance key, so a caller can check text for
// any of them. Empty tokens are skipped. A store with no file or no instances returns an empty,
// non-nil slice. Callers must never log or print the result.
func (s Store) Tokens() ([]string, error) {
	f, err := s.load()
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(f.Instances))
	for k := range f.Instances {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	tokens := make([]string, 0, len(keys))
	for _, k := range keys {
		if t := f.Instances[k].Token; t != "" {
			tokens = append(tokens, t)
		}
	}
	return tokens, nil
}

// Delete removes the token for instanceURL. Nothing is written when there is none.
func (s Store) Delete(instanceURL string) error {
	key, err := NormalizeURL(instanceURL)
	if err != nil {
		return err
	}
	f, err := s.load()
	if err != nil {
		return err
	}
	if _, ok := f.Instances[key]; !ok {
		return nil
	}
	delete(f.Instances, key)
	return s.save(f)
}

func (s Store) load() (file, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return file{Instances: map[string]entry{}}, nil
	}
	if err != nil {
		return file{}, fmt.Errorf("credentials: read %s: %w", s.path, err)
	}
	var f file
	// The decode error is dropped on purpose: json errors can quote file content.
	if json.Unmarshal(data, &f) != nil {
		return file{}, fmt.Errorf("credentials: %s is not a valid credentials file", s.path)
	}
	if f.Instances == nil {
		f.Instances = map[string]entry{}
	}
	return f, nil
}

func (s Store) save(f file) (err error) {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return errors.New("credentials: encode credentials file")
	}
	data = append(data, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("credentials: create %s: %w", dir, err)
	}
	if err := restrictDir(dir); err != nil {
		return fmt.Errorf("credentials: restrict %s: %w", dir, err)
	}
	tmp, err := createTemp(dir)
	if err != nil {
		return fmt.Errorf("credentials: create temp file in %s: %w", dir, err)
	}
	name := tmp.Name()
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("credentials: write %s: %w", name, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("credentials: sync %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("credentials: close %s: %w", name, err)
	}
	if err := os.Rename(name, s.path); err != nil {
		return fmt.Errorf("credentials: replace %s: %w", s.path, err)
	}
	return nil
}
