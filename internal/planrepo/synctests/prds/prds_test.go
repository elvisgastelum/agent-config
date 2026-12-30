// Package prds_test has two machines that make, number and remove PRDs through one plan repo.
package prds_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/prd"
)

const (
	dir                = "prds/app/"
	alpha              = dir + "alpha.md"
	beta               = dir + "beta.md"
	gamma              = dir + "gamma.md"
	id1, id2, id3, id4 = "PRD-APP-001", "PRD-APP-002", "PRD-APP-003", "PRD-APP-004"
)

// text is a small PRD that names its own id twice, once in lower case.
func text(name, id, extra string) string {
	return "---\nid: " + id + "\ntitle: " + name + "\nstatus: draft\n---\nThis is " + id + ", also written " + strings.ToLower(id) + ".\n" + extra
}

// inClone does work with the clone locked, as a command of agi does.
func inClone(m *Machine, work func(ctx context.Context) error) error {
	m.Helper()
	m.M.Use()
	ctx, leave, err := m.C.Enter(m.Context())
	if err != nil {
		m.Fatal(err)
	}
	defer leave()
	return work(ctx)
}

func addText(m *Machine, name, content string) error {
	m.Helper()
	return inClone(m, func(ctx context.Context) error { return m.C.AddPage(ctx, name, []byte(content)) })
}

func add(m *Machine, name, id, extra string) {
	m.Helper()
	if err := addText(m, name, text(name, id, extra)); err != nil {
		m.Fatal(err)
	}
}

func idOf(m *Machine, name string) string {
	m.Helper()
	fm, _, err := prd.ParseFrontmatter([]byte(m.Read(name)))
	if err != nil {
		m.Fatalf("%s: %s: %v", m.M.Name, name, err)
	}
	return fm.ID
}

// same checks that both machines hold the pages with these ids and one text, and that nothing is left to do.
func same(t *testing.T, a, b *Machine, ids map[string]string) {
	t.Helper()
	for _, m := range []*Machine{a, b, a} { // a may bring in what b wrote
		m.Command(false, nil)
	}
	for name, id := range ids {
		for _, m := range []*Machine{a, b} {
			if got := idOf(m, name); got != id {
				t.Errorf("%s: %s has the id %q, want %q", m.M.Name, name, got, id)
			}
			if planrepo.HasConflictMarkers(m.Read(name)) {
				t.Errorf("%s: %s is in conflict", m.M.Name, name)
			}
		}
		if a.Read(name) != b.Read(name) {
			t.Errorf("%s differs:\n%s\n%s", name, a.Read(name), b.Read(name))
		}
	}
	a.Clean()
	b.Clean()
	a.Quiet(nil)
	b.Quiet(nil)
}

// TestSameIDAtOnce: b pushes its PRD while the command of a runs, so the page of a takes the next number.
func TestSameIDAtOnce(t *testing.T) {
	_, a, b := Machines(t)
	said := a.Command(false, func() {
		add(a, alpha, id1, "")
		b.Quiet(func() {
			add(b, beta, id1, "")
			b.Write("sprints/roadmap.md", "do "+id1+"\n")
			b.Write(Plan+"tickets/T1.json", `{"title":"`+id1+`"}`+"\n")
		})
		a.M.Use()
	})
	Contains(t, said, alpha+" has the id "+id2+" now: "+beta+" had "+id1+" first", Plan+"tickets/T1.json", "sprints/roadmap.md")
	same(t, a, b, map[string]string{alpha: id2, beta: id1})
	if got := a.Read(alpha); strings.Contains(strings.ToUpper(got), id1) {
		t.Errorf("the old id is left:\n%s", got)
	}
	Contains(t, a.Read(alpha), "This is "+id2+", also written "+id2)
}

func TestRejectedPushIsRetried(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() {
		add(a, alpha, id1, "")
		b.Quiet(func() { b.Write("sprints/roadmap.md", "new\n") })
		a.M.Use()
	})
	b.Quiet(nil)
	if got := b.Read(alpha); got != text(alpha, id1, "") {
		t.Errorf("b has %q", got)
	}
}

func TestIDEditedByHand(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() {
		add(a, alpha, id1, "")
		add(a, beta, id2, "")
		add(a, gamma, id3, "")
	})
	b.Quiet(nil)
	b.Write(beta, strings.Replace(b.Read(beta), "id: "+id2, "id: "+id1, 1))
	Contains(t, b.Command(false, nil), beta+" has the id "+id4+" now: "+alpha+" had "+id1+" first")
	same(t, a, b, map[string]string{alpha: id1, beta: id4, gamma: id3})
}

// TestPushedWithoutAgi: each machine settles alone, and both give the pushed page the same number.
func TestPushedWithoutAgi(t *testing.T) {
	r, a, b := Machines(t)
	if said := a.Command(true, func() { add(a, gamma, id2, "") }); said != "" {
		t.Fatal(said)
	}
	Upstream(r, func(git func(args ...string)) {
		r.A.Write(alpha, text(alpha, id1, ""))
		r.A.Write(beta, text(beta, id1, ""))
		git("add", "-A")
		git("commit", "-q", "-m", "by hand")
	})
	Contains(t, a.Command(true, nil), beta+" has the id "+id2+" now", gamma+" has the id "+id3+" now")
	Contains(t, b.Command(true, nil), beta+" has the id "+id2+" now")
	same(t, a, b, map[string]string{alpha: id1, beta: id2, gamma: id3})
}

func TestTwoUnpushed(t *testing.T) {
	_, a, b := Machines(t)
	said := a.Command(false, func() {
		add(a, alpha, id1, "")
		add(a, beta, id1, "")
	})
	Contains(t, said, beta+" has the id "+id2+" now: "+alpha+" had "+id1+" first")
	b.Quiet(nil) // the first push had the new id already
	if got := idOf(b, beta); got != id2 {
		t.Errorf("b has %q", got)
	}
	same(t, a, b, map[string]string{alpha: id1, beta: id2})
}

func TestConflictAndMalformedPage(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() { add(a, alpha, id1, "one\n") })
	b.Quiet(nil)
	Both(a, b, alpha, text(alpha, id1, "of a\n"), text(alpha, id1, "of b\n"))
	b.Command(false, nil)
	held := b.Read(alpha)
	if !planrepo.HasConflictMarkers(held) {
		t.Fatalf("no conflict:\n%s", held)
	}
	said := b.Command(false, func() {
		if err := addText(b, beta, "---\nid: "+id1+"\ntitle: [\n---\n"); err != nil {
			t.Fatal(err)
		}
	})
	Contains(t, said, beta+" has the id "+id2+" now: "+alpha+" had "+id1+" first")
	if strings.Contains(said, alpha+" has the id") || b.Read(alpha) != held {
		t.Errorf("the page in conflict was touched: %s\n%s", said, b.Read(alpha))
	}
	a.Quiet(nil)
	Contains(t, a.Read(beta), "id: "+id2+"\n")
}

func TestIDThatAgiCannotRewrite(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() { add(a, alpha, id1, "") })
	b.Quiet(nil)
	said := b.Command(false, func() {
		if err := addText(b, beta, "---\nid: \"PRD-APP-\\x30\\x30\\x31\"\n---\n"); err != nil {
			t.Fatal(err)
		}
	})
	Contains(t, said, beta+" has the id "+id1, "agi cannot change it", "the next number is "+id2)
	a.Quiet(nil)
	if got := a.Read(beta); got != "" {
		t.Errorf("the page reached the remote: %q", got)
	}
	b.Write(beta, "---\nid: "+id2+"\n---\n") // the person mends it between two commands
	b.Quiet(nil)
	same(t, a, b, map[string]string{alpha: id1, beta: id2})
}

func TestRemovePage(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() {
		add(a, alpha, id1, "")
		add(a, beta, id2, "")
	})
	b.Quiet(nil)
	remove := func(name string) error {
		return inClone(a, func(ctx context.Context) error {
			_, err := a.C.RemovePage(ctx, name)
			return err
		})
	}
	a.Quiet(func() {
		if err := remove(alpha); err != nil {
			t.Error(err)
		}
	})
	b.Quiet(nil)
	if got := b.Read(alpha); got != "" {
		t.Errorf("b still has %q", got)
	}
	a.Write(beta, "not committed\n")
	if err := remove(beta); err == nil || !strings.Contains(err.Error(), "could not commit yet") {
		t.Errorf("err = %v", err)
	}
	if a.Read(beta) != "not committed\n" {
		t.Error("the text is gone")
	}
}

func TestAddPage(t *testing.T) {
	_, a, b := Machines(t)
	WriteText(t, a.Path(".git/info/exclude"), "*.md\n", 0o644)
	a.Quiet(func() { add(a, alpha, id1, "") })
	b.Quiet(nil)
	if b.Read(alpha) == "" {
		t.Error("an ignored page did not arrive")
	}
	var exists *planrepo.PageExistsError
	for _, name := range []string{alpha, dir + "Alpha.md"} {
		if err := addText(a, name, "x\n"); !errors.As(err, &exists) || exists.Name != alpha {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"notes/x.md", Plan + "tickets/T2.md", "prds/x.md"} {
		if err := addText(a, name, "x\n"); err == nil || !strings.Contains(err.Error(), "cannot be the name of a page") {
			t.Errorf("%s: %v", name, err)
		}
	}
	var secret *planrepo.SecretError
	if err := addText(a, beta, "ghp_"+strings.Repeat("a", 36)+"\n"); !errors.As(err, &secret) {
		t.Errorf("err = %v", err)
	}
	for _, name := range []string{beta, "notes/x.md"} {
		if got := a.Read(name); got != "" {
			t.Errorf("a refused page was written: %s: %q", name, got)
		}
	}
}

// TestPushedWithoutAgiWithGrepConfig: what git grep prints for the person changes no number.
func TestPushedWithoutAgiWithGrepConfig(t *testing.T) {
	r, a, b := Machines(t)
	for _, m := range []*Machine{a, b} {
		m.M.Use()
		m.M.Git("config", "--global", "grep.lineNumber", "true")
		m.M.Git("config", "--global", "grep.column", "true")
	}
	Upstream(r, func(git func(args ...string)) {
		r.A.Write(alpha, text(alpha, id1, ""))
		r.A.Write(beta, text(beta, id1, ""))
		r.A.Write(gamma, text(gamma, id3, ""))
		git("add", "-A")
		git("commit", "-q", "-m", "by hand")
	})
	Contains(t, a.Command(true, nil), beta+" has the id "+id4+" now")
	Contains(t, b.Command(true, nil), beta+" has the id "+id4+" now")
	same(t, a, b, map[string]string{alpha: id1, beta: id4, gamma: id3})
}

// TestPushedOrderWithoutRoots: git log settings of the person change no order, also for files of the first commit.
func TestPushedOrderWithoutRoots(t *testing.T) {
	_, a, _ := Machines(t)
	a.M.Use()
	a.M.Git("config", "--global", "log.showRoot", "false")
	head := strings.TrimSpace(a.Git("commit-tree", "-m", "a first commit with files", "HEAD^{tree}"))
	const first = planrepo.SettingsFile
	place, err := a.C.PushedOrder(a.Context(), head, []string{first})
	if at, there := place[first]; err != nil || !there || at != 0 {
		t.Errorf("%s has the place %v, %v", first, place, err)
	}
}

func TestPushedWithIndentedFrontmatter(t *testing.T) {
	r, a, b := Machines(t)
	indented := "---\n  id: " + id1 + "\n  title: x\n---\nbody\n"
	Upstream(r, func(git func(args ...string)) {
		r.A.Write(alpha, indented)
		r.A.Write(beta, indented)
		git("add", "-A")
		git("commit", "-q", "-m", "by hand")
	})
	Contains(t, a.Command(false, func() { a.Write("sprints/roadmap.md", "unrelated\n") }), beta+" has the id "+id2+" now")
	same(t, a, b, map[string]string{alpha: id1, beta: id2})
	if got := b.Read("sprints/roadmap.md"); got != "unrelated\n" {
		t.Errorf("the unrelated edit did not arrive: %q", got)
	}
}

// editor saves the page name again each time agi is about to replace it, at most times times.
func editor(t *testing.T, m *Machine, name string, times int) (saves *int) {
	saves = new(int)
	planrepo.SetAt(t, func(point, file string) error {
		if point == "replace page" && file == name && *saves < times {
			*saves++
			m.Write(name, m.Read(name)+"saved\n")
		}
		return nil
	})
	return saves
}

func TestEditorSavesWhileAgiGivesAnID(t *testing.T) {
	_, a, b := Machines(t)
	saves := editor(t, a, beta, 1)
	Contains(t, a.Command(false, func() {
		add(a, alpha, id1, "")
		add(a, beta, id1, "")
	}), beta+" has the id "+id2+" now")
	if *saves != 1 {
		t.Fatalf("the editor saved %d times", *saves)
	}
	same(t, a, b, map[string]string{alpha: id1, beta: id2})
	Contains(t, a.Read(beta), "id: "+id2+"\n", "saved\n")
}

func TestEditorKeepsSaving(t *testing.T) {
	_, a, b := Machines(t)
	saves := editor(t, a, beta, 1000)
	Contains(t, a.Command(false, func() {
		add(a, alpha, id1, "")
		add(a, beta, id1, "")
	}), "keep changing")
	if want := text(beta, id1, strings.Repeat("saved\n", *saves)); *saves < 2 || a.Read(beta) != want {
		t.Errorf("after %d saves: %q", *saves, a.Read(beta))
	}
	planrepo.SetAt(t, func(string, string) error { return nil })
	Contains(t, a.Command(false, nil), beta+" has the id "+id2+" now")
	same(t, a, b, map[string]string{alpha: id1, beta: id2})
	if got := strings.Count(b.Read(beta), "saved\n"); got != *saves {
		t.Errorf("%d of %d saved lines arrived", got, *saves)
	}
}

func TestAddPageNextToAFolderThatDiffersInCase(t *testing.T) {
	r, a, b := Machines(t)
	Upstream(r, func(git func(args ...string)) {
		r.A.Write("prds/App/old.md", "old\n")
		git("add", "-A")
		git("commit", "-q", "-m", "by hand")
	})
	a.Quiet(nil)
	err := addText(a, dir+"x.md", text("x", id1, ""))
	if err == nil || !strings.Contains(err.Error(), "the folder prds/App, which differs from prds/app only in case") {
		t.Errorf("err = %v", err)
	}
	// By their real names: on Windows and macOS prds/app is prds/App.
	for in, want := range map[string]string{"prds": "App", "prds/App": "old.md"} {
		entries, err := os.ReadDir(a.Path(in))
		if err != nil || len(entries) != 1 || entries[0].Name() != want {
			t.Errorf("the refused page left something in %s: %v, %v", in, entries, err)
		}
	}
	a.Quiet(func() { a.Write("sprints/roadmap.md", "later\n") })
	b.Quiet(nil)
	if got := b.Read("sprints/roadmap.md"); got != "later\n" {
		t.Errorf("b has %q", got)
	}
}

func TestLongIDDoesNotCount(t *testing.T) {
	_, a, _ := Machines(t)
	long := "PRD-APP-000000000099"
	a.Quiet(func() {
		add(a, alpha, id1, "id: PRD-APP-999999999999\n")
		add(a, beta, long, "")
	})
	a.M.Use()
	if got, err := prd.NextInRepo(a.C.Root, "app"); err != nil || got != id2 {
		t.Errorf("next = %q, %v", got, err)
	}
}

func TestSecretInAPage(t *testing.T) {
	_, a, b := Machines(t)
	value := "hun" + "ter2"
	line := "DB_PASSWORD=" + value + "\n"
	a.Quiet(func() { add(a, alpha, id1, "") })
	b.Quiet(nil)

	a.Quiet(func() {
		a.Write(alpha, text(alpha, id1, "DB_PASSWORD=<x>\n"))
		a.Write("sprints/roadmap.md", line)
		a.Write(Body, a.Read(Body)+line)
	})
	b.Quiet(nil)
	if b.Read(alpha) != a.Read(alpha) || b.Read("sprints/roadmap.md") != line || !strings.Contains(b.Read(Body), line) {
		t.Errorf("a text that is no secret of a PRD did not arrive: %q", b.Read(alpha))
	}

	held := text(alpha, id1, line)
	said := a.Command(false, func() { a.Write(alpha, held) })
	Contains(t, said, alpha, "line 7: .env secret")
	if strings.Contains(said, value) {
		t.Errorf("the value is shown:\n%s", said)
	}
	b.Quiet(nil)
	if strings.Contains(b.Read(alpha), value) {
		t.Error("the secret reached the remote")
	}

	a.M.Use()
	if n, err := a.C.AllowSecrets(a.Context(), a.Path(alpha), Yes); err != nil || n != 1 {
		t.Fatalf("allowed %d: %v", n, err)
	}
	a.Quiet(nil)
	b.Quiet(nil)
	if got := b.Read(alpha); got != held {
		t.Errorf("b has %q", got)
	}

	var secret *planrepo.SecretError
	if err := addText(a, beta, text(beta, id2, "API_TOKEN="+value+"9\n")); !errors.As(err, &secret) || strings.Contains(err.Error(), value) {
		t.Errorf("err = %v", err)
	}
	if got := a.Read(beta); got != "" {
		t.Errorf("a refused page was written: %q", got)
	}

	said = a.Command(false, func() { a.Write(alpha, held+"ghp_"+strings.Repeat("a", 36)+"\n") })
	Contains(t, said, "line 8: GitHub token")
	if n := strings.Count(said, "GitHub token"); n != 1 {
		t.Errorf("the token is named %d times:\n%s", n, said)
	}
}

func TestTwoSecretsInOneLine(t *testing.T) {
	_, a, b := Machines(t)
	token := "AKIA" + strings.Repeat("Q7", 8)
	both := "DB_PASSWORD=" + "hun" + "ter2 # " + token + "\n"
	allowed := filepath.Join(t.TempDir(), "token.md")
	WriteText(t, allowed, token+"\n", 0o644)
	a.Quiet(nil)
	a.M.Use()
	if n, err := a.C.AllowSecrets(a.Context(), allowed, Yes); err != nil || n != 1 {
		t.Fatalf("allowed %d: %v", n, err)
	}
	var secret *planrepo.SecretError
	for _, line := range []string{both, "DB_PASSWORD=" + "!@%^&*() # " + token + "\n"} {
		if err := addText(a, alpha, text(alpha, id1, line)); !errors.As(err, &secret) {
			t.Errorf("an allowed token hides the password beside it: %v", err)
		}
	}

	a.Quiet(func() { add(a, alpha, id1, token+"\n") })
	b.Quiet(nil)
	said := b.Command(false, func() { b.Write(alpha, text(alpha, id1, token+"\n"+both)) })
	Contains(t, said, alpha, "line 8: .env secret")
	if strings.Contains(said, "AWS") {
		t.Errorf("a token that is in the plan repo already is named:\n%s", said)
	}
}

func TestAllowAsksOncePerSecret(t *testing.T) {
	for name, held := range map[string]string{
		"key":     "-----BEGIN " + "RSA PRIVATE KEY-----\n" + strings.Repeat("aB3/", 16) + "\n-----END " + "RSA PRIVATE KEY-----\n",
		"webhook": "https://hooks.slack" + ".com/services/T0" + "AAA/B0" + "AAA/abc123\n",
		"quoted":  "SLACK_WEBHOOK_TOKEN=\"https://hooks.slack" + ".com/services/T0" + "AAA/B0" + "AAA/abc123\"\n",
		"aws":     "the key (" + "AKIA" + strings.Repeat("Q7", 8) + ")\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := Machines(t)
			file := filepath.Join(t.TempDir(), "text.md")
			WriteText(t, file, held, 0o644)
			a.Quiet(nil)
			a.M.Use()
			if n, err := a.C.AllowSecrets(a.Context(), file, Yes); err != nil || n != 1 {
				t.Fatalf("allowed %d: %v", n, err)
			}
			a.Quiet(func() {
				add(a, alpha, id1, held)
				a.Write("sprints/roadmap.md", held)
			})
			b.Quiet(nil)
			if !strings.Contains(b.Read(alpha), held) || b.Read("sprints/roadmap.md") != held {
				t.Error("an allowed text did not arrive")
			}
		})
	}
}
