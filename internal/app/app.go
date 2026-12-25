// Package app is the layer shared by the CLI and the TUI. It ports src/commands.ts: planning,
// applying, uninstalling, status and doctor on top of the catalog, the ops engine and the
// manifest. Items register into internal/catalog and are driven only through this package.
package app

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// App drives the catalog against one set of paths.
type App struct {
	// Engine plans and applies ops.
	Engine *ops.Engine
	// LookPath finds a binary on PATH; nil means exec.LookPath.
	LookPath func(string) (string, error)
	// Cwd is the working directory the project hooks doctor check looks at; "" means os.Getwd.
	Cwd string
	// GOOS is the OS the Windows doctor checks follow; "" means runtime.GOOS.
	GOOS string
	// Getenv reads an environment variable for the Windows doctor checks; nil means the
	// captured environment of Paths, with the name matched case-insensitively as on Windows.
	Getenv func(string) string
}

// New builds an App over p.
func New(p paths.Paths) *App {
	return &App{Engine: &ops.Engine{Paths: p}}
}

// Paths is where the App reads and writes state.
func (a *App) Paths() paths.Paths { return a.Engine.Paths }

// Version is the version stamped on applied records and compared by doctor.
func (a *App) Version() string {
	if a.Engine.Version != "" {
		return a.Engine.Version
	}
	return version.Version
}

func (a *App) lookPath(bin string) (string, error) {
	if a.LookPath != nil {
		return a.LookPath(bin)
	}
	return exec.LookPath(bin)
}

func (a *App) goos() string {
	if a.GOOS != "" {
		return a.GOOS
	}
	return runtime.GOOS
}

func (a *App) getenv(k string) string {
	if a.Getenv != nil {
		return a.Getenv(k)
	}
	if v := a.Paths().Var(k); v != "" {
		return v
	}
	for _, kv := range a.Paths().Environ() {
		if name, v, ok := strings.Cut(kv, "="); ok && strings.EqualFold(name, k) && v != "" {
			return v
		}
	}
	return ""
}

// claude56Key is the migrations marker for the move from the 5.5 to the 5.6 Claude defaults.
const claude56Key = "claude56Defaults"

// LoadConfig reads the saved configuration with the registered catalog items. Until a save
// records the 5.6 marker, saved 5.5 Claude models are moved to 5.6 in memory only; this
// never writes.
func (a *App) LoadConfig() (config.Config, error) {
	cfg, err := config.LoadWith(a.Paths().ConfigPath(), catalog.ConfigOptions())
	if err != nil {
		return cfg, err
	}
	if !a.claude56Recorded() {
		config.MigrateClaude56Defaults(&cfg)
	}
	return cfg, nil
}

// SaveConfig writes the configuration, then records that the 5.6 migration is settled.
func (a *App) SaveConfig(cfg config.Config) error {
	if err := config.Save(a.Paths().ConfigPath(), cfg); err != nil {
		return err
	}
	if err := a.recordClaude56(); err != nil {
		return fmt.Errorf("saved %s but could not record the 5-6 model move in %s (a 5-5 sonnet or opus model may be moved to 5-6 again on the next run): %w", a.Paths().ConfigPath(), a.Paths().MigrationsPath(), err)
	}
	return nil
}

// readMigrations returns the migrations file as a JSON object, or nil when it is missing,
// unreadable or not an object.
func (a *App) readMigrations() map[string]any {
	data, err := os.ReadFile(a.Paths().MigrationsPath())
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	return m
}

func (a *App) claude56Recorded() bool {
	v, _ := a.readMigrations()[claude56Key].(bool)
	return v
}

func (a *App) recordClaude56() error {
	if a.claude56Recorded() {
		return nil
	}
	m := a.readMigrations()
	if m == nil {
		m = map[string]any{}
	}
	m[claude56Key] = true
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	path := a.Paths().MigrationsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return err
	}
	// Write to a temp file in the same directory, then rename over the target, so a crash
	// never leaves a half-written migrations file behind.
	tmp, err := os.CreateTemp(filepath.Dir(path), "migrations-*.json.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// Context is what items render from for cfg.
func (a *App) Context(cfg config.Config) catalog.Context {
	return catalog.Context{Config: cfg, Paths: a.Paths()}
}

// Tildify shortens a path under the home directory to "~/...".
func (a *App) Tildify(path string) string {
	home := a.Paths().Home()
	if strings.HasPrefix(path, home+"/") || strings.HasPrefix(path, home+`\`) {
		return "~" + path[len(home):]
	}
	return path
}

// Detection says whether a runtime's CLI is on PATH and whether its directory exists.
type Detection struct {
	Runtime tiers.Runtime
	Bin     bool
	Dir     bool
}

// Detect reports every runtime's presence on this machine, in display order.
func (a *App) Detect() []Detection {
	out := make([]Detection, 0, len(tiers.Runtimes))
	for _, r := range tiers.Runtimes {
		_, binErr := a.lookPath(paths.RuntimeBin[r])
		_, dirErr := os.Stat(a.Paths().RuntimeDir(r))
		out = append(out, Detection{Runtime: r, Bin: binErr == nil, Dir: dirErr == nil})
	}
	return out
}

// DetectedRuntimes is the runtimes with a CLI on PATH or a directory.
func (a *App) DetectedRuntimes() []tiers.Runtime {
	var out []tiers.Runtime
	for _, d := range a.Detect() {
		if d.Bin || d.Dir {
			out = append(out, d.Runtime)
		}
	}
	return out
}
