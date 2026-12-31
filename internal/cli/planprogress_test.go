package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/gitsafe/planttest"
	"github.com/elvisgastelum/agent-config/internal/kaneo"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	"github.com/elvisgastelum/agent-config/internal/progress"
)

type fakeProgressRunner struct {
	lsRemote, gh string
	err          error
	ghErr        error
}

func (f fakeProgressRunner) Run(_ context.Context, _, name string, args ...string) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	if name == "gh" {
		return []byte(f.gh), f.ghErr
	}
	if len(args) > 0 && args[0] == "remote" {
		return []byte("https://github.com/o/r.git\n"), nil
	}
	return []byte(f.lsRemote), nil
}

type fakeProgressLister struct {
	tasks []kaneo.Task
	err   error
}

func (f fakeProgressLister) ListTasks(context.Context, string) ([]kaneo.Task, error) {
	return f.tasks, f.err
}

func useProgressRunner(t *testing.T, r progress.Runner) {
	old := progressRunner
	progressRunner = r
	t.Cleanup(func() { progressRunner = old })
}

func useProgressKaneo(t *testing.T, l progress.TaskLister) {
	old := newProgressKaneo
	newProgressKaneo = func(paths.Paths, string) (progress.TaskLister, error) { return l, nil }
	t.Cleanup(func() { newProgressKaneo = old })
}

func writeSettings(t *testing.T, repo, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(repo, ".plans"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".plans", "settings.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// progressPlan creates the plan "demo" with two tickets: T1 tracked as RIG-1 and T2 untracked.
func progressPlan(t *testing.T, settings string) string {
	t.Helper()
	repo := newPlanEnv(t)
	t.Chdir(repo)
	if settings != "" {
		writeSettings(t, repo, settings)
	}
	if code, _, errs := run("run", "plan", "new", "feat", "demo", "build it", "--project", repo); code != ExitOK {
		t.Fatalf("plan new: %d %q", code, errs)
	}
	planrepotest.OldIDs(t, planstore.Plan{Dir: filepath.Join(repo, ".plans", "12-2026", "demo")})
	for _, q := range []string{
		"INSERT INTO epics (id, title, goal, done_when, position) VALUES ('E1', 't', 'g', 'd', 1)",
		"INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches, status, tracker_id) VALUES ('T1', 'E1', 'First', 'o', 'd', 'P2', 'x', 'todo', 'RIG-1')",
		"INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches, status) VALUES ('T2', 'E1', 'Second', 'o', 'd', 'P2', 'x', 'in_progress')",
	} {
		if code, _, errs := run("run", "query", "--project", repo, q); code != ExitOK {
			t.Fatalf("%s: %d %q", q, code, errs)
		}
	}
	return repo
}

func TestPlanProgressLocal(t *testing.T) {
	repo := progressPlan(t, "")
	code, out, errs := run("run", "plan", "progress", "--project", repo)
	if code != ExitOK || errs != "" {
		t.Fatalf("code=%d err=%q", code, errs)
	}
	want := "plan 12-2026/demo: progress from local\n" +
		"ticket  tracker  title   status       owner  source\n" +
		"------  -------  ------  -----------  -----  ------\n" +
		"T1      RIG-1    First   todo         -      local\n" +
		"T2      -        Second  in_progress  -      local\n"
	if out != want {
		t.Errorf("out:\n%s\nwant:\n%s", out, want)
	}
}

func TestPlanProgressRejectsArguments(t *testing.T) {
	repo := progressPlan(t, "")
	if code, _, errs := run("run", "plan", "progress", "extra", "--project", repo); code != ExitUsage || !strings.Contains(errs, "no arguments") {
		t.Errorf("code=%d err=%q", code, errs)
	}
}

func TestPlanProgressGit(t *testing.T) {
	repo := progressPlan(t, `{"tracking":"git"}`)
	useProgressRunner(t, fakeProgressRunner{
		lsRemote: "abc\trefs/heads/RIG-1/x\n",
		gh:       `[{"number":3,"title":"t","url":"u","state":"MERGED","headRefName":"RIG-1/x","body":"","author":{"login":"alice"}}]`,
	})
	code, out, errs := run("run", "plan", "progress", "--project", repo)
	if code != ExitOK || errs != "" {
		t.Fatalf("code=%d err=%q", code, errs)
	}
	for _, w := range []string{"progress from git", "T1  ", "done", "alice", "git", "T2"} {
		if !strings.Contains(out, w) {
			t.Errorf("out lacks %q:\n%s", w, out)
		}
	}
	if !strings.Contains(out, "todo") {
		t.Errorf("T2 should be todo:\n%s", out)
	}
}

func TestPlanProgressGitUnreachable(t *testing.T) {
	repo := progressPlan(t, `{"tracking":"git"}`)
	useProgressRunner(t, fakeProgressRunner{err: errors.New("gh: not logged in")})
	code, out, errs := run("run", "plan", "progress", "--project", repo)
	if code == ExitOK || out != "" || !strings.Contains(errs, "gh auth login") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
}

func TestPlanProgressGitWithoutGh(t *testing.T) {
	repo := progressPlan(t, `{"tracking":"git"}`)
	useProgressRunner(t, fakeProgressRunner{
		lsRemote: "abc\trefs/heads/RIG-1/x\n",
		ghErr:    fmt.Errorf("gh: %w", exec.ErrNotFound),
	})
	code, out, errs := run("run", "plan", "progress", "--project", repo)
	if code != ExitOK || !strings.Contains(out, "progress from git") || !strings.Contains(out, "in_progress") {
		t.Errorf("code=%d out=%q", code, out)
	}
	if !strings.Contains(errs, "warning: pull request state is missing") || !strings.Contains(errs, "gh auth login") {
		t.Errorf("err=%q", errs)
	}
}

const kaneoSettings = `{"tracking":"kaneo","kaneo":{"url":"https://kaneo.example","project":"p1"}}`

func TestPlanProgressKaneo(t *testing.T) {
	repo := progressPlan(t, kaneoSettings)
	useProgressKaneo(t, fakeProgressLister{tasks: []kaneo.Task{{ID: "k1", Identifier: "RIG-1", Status: "in_progress", AssigneeName: "Ann"}}})
	code, out, errs := run("run", "plan", "progress", "--project", repo)
	if code != ExitOK || errs != "" {
		t.Fatalf("code=%d err=%q", code, errs)
	}
	want := "plan 12-2026/demo: progress from kaneo\n" +
		"ticket  tracker  title   status       owner  source\n" +
		"------  -------  ------  -----------  -----  ------\n" +
		"T1      RIG-1    First   in_progress  Ann    kaneo\n" +
		"T2      -        Second  not tracked  -      local\n"
	if out != want {
		t.Errorf("out:\n%s\nwant:\n%s", out, want)
	}
}

func TestPlanProgressKaneoBadURL(t *testing.T) {
	repo := progressPlan(t, kaneoSettings)
	old := newProgressKaneo
	newProgressKaneo = func(paths.Paths, string) (progress.TaskLister, error) { return nil, errors.New("bad url") }
	t.Cleanup(func() { newProgressKaneo = old })
	code, out, errs := run("run", "plan", "progress", "--project", repo)
	if code != ExitFailure || out != "" || !strings.Contains(errs, "kaneo.url") || !strings.Contains(errs, "source unreachable") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
}

func TestPlanProgressKaneoNoToken(t *testing.T) {
	repo := progressPlan(t, kaneoSettings)
	useProgressKaneo(t, fakeProgressLister{err: fmt.Errorf("list: %w", kaneo.ErrNoToken)})
	code, out, errs := run("run", "plan", "progress", "--project", repo)
	if code == ExitOK || out != "" || !strings.Contains(errs, "Configuration screen") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
}

func TestPlanProgressWritesNothing(t *testing.T) {
	repo := progressPlan(t, "")
	snap := func() map[string]string {
		m := map[string]string{}
		_ = filepath.Walk(filepath.Join(repo, ".plans"), func(p string, fi os.FileInfo, err error) error {
			if err == nil && !fi.IsDir() {
				b, _ := os.ReadFile(p)
				m[p] = string(b)
			}
			return nil
		})
		return m
	}
	before := snap()
	if code, _, errs := run("run", "plan", "progress", "--project", repo); code != ExitOK {
		t.Fatalf("code=%d err=%q", code, errs)
	}
	after := snap()
	if len(before) != len(after) {
		t.Fatalf("files before %d, after %d", len(before), len(after))
	}
	for p, b := range before {
		if after[p] != b {
			t.Errorf("%s changed", p)
		}
	}
}

// TestPlanProgressPlanted: agi run plan progress in a repository under .plans/ that has a plan of its own
// reads the project's plan, and no program of that repository runs.
func TestPlanProgressPlanted(t *testing.T) {
	for _, kind := range planttest.Kinds {
		t.Run(kind, func(t *testing.T) {
			repo := progressPlan(t, `{"tracking":"git"}`)
			planted := filepath.Join(repo, ".plans", "x")
			marker := planttest.Plant(t, planted, kind)
			if err := os.CopyFS(filepath.Join(planted, ".plans", "12-2026"), os.DirFS(filepath.Join(repo, ".plans", "12-2026"))); err != nil {
				t.Fatal(err)
			}
			writeSettings(t, planted, `{"tracking":"git"}`)
			t.Chdir(planted)
			for _, args := range [][]string{{"run", "plan", "progress"}, {"run", "plan", "progress", "--project", planted}, {"run", "query", "SELECT id FROM tickets"}} {
				// The project has no origin, so progress fails before it starts gh.
				code, out, errs := run(args...)
				if args[1] == "plan" && (code != ExitFailure || !strings.Contains(errs, "git ls-remote")) {
					t.Errorf("%v: code=%d out=%q err=%q", args, code, out, errs)
				}
				if args[1] == "query" && (code != ExitOK || !strings.Contains(out, "T1")) {
					t.Errorf("%v: code=%d out=%q err=%q", args, code, out, errs)
				}
			}
			if planttest.Ran(marker) {
				t.Error("the planted program ran")
			}
		})
	}
}

// TestPlanProgressInTheOrderTheyWereMade: a readable id does not say it.
func TestPlanProgressInTheOrderTheyWereMade(t *testing.T) {
	inEmptyRepo(t)
	mustRun(t, "run", "plan", "new", "feat", "rag", "build it")
	var made []string
	for range 6 {
		made = append(made, addRecord(t, "INSERT INTO tickets (title, outcome, done_when, size, touches) VALUES ('t', 'o', 'd', 'P1', 'x')"))
	}
	out, _ := mustRun(t, "run", "plan", "progress")
	if got := regexp.MustCompile(`RAG-\w+`).FindAllString(out, -1); !slices.Equal(got, made) {
		t.Errorf("tickets = %v, want %v", got, made)
	}
}
