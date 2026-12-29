package progress

import (
	"context"
	"errors"
	"fmt"
	"os"
	osexec "os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/provider"
)

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := osexec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com",
		"-c", "init.defaultBranch=main", "-c", "init.templateDir=", "-c", "commit.gpgsign=false"}, args...)
	cmd := osexec.Command("git", full...)
	cmd.Dir = dir
	var env []string
	for _, kv := range paths.FromOS().Environ() {
		switch strings.ToUpper(strings.SplitN(kv, "=", 2)[0]) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE":
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

type call struct {
	dir  string
	name string
	args []string
}

// fakeRunner answers gh with canned output and runs git for real.
type fakeRunner struct {
	ghOut string
	ghErr error
	calls []call
}

func (f *fakeRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, call{dir: dir, name: name, args: args})
	if name == "gh" {
		if f.ghErr != nil {
			return nil, f.ghErr
		}
		return []byte(f.ghOut), nil
	}
	return provider.ExecRunner{}.Run(ctx, dir, name, args...)
}

func (f *fakeRunner) count(name string) int {
	n := 0
	for _, c := range f.calls {
		if c.name == name {
			n++
		}
	}
	return n
}

func newRemoteRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	gitCmd(t, root, "init", "--bare", "origin.git")
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, work, "init")
	if err := os.WriteFile(filepath.Join(work, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, work, "add", "f.txt")
	gitCmd(t, work, "commit", "-m", "init")
	gitCmd(t, work, "remote", "add", "origin", filepath.Join(root, "origin.git"))
	for _, b := range []string{"RIG-148/progress-from-git", "RIG-1480/other", "T3/store-ticket", "feature/unrelated"} {
		gitCmd(t, work, "branch", b)
	}
	gitCmd(t, work, "push", "origin", "main", "RIG-148/progress-from-git", "RIG-1480/other",
		"T3/store-ticket", "feature/unrelated")
	t.Chdir(work)
	return work
}

const ghJSON = `[
 {"number":7,"title":"Progress","url":"https://example.com/pull/7","state":"OPEN","headRefName":"RIG-148/progress-from-git","body":"hi","author":{"login":"alice"},"isDraft":true},
 {"number":8,"title":"Store","url":"https://example.com/pull/8","state":"MERGED","headRefName":"T3/store-ticket","body":"","author":{"login":"bob"},"isDraft":false}
]`

func TestRead(t *testing.T) {
	work := newRemoteRepo(t)
	f := &fakeRunner{ghOut: ghJSON}
	got, err := Read(context.Background(), f, work, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	sha := regexp.MustCompile(`^[0-9a-f]{40}$`)
	for _, b := range got.Branches {
		names = append(names, b.Name)
		if !sha.MatchString(b.SHA) {
			t.Errorf("branch %s: bad sha %q", b.Name, b.SHA)
		}
	}
	want := []string{"RIG-148/progress-from-git", "RIG-1480/other", "T3/store-ticket", "feature/unrelated", "main"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("branches = %v, want %v", names, want)
	}
	if len(got.PRs) != 2 {
		t.Fatalf("PRs = %d, want 2", len(got.PRs))
	}
	p := got.PRs[0]
	if p.Number != 7 || p.Author != "alice" || !p.IsDraft || p.State != "OPEN" ||
		p.HeadRefName != "RIG-148/progress-from-git" || p.URL == "" || p.Title != "Progress" || p.Body != "hi" {
		t.Errorf("PR 0 = %+v", p)
	}
	if got.PRs[1].State != "MERGED" || got.PRs[1].Author != "bob" || got.PRs[1].IsDraft {
		t.Errorf("PR 1 = %+v", got.PRs[1])
	}
	if f.count("git") != 2 || f.count("gh") != 1 || len(f.calls) != 3 {
		t.Fatalf("calls = %+v", f.calls)
	}
	var gitArgs [][]string
	for _, c := range f.calls {
		if c.dir != work {
			t.Errorf("%s dir = %q, want %q", c.name, c.dir, work)
		}
		switch c.name {
		case "git":
			gitArgs = append(gitArgs, c.args)
		case "gh":
			if len(c.args) < 2 || c.args[0] != "pr" || c.args[1] != "list" {
				t.Errorf("gh args = %v", c.args)
			}
		}
	}
	wantGit := [][]string{{"ls-remote", "--heads", "origin"}, {"remote", "get-url", "origin"}}
	if !reflect.DeepEqual(gitArgs, wantGit) {
		t.Errorf("git args = %v, want %v", gitArgs, wantGit)
	}
}

func TestReadErrors(t *testing.T) {
	work := newRemoteRepo(t)
	ghFail := errors.New("gh boom")
	_, err := Read(context.Background(), &fakeRunner{ghErr: ghFail}, work, nil)
	if err == nil || !errors.Is(err, ghFail) || !strings.Contains(err.Error(), "progress: gh pr list") {
		t.Errorf("gh error = %v", err)
	}
	_, err = Read(context.Background(), &fakeRunner{ghOut: "not json"}, work, nil)
	if err == nil || !strings.Contains(err.Error(), "progress: parse gh pr list") {
		t.Errorf("parse error = %v", err)
	}
	bare := t.TempDir()
	gitCmd(t, bare, "init")
	_, err = Read(context.Background(), &fakeRunner{ghOut: "[]"}, bare, nil)
	if err == nil || !strings.Contains(err.Error(), "progress: git ls-remote") {
		t.Errorf("no origin error = %v", err)
	}
}

func TestReadGitRemote(t *testing.T) {
	work := newRemoteRepo(t)
	tickets := []StoreTicket{{ID: "T1", TrackerID: "RIG-148"}, {ID: "T2", TrackerID: "T3"}, {ID: "T9"}}
	for _, tc := range []struct {
		name    string
		runner  *fakeRunner
		missing bool
		status  []string
		owner   []string
	}{
		{"github", &fakeRunner{ghOut: ghJSON}, false,
			[]string{StatusInProgress, StatusDone, StatusTodo}, []string{"alice", "bob", NoOwner}},
		{"plain git", &fakeRunner{ghErr: fmt.Errorf("gh: %w", osexec.ErrNotFound)}, true,
			[]string{StatusInProgress, StatusInProgress, StatusTodo}, []string{NoOwner, NoOwner, NoOwner}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, missing, err := ReadGit(context.Background(), tc.runner, work, nil, "12-2026/demo", tickets)
			if err != nil {
				t.Fatal(err)
			}
			if (missing != "") != tc.missing {
				t.Errorf("missing = %q", missing)
			}
			var status, owner []string
			for _, r := range rows {
				status = append(status, r.Status)
				owner = append(owner, r.Owner.Display())
			}
			if !reflect.DeepEqual(status, tc.status) || !reflect.DeepEqual(owner, tc.owner) {
				t.Errorf("status = %v owner = %v, want %v %v", status, owner, tc.status, tc.owner)
			}
		})
	}
	t.Run("gh failure", func(t *testing.T) {
		rows, _, err := ReadGit(context.Background(), &fakeRunner{ghErr: errors.New("gh: boom")}, work, nil, "12-2026/demo", tickets)
		if rows != nil || !errors.Is(err, ErrSourceUnreachable) || !strings.Contains(err.Error(), "gh: boom") {
			t.Errorf("rows = %v err = %v", rows, err)
		}
	})
}

func TestMatchTickets(t *testing.T) {
	const plan = "12-2026/demo"
	remote := Remote{
		Branches: []Branch{
			{Name: "RIG-148/progress-from-git", SHA: "a"},
			{Name: "RIG-1480/other", SHA: "b"},
			{Name: "T3/store-ticket", SHA: "c"},
			{Name: "feature/unrelated", SHA: "d"},
		},
		PRs: []PR{
			{Number: 1, HeadRefName: "RIG-148/progress-from-git"},
			{Number: 2, HeadRefName: "T3/store-ticket", Body: "Plan: T3 — Store ticket (.plans/12-2026/demo/plan.sqlite)"},
			{Number: 3, HeadRefName: "T3/store-ticket", Body: "no plan line here"},
			{Number: 4, HeadRefName: "misc", Body: "text\nPlan: T3 — Store ticket (.plans/12-2026/demo/plan.sqlite)\n"},
			{Number: 5, HeadRefName: "misc", Body: "Plan: T3 — Store ticket (/home/x/repo/.plans/12-2026/demo/plan.sqlite)"},
			{Number: 6, HeadRefName: "misc", Body: "intro\r\nPlan: T3 — Store ticket (.plans/12-2026/demo/plan.sqlite)\r\nmore\r\n"},
			{Number: 7, HeadRefName: "T3/x", Body: "Plan: T9 — Other (.plans/12-2026/demo/plan.sqlite)"},
		},
	}
	nums := func(prs []PR) []int {
		var n []int
		for _, p := range prs {
			n = append(n, p.Number)
		}
		return n
	}
	names := func(bs []Branch) []string {
		var n []string
		for _, b := range bs {
			n = append(n, b.Name)
		}
		return n
	}
	tests := []struct {
		name     string
		plan     string
		ticket   Ticket
		branches []string
		prs      []int
	}{
		{"tracked", plan, Ticket{ID: "T1", TrackerID: "RIG-148"}, []string{"RIG-148/progress-from-git"}, []int{1}},
		{"store ticket", plan, Ticket{ID: "T3"}, []string{"T3/store-ticket"}, []int{2, 4, 5, 6, 7}},
		{"other plan", "11-2026/other", Ticket{ID: "T3"}, []string{"T3/store-ticket"}, nil},
		{"empty plan", "", Ticket{ID: "T3"}, []string{"T3/store-ticket"}, nil},
		{"no matches", plan, Ticket{ID: "T9"}, nil, []int{7}},
		{"nothing at all", plan, Ticket{ID: "Z1", TrackerID: "ZZ-1"}, nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := MatchTickets(tc.plan, []Ticket{tc.ticket}, remote)
			if len(got) != 1 {
				t.Fatalf("matches = %d", len(got))
			}
			if !reflect.DeepEqual(names(got[0].Branches), tc.branches) {
				t.Errorf("branches = %v, want %v", names(got[0].Branches), tc.branches)
			}
			if !reflect.DeepEqual(nums(got[0].PRs), tc.prs) {
				t.Errorf("prs = %v, want %v", nums(got[0].PRs), tc.prs)
			}
		})
	}

	t.Run("store ticket without plan line", func(t *testing.T) {
		got := MatchTickets(plan, []Ticket{{ID: "T3"}}, Remote{PRs: []PR{remote.PRs[2]}})
		if got[0].PRs != nil || got[0].Branches != nil {
			t.Errorf("got %+v, want nil slices", got[0])
		}
	})
	t.Run("order", func(t *testing.T) {
		in := []Ticket{{ID: "T3"}, {ID: "T1", TrackerID: "RIG-148"}, {ID: "T0"}}
		got := MatchTickets(plan, in, remote)
		for i, m := range got {
			if m.Ticket != in[i] {
				t.Errorf("match %d ticket = %+v, want %+v", i, m.Ticket, in[i])
			}
		}
	})
}

func TestBranchMatches(t *testing.T) {
	tests := []struct {
		name, key string
		want      bool
	}{
		{"RIG-148", "RIG-148", true},
		{"RIG-148/x", "RIG-148", true},
		{"RIG-1480/x", "RIG-148", false},
		{"rig-148/x", "RIG-148", false},
		{"RIG-148", "", false},
		{"", "", false},
	}
	for _, tc := range tests {
		if got := branchMatches(tc.name, tc.key); got != tc.want {
			t.Errorf("branchMatches(%q, %q) = %v", tc.name, tc.key, got)
		}
	}
}

func TestTicket(t *testing.T) {
	if k := (Ticket{ID: "T1", TrackerID: " RIG-1 "}).Key(); k != "RIG-1" {
		t.Errorf("Key = %q", k)
	}
	if k := (Ticket{ID: "T1", TrackerID: "  "}).Key(); k != "T1" {
		t.Errorf("Key = %q", k)
	}
	if (Ticket{ID: "T1", TrackerID: " "}).Tracked() || !(Ticket{TrackerID: "A-1"}).Tracked() {
		t.Error("Tracked wrong")
	}
}

func TestParsePlanLine(t *testing.T) {
	tests := []struct {
		name, body string
		id, dir    string
		ok         bool
	}{
		{"plain", "Plan: T3 — Store ticket (.plans/12-2026/demo/plan.sqlite)", "T3", ".plans/12-2026/demo", true},
		{"crlf", "a\r\nPlan: T3 — x (.plans/12-2026/demo/plan.sqlite)\r\n", "T3", ".plans/12-2026/demo", true},
		{"absolute", "Plan: T3 — x (/home/x/.plans/12-2026/demo/plan.sqlite)", "T3", "/home/x/.plans/12-2026/demo", true},
		{"backslashes", `Plan: T3 — x (C:\r\.plans\12-2026\demo\plan.sqlite)`, "T3", "C:/r/.plans/12-2026/demo", true},
		{"parens in title", "Plan: T3 — fix (thing) (.plans/12-2026/demo/plan.sqlite)", "T3", ".plans/12-2026/demo", true},
		{"no parentheses", "Plan: T3 — x", "", "", false},
		{"no id", "Plan:", "", "", false},
		{"no line", "nothing", "", "", false},
		{"empty parens", "Plan: T3 — x ()", "", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			id, dir, ok := parsePlanLine(tc.body)
			if id != tc.id || dir != tc.dir || ok != tc.ok {
				t.Errorf("got (%q, %q, %v), want (%q, %q, %v)", id, dir, ok, tc.id, tc.dir, tc.ok)
			}
		})
	}
}
