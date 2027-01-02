package provider

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// fakeForge is the repository on a server. The runner of a tool translates its calls to it.
type fakeForge struct {
	path   string // owner/name
	pulls  []fakePull
	writes int
}

type fakePull struct {
	Number      int
	State       string // StateOpen, StateClosed or StateMerged
	Head, Base  string
	Title, Body string
	MergeCommit string // of an open one: the test merge of the server
	Fork        bool   // the head branch is in a fork
}

func (f *fakeForge) open(head, base, title, body string) fakePull {
	number := 1
	for _, p := range f.pulls {
		number = max(number, p.Number+1)
	}
	p := fakePull{Number: number, State: StateOpen, Head: head, Base: base, Title: title, Body: body}
	f.pulls = append(f.pulls, p)
	f.writes++
	return p
}

// originRunner answers `git remote get-url origin` with url and leaves the rest to the tool.
type originRunner struct {
	InputRunner
	url string
}

func (o originRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	if name == "git" && reflect.DeepEqual(args, []string{"remote", "get-url", "origin"}) {
		return []byte(o.url + "\n"), nil
	}
	return o.InputRunner.Run(ctx, dir, name, args...)
}

const (
	hostileTitle = "say \"hi\" $(x) `y` 'z' -- ñ 漢"
	hostileBody  = "line one\n\"two\" $(x) `x` ✓\n\n--flag @file"
	mergeSHA     = "0123456789abcdef0123456789abcdef01234567"
)

func inBlock(text string) string { return blockStart + "\n" + text + "\n" + blockEnd }

// testForgeContract is what every Publisher does, seen through Forge.
func testForgeContract(t *testing.T, newRunner func(*fakeForge) InputRunner, originURL string, kind planrepo.Provider) {
	ctx := context.Background()
	connected := func(t *testing.T, model *fakeForge) *Forge {
		t.Helper()
		f, err := Connect(ctx, originRunner{newRunner(model), originURL}, t.TempDir(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if f.Kind != kind || f.Tool != tools[kind].Name {
			t.Fatalf("forge = %+v", f)
		}
		return f
	}
	find := func(t *testing.T, f *Forge, head string) *PR {
		t.Helper()
		pr, err := f.Find(ctx, head)
		if err != nil {
			t.Fatal(err)
		}
		return pr
	}
	model := func(pulls ...fakePull) *fakeForge { return &fakeForge{path: "o/r", pulls: pulls} }

	t.Run("none", func(t *testing.T) {
		m := model(fakePull{Number: 1, State: StateOpen, Head: "other", Base: "main"})
		if pr := find(t, connected(t, m), "feature/x"); pr != nil {
			t.Errorf("pr = %+v", pr)
		}
	})

	t.Run("newest and base", func(t *testing.T) {
		m := model(
			fakePull{Number: 2, State: StateClosed, Head: "feature/x", Base: "main"},
			fakePull{Number: 7, State: StateOpen, Head: "feature/x", Base: "release"},
			fakePull{Number: 5, State: StateClosed, Head: "feature/x", Base: "main"},
		)
		pr := find(t, connected(t, m), "feature/x")
		if pr == nil || pr.Number != 7 || pr.BaseRefName != "release" || pr.HeadRefName != "feature/x" || pr.URL == "" {
			t.Errorf("pr = %+v", pr)
		}
	})

	t.Run("states", func(t *testing.T) {
		for _, tc := range []struct{ state, commit string }{
			{StateOpen, ""},
			{StateClosed, ""},
			{StateMerged, mergeSHA},
		} {
			m := model(fakePull{Number: 1, State: tc.state, Head: "x", Base: "main", MergeCommit: mergeSHA})
			pr := find(t, connected(t, m), "x")
			if pr == nil || pr.State != tc.state || pr.MergeCommit != tc.commit {
				t.Errorf("%s: pr = %+v", tc.state, pr)
			}
		}
	})

	t.Run("fork ignored", func(t *testing.T) {
		m := model(
			fakePull{Number: 1, State: StateOpen, Head: "x", Base: "main"},
			fakePull{Number: 2, State: StateOpen, Head: "x", Base: "main", Fork: true},
		)
		if pr := find(t, connected(t, m), "x"); pr == nil || pr.Number != 1 {
			t.Errorf("pr = %+v", pr)
		}
	})

	t.Run("open", func(t *testing.T) {
		m := model()
		pr, err := connected(t, m).Open(ctx, NewPR{Head: "x", Base: "main", Title: hostileTitle, Body: hostileBody})
		if err != nil || pr.Number != 1 || pr.URL == "" || pr.State != StateOpen {
			t.Fatalf("pr=%+v err=%v", pr, err)
		}
		want := []fakePull{{Number: 1, State: StateOpen, Head: "x", Base: "main", Title: hostileTitle, Body: inBlock(hostileBody)}}
		if !reflect.DeepEqual(m.pulls, want) {
			t.Errorf("pulls = %+v", m.pulls)
		}
	})

	t.Run("open refuses", func(t *testing.T) {
		m := model()
		f := connected(t, m)
		for _, n := range []NewPR{
			{Base: "main", Title: "t"},
			{Head: "x", Title: "t"},
			{Head: "x", Base: "main"},
			{Head: "x", Base: "main", Title: "t", Body: "a " + blockStart},
			{Head: "x", Base: "main", Title: "t", Body: blockEnd},
		} {
			if _, err := f.Open(ctx, n); err == nil {
				t.Errorf("opened %+v", n)
			}
		}
		if m.writes != 0 {
			t.Errorf("writes = %d", m.writes)
		}
	})

	for _, tc := range []struct {
		name, body, text, want string
		updated                bool
		writes                 int
	}{
		{"replace", "intro\n" + inBlock("old") + "\noutro\n", hostileBody,
			"intro\n" + inBlock(hostileBody) + "\noutro\n", true, 1},
		{"CRLF", "intro\r\n" + blockStart + "\r\nold\r\n" + blockEnd + "\r\noutro", "new\ntext",
			"intro\r\n" + blockStart + "\r\nnew\r\ntext\r\n" + blockEnd + "\r\noutro", true, 1},
		{"same", "a\n" + inBlock("one\ntwo"), "one\ntwo", "a\n" + inBlock("one\ntwo"), true, 0},
		{"same with CRLF", blockStart + "\r\none\r\ntwo\r\n" + blockEnd, "one\ntwo",
			blockStart + "\r\none\r\ntwo\r\n" + blockEnd, true, 0},
		{"no block", "hand written", "new", "hand written", false, 0},
		{"two blocks", inBlock("a") + "\n" + inBlock("b"), "new", inBlock("a") + "\n" + inBlock("b"), false, 0},
		{"no end", blockStart + "\nold", "new", blockStart + "\nold", false, 0},
		{"reversed", blockEnd + "\n" + blockStart, "new", blockEnd + "\n" + blockStart, false, 0},
	} {
		t.Run("update "+tc.name, func(t *testing.T) {
			m := model(fakePull{Number: 3, State: StateOpen, Head: "x", Base: "main", Title: "edited title", Body: tc.body})
			updated, err := connected(t, m).UpdateBody(ctx, PR{Number: 3, HeadRefName: "x", Title: "old title"}, tc.text)
			if err != nil || updated != tc.updated {
				t.Fatalf("updated=%v err=%v", updated, err)
			}
			if got := m.pulls[0]; got.Body != tc.want || got.Title != "edited title" || m.writes != tc.writes {
				t.Errorf("pull = %+v, writes = %d", got, m.writes)
			}
		})
	}

	t.Run("update refuses", func(t *testing.T) {
		m := model(fakePull{Number: 3, State: StateOpen, Head: "x", Base: "main", Body: inBlock("old")})
		f := connected(t, m)
		for _, tc := range []struct {
			pr   PR
			text string
		}{
			{PR{Number: 2, HeadRefName: "x"}, "new"},
			{PR{Number: 3, HeadRefName: "gone"}, "new"},
			{PR{Number: 3, HeadRefName: "x"}, blockEnd},
		} {
			updated, err := f.UpdateBody(ctx, tc.pr, tc.text)
			var u Unavailable
			if err == nil || updated || errors.As(err, &u) || strings.Contains(err.Error(), "\n") {
				t.Errorf("%+v: updated=%v err=%v", tc, updated, err)
			}
		}
		if m.writes != 0 {
			t.Errorf("writes = %d", m.writes)
		}
	})
}
