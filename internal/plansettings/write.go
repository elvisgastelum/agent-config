package plansettings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// Scope says which layer file a save writes.
type Scope string

const (
	// ScopeTeam is the committed .plans/settings.json of the current checkout.
	ScopeTeam Scope = "team"
	// ScopePersonal is the gitignored .plans/settings.local.json of the main checkout.
	ScopePersonal Scope = "personal"
)

// fileKaneo is the "kaneo" object of a layer file; empty fields are omitted.
type fileKaneo struct {
	Instance string `json:"instance,omitempty"`
	URL      string `json:"url,omitempty"`
	Project  string `json:"project,omitempty"`
}

// filePlanRepo is the "planRepo" object of a layer file.
type filePlanRepo struct {
	Remote  string `json:"remote,omitempty"`
	Product string `json:"product,omitempty"`
}

// fileLayout is the key order of a layer file.
type fileLayout struct {
	MinAgiVersion string        `json:"minAgiVersion,omitempty"`
	Tracking      string        `json:"tracking,omitempty"`
	Kaneo         *fileKaneo    `json:"kaneo,omitempty"`
	PlanRepo      *filePlanRepo `json:"planRepo,omitempty"`
	// Hosts is written with its keys sorted, as encoding/json does for a map.
	Hosts map[string]string `json:"hosts,omitempty"`
}

// Marshal renders ps as a layer file: two-space indented JSON with a trailing newline, keys
// in the order minAgiVersion, tracking, kaneo.instance, kaneo.url, kaneo.project,
// planRepo.remote, planRepo.product, hosts (by host name), empty fields omitted. Zero settings
// render as an empty object.
func Marshal(ps config.PlanSettings) []byte {
	l := fileLayout{MinAgiVersion: ps.MinAgiVersion, Tracking: ps.Tracking, Hosts: ps.Hosts}
	if k := (fileKaneo{Instance: ps.KaneoInstance, URL: ps.KaneoURL, Project: ps.KaneoProject}); k != (fileKaneo{}) {
		l.Kaneo = &k
	}
	if p := (filePlanRepo{Remote: ps.PlanRepoRemote, Product: ps.PlanRepoProduct}); p != (filePlanRepo{}) {
		l.PlanRepo = &p
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	// A struct of strings and a map of strings always encodes.
	_ = enc.Encode(l)
	return buf.Bytes()
}

// PathFor returns the layer file for scope: the team file in the checkout root, the personal
// file in the main checkout.
func PathFor(info gitroot.Info, scope Scope) (string, error) {
	var base, file string
	switch scope {
	case ScopeTeam:
		base, file = info.Root, RepoFile
	case ScopePersonal:
		base, file = info.MainCheckout, PersonalFile
	default:
		return "", fmt.Errorf("plansettings: unknown scope %q", string(scope))
	}
	if base == "" {
		return "", fmt.Errorf("plansettings: no checkout directory for scope %q", string(scope))
	}
	return filepath.Join(base, Dir, file), nil
}

// SaveTo writes ps as the layer file of scope and returns its path. The settings are
// validated first and nothing is written when they are invalid. A personal save makes sure
// .plans/.gitignore lists the file before it writes it.
func SaveTo(info gitroot.Info, scope Scope, ps config.PlanSettings) (string, error) {
	path, err := PathFor(info, scope)
	if err != nil {
		return "", err
	}
	data := Marshal(ps)
	if _, err := ParseLayer(scope, data); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	if scope == ScopePersonal {
		if _, err := planstore.EnsureGitignore(dir); err != nil {
			return "", fmt.Errorf("%s: %w", path, err)
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return path, nil
}

// Save resolves dir's repository with gitroot.Resolve and calls SaveTo. Not being in a
// repository is an error.
func Save(dir string, scope Scope, ps config.PlanSettings) (string, error) {
	info, err := gitroot.Resolve(dir)
	if err != nil {
		return "", fmt.Errorf("plansettings: %s: %w", dir, err)
	}
	return SaveTo(info, scope, ps)
}
