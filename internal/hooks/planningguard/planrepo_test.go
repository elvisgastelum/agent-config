package planningguard_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

func TestPlanRepoBodies(t *testing.T) {
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	transcript := WriteTranscript(t, t.TempDir(), PlanningLine)
	plan := filepath.Join(code.Clone.Plans, "12-2026", "slice")
	put := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(plan, "plan.json"))
	put(filepath.Join(plan, "tickets", "T1.json"))
	host := Host{Environ: paths.FromOS().Environ, Getwd: os.Getwd, DataDir: func() string { return code.DataDir }}
	decide := func(h Host, tool string, input map[string]any, cwd string) bool {
		_, denied := New(h).Decide(map[string]any{"tool_name": tool, "tool_input": input, "cwd": cwd, "transcript_path": transcript}, Rules)
		return !denied
	}
	write := func(path string) bool { return decide(host, "Write", map[string]any{"file_path": path}, code.Dir) }

	for path, want := range map[string]bool{
		filepath.Join(plan, "plan.md"):                                true,
		filepath.Join(plan, "tickets", "T1.md"):                       true,
		filepath.Join(plan, "tickets", "T2.md"):                       false, // no record
		filepath.Join(plan, "tickets", "T1.json"):                     false,
		filepath.Join(plan, "plan.json"):                              false,
		filepath.Join(plan, "notes.md"):                               false,
		filepath.Join(plan, "..", "..", "..", "plan-repo.json"):       false,
		filepath.Join(code.Clone.Root, ".git", "config"):              false,
		filepath.Join(code.Clone.Root, ".git", "hooks", "post-merge"): false,
		filepath.Join(code.Clone.Root, "README.md"):                   false,
		filepath.Join(code.Clone.Home, "confirmed.json"):              false,
		filepath.Join(code.Clone.Home, "lock"):                        false,
		filepath.Join(code.Clone.Home, "engines", "x.md"):             false,
		filepath.Join(code.DataDir, "x.md"):                           false,
		filepath.Join(code.Dir, "x.md"):                               false,
		filepath.Join(code.Dir, ".plans", "x.md"):                     true,
	} {
		if got := write(path); got != want {
			t.Errorf("Write %s: %v, want %v", path, got, want)
		}
	}
	body := filepath.Join(plan, "tickets", "T1.md")
	bash := func(command string) bool { return decide(host, "Bash", map[string]any{"command": command}, code.Dir) }
	for command, want := range map[string]bool{
		`agi run query --plan slice "UPDATE tickets SET title = 'x'"`:                    true,
		`agi run plan new epic other "why"`:                                              true,
		"echo x > '" + filepath.ToSlash(body) + "'":                                      false,
		"echo '{}' > '" + filepath.ToSlash(code.Clone.Home) + "/confirmed.json'":         false,
		"agi run query --project '" + filepath.ToSlash(code.Clone.Root) + "' 'SELECT 1'": false,
	} {
		if got := bash(command); got != want {
			t.Errorf("%s: %v, want %v", command, got, want)
		}
	}

	// Only from the connected repo, and only with the clone in place.
	if decide(host, "Write", map[string]any{"file_path": body}, r.A.Dir) {
		t.Error("a repo that names no plan repo may write there")
	}
	if decide(Host{Environ: paths.FromOS().Environ, Getwd: os.Getwd}, "Write", map[string]any{"file_path": body}, code.Dir) {
		t.Error("allowed without a data folder")
	}
	inClone := filepath.Join(code.Clone.Root, ".plans", "x.md")
	if decide(host, "Write", map[string]any{"file_path": inClone}, code.Clone.Root) ||
		decide(host, "Bash", map[string]any{"command": "touch .plans/x.md"}, code.Clone.Root) {
		t.Error("a session in the clone may write its .plans")
	}

	// Planning works on the committed plan repo and cannot choose another one.
	settings := filepath.Join(code.Dir, ".plans", "settings.json")
	committed, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	other := strings.Replace(string(committed), "team/plans", "team/other", 1)
	if err := os.WriteFile(settings, []byte(other), 0o644); err != nil {
		t.Fatal(err)
	}
	clone, err := planrepo.Find(code.DataDir, code.Dir)
	if err != nil {
		t.Fatal(err)
	}
	theirs := filepath.Join(clone.Plans, "12-2026", "slice")
	put(filepath.Join(theirs, "plan.json"))
	if err := os.MkdirAll(filepath.Join(clone.Root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if write(filepath.Join(theirs, "plan.md")) || write(body) || bash("agi run query 'SELECT 1'") {
		t.Error("allowed with a plan repo that is not the committed one")
	}
	if err := os.WriteFile(settings, committed, 0o644); err != nil {
		t.Fatal(err)
	}
	if !write(body) || !bash("agi run query 'SELECT 1'") {
		t.Error("denied with the committed plan repo")
	}
	for command, want := range map[string]bool{
		"cp .plans/other.json .plans/settings.json && agi run query 'SELECT 1'": false,
		"echo x > .plans/settings.json && agi run query 'SELECT 1'":             false,
		"agi run query 'SELECT 1' | tee .plans/settings.json":                   false,
		"echo x > .plans/settings.json":                                         false,
		"rm .plans/settings.json":                                               false,
		"echo x > .plans/notes.md && agi run query 'SELECT 1'":                  true,
	} {
		if got := bash(command); got != want {
			t.Errorf("%s: %v, want %v", command, got, want)
		}
	}

	if write(settings) {
		t.Error("planning may write the settings that name the plan repo")
	}
	noClones := host
	noClones.DataDir = t.TempDir
	if !decide(noClones, "Write", map[string]any{"file_path": settings}, code.Dir) {
		t.Error("planning may not write the settings on a machine without a plan repo")
	}

	outside := filepath.Join(t.TempDir(), "tickets")
	put(filepath.Join(outside, "T1.json"))
	link := filepath.Join(code.Clone.Plans, "12-2026", "linked")
	put(filepath.Join(link, "plan.json"))
	if err := os.Symlink(outside, filepath.Join(link, "tickets")); err != nil {
		t.Skip("no symlinks here")
	}
	if write(filepath.Join(link, "tickets", "T1.md")) {
		t.Error("a write through a link that leaves the clone passed")
	}
	if err := os.Symlink(filepath.Join(code.Clone.Root, ".git", "config"), filepath.Join(link, "plan.md")); err != nil {
		t.Fatal(err)
	}
	if write(filepath.Join(link, "plan.md")) {
		t.Error("a write through a body that links into .git passed")
	}

	// A link could lead agi to a file that planning may change.
	if err := os.Rename(settings, filepath.Join(code.Dir, ".plans", "team.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("team.json", settings); err != nil {
		t.Fatal(err)
	}
	if write(body) || bash("agi run query 'SELECT 1'") {
		t.Error("allowed with settings that are a link")
	}
}
