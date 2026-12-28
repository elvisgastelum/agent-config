// Package planrepo works with a plan repo: the git repository in which a team keeps the plans,
// PRDs and sprint pages of all its code repos (docs/plan-repo.md).
//
// Anyone who can push to a plan repo can write its files, so this package treats what it reads
// there as untrusted input.
package planrepo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/elvisgastelum/agent-config/internal/products"
	"github.com/elvisgastelum/agent-config/internal/version"
)

const (
	// SettingsFile is the settings file at the root of a plan repo.
	SettingsFile = "plan-repo.json"
	// Format is the newest plan repo format this build reads and writes. Raise it with every
	// change that an older build would misread.
	Format = 1

	// DefaultSprintDays is the sprint length when the file sets none.
	DefaultSprintDays = 14
	// DefaultEventRetentionDays is the event retention when the file sets none.
	DefaultEventRetentionDays = 30
)

const (
	maxSettingsSize       = 256 << 10
	maxNameLen            = 100
	maxURLTemplateLen     = 1024
	maxSprintDays         = 366
	maxEventRetentionDays = 3650
)

// ErrTooOld is wrapped by the errors of Load that a newer agi solves.
var ErrTooOld = errors.New("this agi is too old for the plan repo")

// Provider is the kind of git server behind a host, which decides how pull requests are read.
type Provider string

const (
	ProviderGitHub Provider = "github"
	ProviderGitLab Provider = "gitlab"
	ProviderGitea  Provider = "gitea"
	// ProviderGit uses plain git only, without a provider's command-line tool.
	ProviderGit Provider = "git"
)

var providers = []Provider{ProviderGitHub, ProviderGitLab, ProviderGitea, ProviderGit}

// Product is a product of the team. ID is safe as a folder name on every system and unique in the
// file; the other fields are empty when unset.
type Product struct {
	ID          string
	Name        string
	URLTemplate string // the page of a PRD, with the placeholders {product} and {slug}
}

// Settings is the validated content of SettingsFile.
type Settings struct {
	Format        int
	MinAgiVersion string
	Products      []Product // in file order
	// Hosts maps a host, spelled as in products.RemoteKey, to its provider. A host that is not
	// listed is absent: there is no default here.
	Hosts              map[string]Provider
	SprintDays         int
	EventRetentionDays int // how long folded events are kept after a compaction
}

// Load reads the settings of the plan repo at root. It is the gate of a plan repo: call it before
// every read or write of one, and again after a fetch, and do neither when it fails. It fails with
// ErrTooOld when this build does not meet the minimum version or does not know the format.
//
// notice is not empty when this build has no release version to compare with the minimum, such as
// a plain "go build". Load then lets it through, checked by the format number alone, and the
// caller must show notice to the user.
func Load(root string) (s Settings, notice string, err error) {
	path := filepath.Join(root, SettingsFile)
	data, err := readSettings(path)
	if err == nil {
		s, notice, err = parse(data, version.Running(), version.ReleaseLine())
	}
	if err != nil {
		return Settings{}, "", fmt.Errorf("%s: %w", path, err)
	}
	return s, notice, nil
}

// readSettings reads a regular file of a sane size. Its errors do not name the file.
func readSettings(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("not a plan repo: %w", os.ErrNotExist)
		}
		return nil, reason(err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, reason(err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxSettingsSize+1))
	if err != nil {
		return nil, reason(err)
	}
	if len(data) > maxSettingsSize {
		return nil, fmt.Errorf("is larger than %d KiB", maxSettingsSize>>10)
	}
	return data, nil
}

// reason is err without the path that os errors carry.
func reason(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// parse checks data for a build of version running and release line line. The format and the
// minimum come first, so that a newer file is refused by version and not by a key this build does
// not know.
func parse(data []byte, running, line string) (Settings, string, error) {
	top, err := object(data)
	if err != nil {
		if !json.Valid(data) {
			err = errors.New("invalid JSON")
		}
		return Settings{}, "", err
	}
	s := Settings{SprintDays: DefaultSprintDays, EventRetentionDays: DefaultEventRetentionDays}
	if s.Format, err = integer(top, "format", 0, 1, 1<<30); err != nil {
		return Settings{}, "", err
	}
	if s.MinAgiVersion, err = text(top, "minAgiVersion"); err == nil && s.MinAgiVersion == "" {
		err = errors.New("minAgiVersion: is missing")
	} else if err == nil {
		if err = version.CheckMinimum(s.MinAgiVersion); err != nil {
			err = fmt.Errorf("minAgiVersion: %w", err)
		}
	}
	if err != nil {
		// A later format may allow minimums this build cannot parse.
		if s.Format > Format {
			return Settings{}, "", formatError(s.Format, running)
		}
		return Settings{}, "", err
	}
	met, known := version.MeetsMinimum(running, s.MinAgiVersion)
	switch {
	case known && !met:
		return Settings{}, "", minimumError(s.MinAgiVersion, running, line)
	case s.Format > Format:
		return Settings{}, "", formatError(s.Format, running)
	}

	for _, k := range sortedKeys(top) {
		switch k {
		case "format", "minAgiVersion":
		case "products":
			s.Products, err = parseProducts(top[k])
		case "hosts":
			s.Hosts, err = parseHosts(top[k])
		case "sprintDays":
			s.SprintDays, err = integer(top, k, DefaultSprintDays, 1, maxSprintDays)
		case "eventRetentionDays":
			s.EventRetentionDays, err = integer(top, k, DefaultEventRetentionDays, 1, maxEventRetentionDays)
		default:
			err = fmt.Errorf("%q: unknown field", k)
		}
		if err != nil {
			return Settings{}, "", err
		}
	}
	if !known {
		return s, fmt.Sprintf("this build of agi (%s) has no release version, so it was not checked against the minimum of the plan repo, agi %s; "+
			"only the format was. Build it with `make install` from a clone with tags to have it checked", running, s.MinAgiVersion), nil
	}
	return s, "", nil
}

// minimumError refuses the build running of release line line, which is older than min. The
// channel to switch to is the one min is a release of. A minimum of another line counts as its
// main release (version.MeetsMinimum), so it is met by the channel line is installed from.
func minimumError(min, running, line string) error {
	minLine, channel, _ := version.Classify(min)
	if minLine != line {
		channel = version.InstallChannel(line)
	}
	return fmt.Errorf("%w: it needs agi %s or newer and this is agi %s, which will not read or write it; "+
		"switch to the %s channel with `agi self-update --channel %s`", ErrTooOld, min, running, channel, channel)
}

func formatError(format int, running string) error {
	return fmt.Errorf("%w: it has format %d and agi %s reads up to format %d, so it will not read or write it; "+
		"update with `agi self-update`", ErrTooOld, format, running, Format)
}

func parseProducts(raw json.RawMessage) ([]Product, error) {
	var items []json.RawMessage
	if kind(raw) != '[' || json.Unmarshal(raw, &items) != nil {
		return nil, errors.New("products: must be an array")
	}
	list := make([]Product, 0, len(items))
	seen := map[string]bool{}
	for i, item := range items {
		at := fmt.Sprintf("products[%d]", i)
		obj, err := object(item)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", at, err)
		}
		for _, k := range sortedKeys(obj) {
			if k != "id" && k != "name" && k != "urlTemplate" {
				return nil, fmt.Errorf("%s: %q: unknown field", at, k)
			}
		}
		var p Product
		for _, f := range []struct {
			key string
			to  *string
		}{{"id", &p.ID}, {"name", &p.Name}, {"urlTemplate", &p.URLTemplate}} {
			if *f.to, err = text(obj, f.key); err != nil {
				return nil, fmt.Errorf("%s.%w", at, err)
			}
		}
		if err := products.ValidateFolderID(at+".id:", p.ID); err != nil {
			return nil, err
		}
		if seen[p.ID] {
			return nil, fmt.Errorf("%s.id: duplicate id %q", at, p.ID)
		}
		seen[p.ID] = true
		if utf8.RuneCountInString(p.Name) > maxNameLen || !printable(p.Name) {
			return nil, fmt.Errorf("%s.name: must be at most %d printable characters", at, maxNameLen)
		}
		if p.URLTemplate != "" {
			if len(p.URLTemplate) > maxURLTemplateLen || !printable(p.URLTemplate) || strings.Contains(p.URLTemplate, " ") {
				return nil, fmt.Errorf("%s.urlTemplate: must be at most %d printable characters without spaces", at, maxURLTemplateLen)
			}
			if err := products.ValidateProductURLTemplate(at+".urlTemplate:", p.URLTemplate); err != nil {
				return nil, err
			}
		}
		list = append(list, p)
	}
	return list, nil
}

func parseHosts(raw json.RawMessage) (map[string]Provider, error) {
	obj, err := object(raw)
	if err != nil {
		return nil, fmt.Errorf("hosts: %w", err)
	}
	hosts := make(map[string]Provider, len(obj))
	for _, host := range sortedKeys(obj) {
		if err := products.ValidateHost(host); err != nil {
			return nil, fmt.Errorf("hosts: %w", err)
		}
		v, err := text(obj, host)
		if err != nil {
			return nil, fmt.Errorf("hosts.%w", err)
		}
		if !slices.Contains(providers, Provider(v)) {
			return nil, fmt.Errorf("hosts.%s: unknown provider %q (want github, gitlab, gitea or git)", host, v)
		}
		hosts[host] = Provider(v)
	}
	return hosts, nil
}

// printable reports whether s has no control, bidirectional or other invisible character, which
// could disguise text in a terminal.
func printable(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

// kind is the first byte of a JSON value, which tells its type.
func kind(raw json.RawMessage) byte {
	if t := bytes.TrimSpace(raw); len(t) > 0 {
		return t[0]
	}
	return 0
}

// object decodes one JSON object by its exact keys. Struct decoding would also accept a key in
// another case, and a later duplicate would win silently.
func object(raw []byte) (map[string]json.RawMessage, error) {
	if kind(raw) != '{' || !json.Valid(raw) {
		return nil, errors.New("must be a JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	obj := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, _ := t.(string)
		if _, dup := obj[k]; dup {
			return nil, fmt.Errorf("%q: is set twice", k)
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		obj[k] = v
	}
	return obj, nil
}

func sortedKeys(obj map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// text is the string at key, "" when the key is absent. A present string must not be empty.
func text(obj map[string]json.RawMessage, key string) (string, error) {
	raw, ok := obj[key]
	if !ok {
		return "", nil
	}
	var s string
	if kind(raw) != '"' || json.Unmarshal(raw, &s) != nil {
		return "", fmt.Errorf("%s: must be a string", key)
	}
	if s == "" {
		return "", fmt.Errorf("%s: must not be empty", key)
	}
	return s, nil
}

// integer is the whole number at key within lo and hi. An absent key gives def, or an error when
// def is out of the range.
func integer(obj map[string]json.RawMessage, key string, def, lo, hi int) (int, error) {
	raw, ok := obj[key]
	if !ok {
		if def < lo {
			return 0, fmt.Errorf("%s: is missing", key)
		}
		return def, nil
	}
	n, err := strconv.Atoi(string(bytes.TrimSpace(raw)))
	if err != nil || n < lo || n > hi {
		return 0, fmt.Errorf("%s: must be a whole number from %d to %d", key, lo, hi)
	}
	return n, nil
}
