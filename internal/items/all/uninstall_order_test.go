package all_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/cli"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

func permutations(items []string) [][]string {
	if len(items) == 0 {
		return [][]string{nil}
	}
	var out [][]string
	for i, first := range items {
		rest := slices.Delete(slices.Clone(items), i, i+1)
		for _, p := range permutations(rest) {
			out = append(out, append([]string{first}, p...))
		}
	}
	return out
}

// Items go one by one in every order, the one that created CLAUDE.md, AGENTS.md, settings.json or a
// skills folder first included: nothing agent-config created stays, and what the user made before or
// after the installs does.
func TestUninstallInEveryOrder(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("posix paths")
	}
	t.Cleanup(catalog.SetChannel("experimental"))
	sets := map[string][]string{
		"composed": {"planning", "kaneo", "brief", "t3-code-integration"},
		"guards":   {"commit", "prd", "sprint", "design-source-of-truth"},
	}
	for _, scope := range []string{"user", "project"} {
		for set, items := range sets {
			for _, mine := range []bool{false, true} {
				name := scope + "/" + set
				if mine {
					name += "/with the user's files"
				}
				t.Run(name, func(t *testing.T) {
					for _, order := range permutations(items) {
						// Alternate which item creates the shared files.
						installed := slices.Clone(items)
						if order[0] > order[1] {
							slices.Reverse(installed)
						}
						t.Run(strings.Join(order, ","), func(t *testing.T) {
							e := newCLIEnv(t, scope, tiers.Runtimes)
							root := e.home
							if scope == "project" {
								root = e.project
							}
							if mine {
								writeText(t, filepath.Join(root, ".claude", "skills", "mine", "SKILL.md"), "mine\n")
								writeText(t, e.claudeSettings(), "{\n  \"mine\": true\n}\n")
								writeText(t, filepath.Join(root, "AGENTS.md"), "")
								writeText(t, filepath.Join(root, ".codex", "config.toml"), "# mine\n")
							}
							before := e.state(t)
							for _, item := range installed {
								if item == "kaneo" {
									e.install(t, item, "--url", "https://kaneo.example.com")
								} else {
									e.install(t, item)
								}
							}
							if mine {
								// Made after the installs, in folders agent-config created or shares.
								for _, rel := range []string{".opencode/mine.md", ".codex/mine/notes.md", ".claude/agents/mine.md"} {
									p := filepath.Join(root, filepath.FromSlash(rel))
									writeText(t, p, "later\n")
									before.files[p] = "later\n"
								}
							}
							for _, item := range order {
								e.uninstall(t, cli.ExitOK, item)
							}
							e.assertSame(t, before, true)
						})
					}
				})
			}
		}
	}
}

// Removing T3 writes the items it composes with again: an edited file it does not change stays, and
// the copy of one it does change is named.
func TestUninstallComposerAfterEdits(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("posix paths")
	}
	for _, asJSON := range []bool{false, true} {
		e := newCLIEnv(t, "user", []tiers.Runtime{tiers.Claude})
		e.install(t, "planning")
		e.install(t, "t3-code-integration")
		action := filepath.Join(e.home, ".claude", "skills", "planning", "SKILL.md")
		agent := filepath.Join(e.home, ".claude", "agents", "planner-fast.md")
		for _, p := range []string{action, agent} {
			writeText(t, p, readText(t, p)+" \n")
		}
		edited, kept := readText(t, action), readText(t, agent)
		args := []string{"uninstall", "t3-code-integration", "--yes"}
		if asJSON {
			args = append(args, "--json")
		}
		out := e.run(t, cli.ExitOK, args...)
		notes := out
		if asJSON {
			var doc struct{ Notes []string }
			if err := json.Unmarshal([]byte(out), &doc); err != nil || len(doc.Notes) != 1 {
				t.Fatalf("notes = %q, %v", doc.Notes, err)
			}
			notes = doc.Notes[0]
		}
		if readText(t, agent) != kept {
			t.Error("the edit T3 has nothing to do with was replaced")
		}
		if strings.Contains(notes, agent) || !strings.Contains(notes, action) {
			t.Errorf("notes = %s", notes)
		}
		_, backup, ok := strings.Cut(notes, "your copy was saved to ")
		backup, _, _ = strings.Cut(backup, "\n")
		if !ok || readText(t, backup) != edited {
			t.Errorf("the copy at %q is not the edited file: %s", backup, out)
		}
	}
}

// Removing T3 leaves alone what the user changed or deleted of the items it composes with, when T3
// changes nothing there. Their own uninstall then leaves nothing of agent-config behind.
func TestUninstallComposerKeepsEditedHooks(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("posix paths")
	}
	t.Cleanup(catalog.SetChannel("experimental"))
	for _, scope := range []string{"user", "project"} {
		for name, edit := range map[string]func(string) string{
			"onFailure": func(s string) string {
				return strings.Replace(s, `"onFailure":"block"`, `"onFailure":"continue"`, 1)
			},
			"matcher": func(s string) string { return strings.Replace(s, `"matcher": "`, `"matcher": "Mine|`, 1) },
			"deleted": func(string) string { return "{}\n" },
		} {
			t.Run(scope+"/"+name, func(t *testing.T) {
				e := newCLIEnv(t, scope, []tiers.Runtime{tiers.Claude})
				e.install(t, "planning")
				e.install(t, "brief")
				e.install(t, "t3-code-integration")
				text := readText(t, e.claudeSettings())
				mine := edit(text)
				if mine == text {
					mine = edit(strings.ReplaceAll(text, `"onFailure": "block"`, `"onFailure":"block"`))
				}
				if mine == text || !strings.Contains(text, "hooks") {
					t.Fatalf("settings = %s", text)
				}
				writeText(t, e.claudeSettings(), mine)
				e.uninstall(t, cli.ExitOK, "t3-code-integration")
				if got := readText(t, e.claudeSettings()); got != mine {
					t.Errorf("the user's hooks were replaced:\n%s\nwant\n%s", got, mine)
				}
				e.uninstall(t, cli.ExitOK, "planning")
				e.uninstall(t, cli.ExitOK, "brief")
				if got, err := os.ReadFile(e.claudeSettings()); err == nil && strings.Contains(string(got), "agi") {
					t.Errorf("a hook of agent-config stays: %s", got)
				}
			})
		}
	}
}

// T3 adds lines to kaneo, and kaneo to sprint: what T3 does not change in sprint stays as edited too.
func TestUninstallComposerKeepsEditsTwoLevelsDown(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("posix paths")
	}
	t.Cleanup(catalog.SetChannel("experimental"))
	e := newCLIEnv(t, "user", []tiers.Runtime{tiers.Claude})
	e.install(t, "sprint")
	e.install(t, "kaneo", "--url", "https://kaneo.example.com")
	e.install(t, "t3-code-integration")
	skill := filepath.Join(e.home, ".claude", "skills", "sprint", "SKILL.md")
	mine, text := readText(t, skill)+"mine\n", readText(t, e.claudeSettings())
	hooks := strings.Replace(text, `"matcher": "`, `"matcher": "Mine|`, 1)
	if hooks == text {
		t.Fatalf("settings = %s", text)
	}
	writeText(t, skill, mine)
	writeText(t, e.claudeSettings(), hooks)
	e.uninstall(t, cli.ExitOK, "t3-code-integration")
	if readText(t, skill) != mine {
		t.Error("the edited skill was replaced")
	}
	if got := readText(t, e.claudeSettings()); got != hooks {
		t.Errorf("the edited hook was replaced: %s", got)
	}
}

// T3 is forgotten before the items it composes with are written. When that stops, the next run still
// takes its lines out of an edited file, and names the copy.
func TestUninstallComposerRerunTakesItsLinesOut(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("posix paths")
	}
	claude := []string{"--runtime", "claude"}
	for _, runs := range [][2][]string{{nil, nil}, {claude, claude}, {claude, nil}} {
		e := newCLIEnv(t, "user", []tiers.Runtime{tiers.Claude, tiers.Codex})
		e.install(t, "planning")
		want := readText(t, filepath.Join(e.home, ".claude", "skills", "planning", "SKILL.md"))
		e.install(t, "t3-code-integration")
		skill := filepath.Join(e.home, ".claude", "skills", "planning", "SKILL.md")
		writeText(t, skill, readText(t, skill)+"mine\n")
		settings := readText(t, e.claudeSettings())
		writeText(t, e.claudeSettings(), "{ broken")
		args := []string{"uninstall", "t3-code-integration", "--yes"}
		e.run(t, cli.ExitFailure, slices.Concat(args, runs[0])...)
		writeText(t, e.claudeSettings(), settings)
		out := e.run(t, cli.ExitOK, slices.Concat(args, runs[1])...)
		if got := readText(t, skill); got != want {
			t.Errorf("%v: T3's lines are still there: %s", runs, got)
		}
		if !strings.Contains(out, "your copy was saved to ") {
			t.Errorf("%v: the copy is not named: %s", runs, out)
		}
	}
}

// A file of a composed item that the user deleted stays deleted when T3 goes.
func TestUninstallComposerKeepsDeletedFiles(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("posix paths")
	}
	t.Cleanup(catalog.SetChannel("experimental"))
	e := newCLIEnv(t, "user", []tiers.Runtime{tiers.Claude})
	e.install(t, "planning")
	e.install(t, "t3-code-integration")
	for _, rel := range []string{"skills/planning/SKILL.md", "agents/planner-fast.md"} {
		if err := os.Remove(filepath.Join(e.home, ".claude", rel)); err != nil {
			t.Fatal(err)
		}
	}
	e.uninstall(t, cli.ExitOK, "t3-code-integration")
	for _, rel := range []string{"skills/planning/SKILL.md", "agents/planner-fast.md"} {
		if _, err := os.Stat(filepath.Join(e.home, ".claude", rel)); err == nil {
			t.Errorf("%s came back", rel)
		}
	}
}

// Taking an item off one agent puts shared files back, but not over a setting the user changed.
func TestPartialUninstallKeepsChangedSettings(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("posix paths")
	}
	t.Cleanup(catalog.SetChannel("experimental"))
	e := newCLIEnv(t, "user", tiers.Runtimes)
	e.install(t, "commit")
	e.install(t, "prd")
	text := readText(t, e.claudeSettings())
	mine := strings.Replace(text, `"includeCoAuthoredBy": false`, `"includeCoAuthoredBy": true`, 1)
	if mine == text {
		t.Fatalf("settings = %s", text)
	}
	writeText(t, e.claudeSettings(), mine)
	e.uninstall(t, cli.ExitOK, "prd", "--runtime", "claude")
	if got := readText(t, e.claudeSettings()); !strings.Contains(got, `"includeCoAuthoredBy": true`) {
		t.Errorf("the user's setting was replaced: %s", got)
	}
}
