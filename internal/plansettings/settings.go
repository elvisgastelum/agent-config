// Package plansettings resolves the plan settings from three layers: the global config.json
// ("plans" and "kaneoInstances"), the repo's committed .plans/settings.json, and the personal
// .plans/settings.local.json in the main checkout (gitignored, so linked worktrees share it).
package plansettings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

const (
	// Dir is the plan store directory in a checkout.
	Dir = ".plans"
	// RepoFile is the committed repo layer inside Dir.
	RepoFile = "settings.json"
	// PersonalFile is the gitignored personal layer inside Dir of the main checkout.
	PersonalFile = "settings.local.json"
)

// Tracking says where plan items are tracked.
type Tracking string

const (
	// TrackingLocal keeps items in the local plan store only.
	TrackingLocal Tracking = "local"
	// TrackingGit tracks items in git.
	TrackingGit Tracking = "git"
	// TrackingPlanRepo tracks items in the plan repo of the team.
	TrackingPlanRepo Tracking = "plan-repo"
	// TrackingKaneo tracks items in Kaneo.
	TrackingKaneo Tracking = "kaneo"
)

// Settings are the resolved values. Tracking defaults to local when no layer sets it.
// KaneoURL is resolved from kaneo.url or, through the global kaneoInstances, kaneo.instance.
type Settings struct {
	Tracking     Tracking
	KaneoURL     string
	KaneoProject string
	// PlanRepoRemote and PlanRepoProduct name the team's plan repo and this repo's product in it.
	// They are both empty when the plans live in the repo itself.
	PlanRepoRemote, PlanRepoProduct string
	// Hosts is the kind of git server behind a host, as provider.Connect takes it; nil when none.
	Hosts map[string]planrepo.Provider
	// Sources names the file each set field came from, keyed "tracking", "kaneo.url",
	// "kaneo.project", "planRepo" and "hosts"; unset fields are absent.
	Sources map[string]string
}

// Layers are the inputs of Resolve.
type Layers struct {
	// ConfigPath is the global config.json path, for messages.
	ConfigPath string
	// Global is the loaded global config.
	Global config.Config
	// RepoRoot is the working tree root of the current checkout; empty when not in a repo.
	RepoRoot string
	// MainCheckout is the main working tree; empty when not in a repo.
	MainCheckout string
}

// Resolve merges the global, repo and personal layers field by field: a later layer's
// non-empty field wins.
func Resolve(l Layers) (Settings, error) {
	s := Settings{Sources: map[string]string{}}
	if l.Global.PlansErr != nil {
		return Settings{}, fmt.Errorf("%s: %w", l.ConfigPath, l.Global.PlansErr)
	}
	if err := apply(&s, l, l.Global.Plans, l.ConfigPath, "plans.kaneo.instance"); err != nil {
		return Settings{}, err
	}
	layers := []struct {
		scope     Scope
		dir, file string
	}{
		{ScopeTeam, l.RepoRoot, RepoFile},
		{ScopePersonal, l.MainCheckout, PersonalFile},
	}
	for _, f := range layers {
		if f.dir == "" {
			continue
		}
		path := filepath.Join(f.dir, Dir, f.file)
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return Settings{}, fmt.Errorf("%s: %w", path, err)
		}
		ps, err := ParseLayer(f.scope, data)
		if err != nil {
			return Settings{}, fmt.Errorf("%s: %w", path, err)
		}
		if err := apply(&s, l, ps, path, "kaneo.instance"); err != nil {
			return Settings{}, err
		}
	}
	if s.Tracking == "" {
		s.Tracking = TrackingLocal
	}
	return s, nil
}

// ParseLayer is config.ParsePlanSettings for the layer file of scope: only the team file may set
// a minimum agi version, a plan repo and hosts. Its errors never name the file: callers prefix it.
func ParseLayer(scope Scope, data []byte) (config.PlanSettings, error) {
	ps, err := config.ParsePlanSettings(data)
	if err == nil && scope == ScopePersonal {
		key := ""
		switch {
		case ps.MinAgiVersion != "":
			key = config.MinAgiVersionKey
		case ps.PlanRepoRemote != "":
			key = config.PlanRepoKey
		case ps.Hosts != nil:
			key = config.HostsKey
		}
		if key != "" {
			err = fmt.Errorf("%s: set it in the committed %s/%s only", key, Dir, RepoFile)
		}
	}
	return ps, err
}

// RepoMinimum reads the minimum agi version of the repository at root from its committed layer
// file, whose path it returns. A missing file sets none. An unreadable or invalid file is an
// error that names it, returned with the minimum when that could still be read.
func RepoMinimum(root string) (min, path string, err error) {
	path = filepath.Join(root, Dir, RepoFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", path, nil
	}
	if err != nil {
		return "", path, fmt.Errorf("%s: %w", path, err)
	}
	ps, err := ParseLayer(ScopeTeam, data)
	if err != nil {
		err = fmt.Errorf("%s: %w", path, err)
	}
	return ps.MinAgiVersion, path, err
}

// apply lays one layer over s. file names the layer's file and instancePath the field path
// reported when its kaneo.instance is unknown.
func apply(s *Settings, l Layers, ps config.PlanSettings, file, instancePath string) error {
	if ps.Tracking != "" {
		s.Tracking = Tracking(ps.Tracking)
		s.Sources["tracking"] = file
	}
	if ps.KaneoInstance != "" {
		url := ""
		for _, in := range l.Global.KaneoInstances {
			if in.Name == ps.KaneoInstance {
				url = in.URL
				break
			}
		}
		if url == "" {
			return fmt.Errorf("%s: %s: unknown Kaneo instance %q (add it to kaneoInstances in %s)",
				file, instancePath, ps.KaneoInstance, l.ConfigPath)
		}
		s.KaneoURL = url
		s.Sources["kaneo.url"] = file
	}
	if ps.KaneoURL != "" {
		s.KaneoURL = ps.KaneoURL
		s.Sources["kaneo.url"] = file
	}
	if ps.KaneoProject != "" {
		s.KaneoProject = ps.KaneoProject
		s.Sources["kaneo.project"] = file
	}
	if ps.PlanRepoRemote != "" {
		s.PlanRepoRemote, s.PlanRepoProduct = ps.PlanRepoRemote, ps.PlanRepoProduct
		s.Sources["planRepo"] = file
	}
	if len(ps.Hosts) > 0 {
		s.Hosts = make(map[string]planrepo.Provider, len(ps.Hosts))
		for host, kind := range ps.Hosts {
			s.Hosts[host] = planrepo.Provider(kind)
		}
		s.Sources["hosts"] = file
	}
	return nil
}

// Load reads the global config at configPath, resolves dir's repo with gitroot.Resolve and
// calls Resolve. Not in a repo (ErrNotInRepo or ErrNoWorkTree) means only the global layer
// applies; other git errors are returned.
func Load(configPath, dir string) (Settings, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", configPath, err)
	}
	l := Layers{ConfigPath: configPath, Global: cfg}
	info, err := gitroot.Resolve(dir)
	switch {
	case err == nil:
		l.RepoRoot, l.MainCheckout = info.Root, info.MainCheckout
	case errors.Is(err, gitroot.ErrNotInRepo), errors.Is(err, gitroot.ErrNoWorkTree):
	default:
		return Settings{}, err
	}
	return Resolve(l)
}
