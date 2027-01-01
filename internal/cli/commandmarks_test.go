package cli

import (
	"bufio"
	"bytes"
	"context"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	"github.com/elvisgastelum/agent-config/internal/selfupdate/selfupdatetest"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// dryRunCase is one command set up so that it has something to write: run calls it with the extra
// flags, and dirs are all the folders it could write.
type dryRunCase struct {
	run  func(flags ...string) (int, string, string)
	dirs []string
}

func cliCase(dirs []string, args ...string) dryRunCase {
	return dryRunCase{dirs: dirs, run: func(flags ...string) (int, string, string) {
		return run(append(slices.Clone(args), flags...)...)
	}}
}

// noYesCase is a case of a command that has no --yes, so the calls leave it out.
func noYesCase(dirs []string, args ...string) dryRunCase {
	return dryRunCase{dirs: dirs, run: func(flags ...string) (int, string, string) {
		flags = slices.DeleteFunc(slices.Clone(flags), func(f string) bool { return f == "--yes" })
		return run(append(slices.Clone(args), flags...)...)
	}}
}

func workDir(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestDryRunMarks: each command marked DryRun changes no file with --dry-run, even with --yes, and
// the same call without --dry-run does change one. Add a case here when a command gets the mark.
func TestDryRunMarks(t *testing.T) {
	cases := map[string]func(t *testing.T) dryRunCase{
		"install": func(t *testing.T) dryRunCase {
			home := contentEnv(t)
			return cliCase([]string{home, workDir(t)}, "install", "--runtime", "claude")
		},
		"uninstall": func(t *testing.T) dryRunCase {
			home := contentEnv(t)
			runWant(t, ExitOK, "install", "--runtime", "claude", "--yes")
			return cliCase([]string{home, workDir(t)}, "uninstall")
		},
		"finish-upgrade": func(t *testing.T) dryRunCase {
			if runtime.GOOS == "windows" {
				t.Skip("take-over re-plans every entry as create on Windows because the Linux-recorded TypeScript manifests hold '/' paths that do not match the native C:\\... entries (RIG-113)")
			}
			h := tsFixture(t)
			return cliCase([]string{h.home, h.project, paths.FromOS().Var("PATH")}, "finish-upgrade")
		},
		"self-update": func(t *testing.T) dryRunCase {
			home := contentEnv(t)
			oldLine := version.Line
			version.Line = version.LineMain
			t.Cleanup(func() { version.Line = oldLine })
			in := selfupdatetest.NewInstall(t, "0.9.0", "stable")
			url := selfupdatetest.Serve(t, selfupdatetest.WriteRelease(t, "1.0.0", "", false), "")
			return dryRunCase{dirs: []string{home, workDir(t), in.Dir}, run: func(flags ...string) (int, string, string) {
				var out, errb bytes.Buffer
				r := &runner{in: bufio.NewReader(strings.NewReader("")), out: &out, err: &errb}
				cmd := newSelfUpdateCommand()
				if err := cmd.Flags().Parse(flags); err != nil {
					t.Fatal(err)
				}
				code := ExitOK
				if err := r.selfUpdate(context.Background(), newFlagValues(cmd), in.Options(url, "0.9.0")); err != nil {
					code = ExitCode(err)
				}
				return code, out.String(), errb.String()
			}}
		},
		"run plan move": func(t *testing.T) dryRunCase {
			r, a, _, _ := syncMachines(t)
			oldPlan(t, a, "11-2026/shoes")
			return noYesCase([]string{r.A.Home, a.Dir, r.Remote}, "run", "plan", "move")
		},
		"run plan compact": func(t *testing.T) dryRunCase {
			r, a, _, _ := syncMachines(t)
			now := time.Now()
			planstore.SetClock(t, func() time.Time { return now })
			t1, _ := claimFixture(t)
			for _, status := range []string{"in_progress", "done"} {
				mustRun(t, "run", "query", "UPDATE tickets SET status = '"+status+"' WHERE id = '"+t1+"'")
			}
			return noYesCase([]string{r.A.Home, a.Clone.Plans, a.Dir, r.Remote}, "run", "plan", "compact")
		},
	}

	var marked []string
	commands.Walk(func(path string, c commands.Command) {
		if c.DryRun {
			marked = append(marked, path)
		}
	})
	slices.Sort(marked)
	want := []string{"finish-upgrade", "install", "run plan compact", "run plan move", "self-update", "uninstall"}
	if !slices.Equal(marked, want) || !slices.Equal(slices.Sorted(maps.Keys(cases)), want) {
		t.Fatalf("marked DryRun: %v, cases: %v, want both %v", marked, slices.Sorted(maps.Keys(cases)), want)
	}

	for _, path := range want {
		t.Run(path, func(t *testing.T) {
			c := cases[path](t)
			before := rawTree(t, c.dirs...)
			if code, out, errs := c.run("--dry-run", "--yes"); code != ExitOK {
				t.Fatalf("dry run: code %d stdout %q stderr %q", code, out, errs)
			}
			after := rawTree(t, c.dirs...)
			all := maps.Clone(before)
			maps.Copy(all, after)
			for p := range all {
				if before[p] != after[p] {
					t.Errorf("--dry-run changed %s: %q -> %q", p, before[p], after[p])
				}
			}
			if code, out, errs := c.run("--yes"); code != ExitOK {
				t.Fatalf("real run: code %d stdout %q stderr %q", code, out, errs)
			}
			if maps.Equal(after, rawTree(t, c.dirs...)) {
				t.Error("the real run changed nothing, so the dry run proves nothing")
			}
		})
	}
}

// TestUnavailableMarks: with every item installed, a command without subcommands answers that it is
// not available yet exactly when it is marked, and then changes nothing. A command with
// subcommands is marked exactly when all below it answer so. A command that says it is gone is marked Gone.
func TestUnavailableMarks(t *testing.T) {
	contentEnv(t)
	// No call may reach codesign, sudo, ssh or a prompt. newFixEnv moves HOME to another temp dir.
	newFixEnv(t, false)
	oldTerminal := fixTerminal
	t.Cleanup(func() { fixTerminal = oldTerminal })
	fixTerminal = func(*cobra.Command) bool { return false }
	// Without a receipt next to the test binary, self-update refuses before any download.
	t.Setenv("GOBIN", "")
	t.Setenv("AGENT_CONFIG_DELEGATED", "")
	home, cwd := paths.FromOS().Home(), t.TempDir()
	t.Chdir(cwd)

	var owners []string
	all := map[string]commands.Command{}
	commands.Walk(func(path string, c commands.Command) {
		all[path] = c
		owners = append(owners, c.Owners...)
	})
	slices.Sort(owners)
	saveInstalls(t, "", slices.Compact(owners)...)

	// answers holds, for each command without subcommands, whether both calls said not available.
	answers := map[string]bool{}
	for _, path := range slices.Sorted(maps.Keys(all)) {
		c := all[path]
		want := "error: `agi " + path + "` is not available yet; it changed nothing\n"
		said := 0
		for _, words := range [][]string{nil, {"x", "y"}} {
			args := append(strings.Fields(path), words...)
			before := rawTree(t, home, cwd)
			var out, errb strings.Builder
			code := executeWith(args, strings.NewReader(""), &out, &errb)
			if c.Unavailable && !maps.Equal(before, rawTree(t, home, cwd)) {
				t.Errorf("%q is marked Unavailable and changed a file", args)
			}
			if gone := strings.Contains(errb.String(), "agi "+path+" is gone: "); words == nil && gone != c.Gone {
				t.Errorf("%q, marked Gone %v: code %d stderr %q", args, c.Gone, code, errb.String())
			}
			if c.Gone && (code != ExitUsage || !maps.Equal(before, rawTree(t, home, cwd))) {
				t.Errorf("%q is marked Gone: code %d, or it changed a file", args, code)
			}
			if len(c.Subs) > 0 {
				continue
			}
			answered := code == ExitFailure && out.Len() == 0 && errb.String() == want
			if answered {
				said++
			}
			if c.Unavailable && !answered || !c.Unavailable && strings.Contains(out.String()+errb.String(), "not available yet") {
				t.Errorf("%q, marked Unavailable %v: code %d stdout %q stderr %q", args, c.Unavailable, code, out.String(), errb.String())
			}
		}
		if len(c.Subs) == 0 {
			answers[path] = said == 2
		}
	}

	for path, c := range all {
		if len(c.Subs) == 0 {
			continue
		}
		every := true
		for leaf, said := range answers {
			if strings.HasPrefix(leaf, path+" ") {
				every = every && said
			}
		}
		if c.Unavailable != every {
			t.Errorf("%s: marked Unavailable %v, but all its subcommands answer not available: %v", path, c.Unavailable, every)
		}
	}
}
