package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// TestPlanRepoCommandsAndGuard: in a connected repo the commands write the plan to the managed clone,
// and the planning guard, run as the hook is, allows a body file there and no other file.
func TestPlanRepoCommandsAndGuard(t *testing.T) {
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	saveInstalls(t, "", "planning")
	must := func(args ...string) (out, errs string) {
		t.Helper()
		exit, out, errs := run(args...)
		if exit != ExitOK {
			t.Fatalf("%v: code=%d err=%q", args, exit, errs)
		}
		return out, errs
	}
	useProgressRunner(t, fakeProgressRunner{gh: "[]"})
	out, _ := must("run", "plan", "new", "feat", "demo", "build it")
	var dir string
	if entries, err := filepath.Glob(filepath.Join(code.Clone.Plans, "*", "demo", "plan.json")); err != nil || len(entries) != 1 {
		t.Fatalf("no plan in the clone: %v, %v\n%s", entries, err, out)
	} else {
		dir = filepath.Dir(entries[0])
	}
	must("run", "query", "INSERT INTO tickets (id, epic_id, kind, title, outcome, done_when, size, touches) VALUES ('T1', NULL, 'story', 'One', 'o', 'd', 'P1', 'x')")
	body := filepath.Join(dir, "tickets", "T1.md")

	transcript := filepath.Join(t.TempDir(), "transcript.jsonl")
	line := `{"type":"user","message":{"role":"user","content":"<command-name>/planning</command-name>"}}` + "\n"
	if err := os.WriteFile(transcript, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	guard := func(tool string, input map[string]any) string {
		t.Helper()
		data, err := json.Marshal(map[string]any{"tool_name": tool, "tool_input": input, "cwd": code.Dir, "transcript_path": transcript})
		if err != nil {
			t.Fatal(err)
		}
		withStdin(t, string(data))
		_, out, _ := run("run", "hook", "planning-guard")
		return out
	}
	if out := guard("Write", map[string]any{"file_path": body}); out != "" {
		t.Errorf("the body was denied: %s", out)
	}
	if out := guard("Write", map[string]any{"file_path": filepath.Join(dir, "tickets", "T1.json")}); !strings.Contains(out, "deny") {
		t.Errorf("a record was not denied: %q", out)
	}
	if out := guard("Bash", map[string]any{"command": `agi run query "UPDATE tickets SET title = 'Two'"`}); out != "" {
		t.Errorf("a query was denied: %s", out)
	}
	// What the guard let through is what the commands read.
	if err := os.WriteFile(body, []byte("# From a file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _ := must("run", "query", "SELECT body FROM tickets"); !strings.Contains(out, "From a file") {
		t.Errorf("body = %s", out)
	}

	// The kind of git server comes from the hosts of the plan repo: plain git, so gh is not asked.
	settings := filepath.Join(code.Dir, ".plans", "settings.json")
	text, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	tracked := strings.Replace(string(text), "{", `{"tracking": "git", `, 1)
	if err := os.WriteFile(settings, []byte(tracked), 0o644); err != nil {
		t.Fatal(err)
	}
	hosts := strings.Replace(planrepotest.Settings, "git.example.com", "github.com", 1) // the origin of the fake runner
	if err := os.WriteFile(filepath.Join(code.Clone.Root, "plan-repo.json"), []byte(hosts), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, errs := must("run", "plan", "progress"); !strings.Contains(errs, "github.com is set to plain git") {
		t.Errorf("progress: err = %q", errs)
	}

	// The same plan in .plans is named, once the plan is used.
	id := filepath.Base(filepath.Dir(dir)) + "/demo"
	local := filepath.Join(code.Dir, ".plans", filepath.FromSlash(id))
	if err := os.CopyFS(local, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	if _, errs := must("run", "query", "SELECT 1"); !strings.Contains(errs, "warning: plan "+id+" is in the plan repo git.example.com/team/plans") {
		t.Errorf("err = %q", errs)
	}

	if err := os.RemoveAll(code.Clone.Home); err != nil {
		t.Fatal(err)
	}
	if exit, _, errs := run("run", "query", "SELECT 1"); exit == ExitOK || !strings.Contains(errs, "no clone of it yet") {
		t.Errorf("without the clone: code=%d err=%q", exit, errs)
	}
}
