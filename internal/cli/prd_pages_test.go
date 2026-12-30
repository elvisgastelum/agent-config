package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/products"
)

const prdPlanSettings = `{"format": 1, "minAgiVersion": "0.30.0", "products": [{"id": "app", "name": "The App", ` +
	`"urlTemplate": "https://docs.example.com/{product}/{slug}"}], "hosts": {"git.example.com": "git"}}` + "\n"

// prdMachines is syncMachines with prd installed and a product that has a URL template.
func prdMachines(t *testing.T) (r *planrepotest.Repo, a, b *planrepotest.Code, on func(c *planrepotest.Clone, code *planrepotest.Code)) {
	t.Setenv("CLAUDECODE", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	r = planrepotest.Prepared(t, "prd-pages", func(r *planrepotest.Repo) {
		r.A.Use()
		r.A.Git("pull", "-q", "--ff-only")
		r.A.Write(planrepo.SettingsFile, prdPlanSettings)
		r.A.Commit("settings")
		r.A.Git("push", "-q")
		r.A.Connect(r)
		r.B.Connect(r)
	})
	a, b = r.A.Connect(r), r.B.Connect(r)
	on = func(c *planrepotest.Clone, code *planrepotest.Code) {
		t.Helper()
		c.Use()
		t.Chdir(code.Dir)
	}
	for _, m := range []struct {
		c    *planrepotest.Clone
		code *planrepotest.Code
	}{{r.B, b}, {r.A, a}} {
		on(m.c, m.code)
		saveInstalls(t, "", "prd")
	}
	return r, a, b, on
}

// writeOldProducts writes a products.json that a connected repository must not read, and returns its path.
func writeOldProducts(t *testing.T) string {
	t.Helper()
	path, err := products.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, `{"version":1,"products":[{"id":"old","prd_path":`+jsonQuote(t.TempDir())+`}]}`)
	return path
}

// prdPage is the file of a PRD of the product app in the clone of code.
func prdPage(code *planrepotest.Code, slug string) string {
	return filepath.Join(code.Clone.Root, planrepo.PRDsDir, "app", slug+".md")
}

// newPRD runs prd new and checks the id and file it prints.
func newPRD(t *testing.T, code *planrepotest.Code, id, slug string, title ...string) {
	t.Helper()
	out, _ := mustRun(t, append([]string{"run", "prd", "new", "app", slug}, title...)...)
	if want := id + "\n" + prdPage(code, slug) + "\n"; out != want {
		t.Fatalf("prd new %s: %q, want %q", slug, out, want)
	}
}

func TestProductsListOfAPlanRepo(t *testing.T) {
	_, a, _, _ := prdMachines(t)
	writeOldProducts(t)
	out, errs := mustRun(t, "run", "products", "list", "--json")
	var got struct {
		Path     string `json:"path"`
		PlanRepo string `json:"plan_repo"`
		Product  string `json:"product"`
		Products []struct {
			ID      string `json:"id"`
			PRDPath string `json:"prd_path"`
		} `json:"products"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(a.Clone.Root, planrepo.PRDsDir, "app")
	if errs != "" || got.Path != filepath.Join(a.Clone.Root, planrepo.SettingsFile) || got.PlanRepo != a.Clone.Key ||
		got.Product != "app" || len(got.Products) != 1 || got.Products[0].ID != "app" || got.Products[0].PRDPath != dir {
		t.Errorf("out = %s, err = %q", out, errs)
	}
	out, errs = mustRun(t, "run", "products", "list")
	want := "app  The App\n  prd_path:      " + dir + "\n  url_template:  https://docs.example.com/{product}/{slug}\n"
	if out != want || errs != "" {
		t.Errorf("out = %q, want %q; err = %q", out, want, errs)
	}
}

func TestPrdNewReachesTheOtherMachine(t *testing.T) {
	r, a, b, on := prdMachines(t)
	if out, _ := mustRun(t, "run", "prd", "id", "app"); out != "PRD-APP-001\n" {
		t.Errorf("out = %q", out)
	}
	newPRD(t, a, "PRD-APP-001", "login", `Sign in: the "fast" way`)
	text := readFile(t, prdPage(a, "login"))
	day := time.Now().Format(time.DateOnly)
	for _, want := range []string{"id: PRD-APP-001\n", "product: app\n", "created: " + day + "\n", "updated: " + day + "\n",
		`title: "Sign in: the \"fast\" way"` + "\n", "\n# Sign in: the \"fast\" way\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("the PRD lacks %q:\n%s", want, text)
		}
	}
	on(r.B, b)
	for _, arg := range []string{"PRD-APP-001", "https://docs.example.com/app/login#r1"} {
		if out, _ := mustRun(t, "run", "prd", "find", arg); out != prdPage(b, "login")+"\n" {
			t.Errorf("%s: out = %q", arg, out)
		}
	}
}

// TestPrdNewRace: two machines take the same id at once. The later push gets the next one.
func TestPrdNewRace(t *testing.T) {
	r, a, b, on := prdMachines(t)
	raced := false
	planrepo.SetAt(t, func(point, _ string) error {
		if raced || point != "committed" {
			return nil
		}
		raced = true
		on(r.B, b)
		defer on(r.A, a)
		newPRD(t, b, "PRD-APP-001", "theirs")
		return nil
	})
	out, errs := mustRun(t, "run", "prd", "new", "app", "mine")
	if !raced {
		t.Fatal("nobody raced")
	}
	if out != "PRD-APP-002\n"+prdPage(a, "mine")+"\n" || !strings.Contains(errs, "has the id PRD-APP-002 now") {
		t.Errorf("out = %q, err = %q", out, errs)
	}
	for _, m := range []struct {
		c    *planrepotest.Clone
		code *planrepotest.Code
	}{{r.A, a}, {r.B, b}} {
		on(m.c, m.code)
		mustRun(t, "run", "prd", "find", "PRD-APP-002")
		for _, slug := range []string{"mine", "theirs"} {
			if _, out, _ := run("run", "prd", "check", prdPage(m.code, slug)); strings.Contains(out, "is also the one of") {
				t.Errorf("%s: out = %q", slug, out)
			}
		}
	}
}

func TestPrdCheckFindsADuplicateOffline(t *testing.T) {
	r, a, _, _ := prdMachines(t)
	if err := os.Rename(r.Remote, r.Remote+".away"); err != nil {
		t.Fatal(err)
	}
	newPRD(t, a, "PRD-APP-001", "one")
	newPRD(t, a, "PRD-APP-002", "two")
	file := prdPage(a, "two")
	text := strings.Replace(readFile(t, file), "id: PRD-APP-002\n", "id: PRD-APP-001\n", 1)
	writeFile(t, file, text)
	line := strings.Count(text[:strings.Index(text, "id: PRD-APP-001")], "\n") + 1
	code, out, errs := run("run", "prd", "check", file)
	want := file + ":" + strconv.Itoa(line) + ": the id PRD-APP-001 is also the one of one.md"
	if code != ExitFailure || !strings.Contains(out, want) {
		t.Errorf("code=%d out=%q err=%q, want %q", code, out, errs, want)
	}
}

func TestPrdNewRefuses(t *testing.T) {
	r, a, _, _ := prdMachines(t)
	newPRD(t, a, "PRD-APP-001", "taken")
	token := "ghp_" + strings.Repeat("a", 36)
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"app", "Upper"}, ExitUsage, "the slug"},
		{[]string{"app", "café"}, ExitUsage, "the slug"},
		{[]string{"app", "two words"}, ExitUsage, "the slug"},
		{[]string{"app", "../x"}, ExitUsage, "the slug"},
		{[]string{"app", "con"}, ExitFailure, "cannot be the name of a page"},
		{[]string{"nope", "x"}, ExitUsage, `product "nope" not found`},
		{[]string{"app", "taken"}, ExitFailure, "already; choose another name"},
		{[]string{"app", "x", "two\nlines"}, ExitUsage, "the title must be one line"},
		{[]string{"app", "x", "key " + token}, ExitFailure, "token"},
	} {
		code, out, errs := run(append([]string{"run", "prd", "new"}, c.args...)...)
		if code != c.code || out != "" || !strings.Contains(errs, c.want) || strings.Contains(errs, token) {
			t.Errorf("%q: code=%d out=%q err=%q, want %d %q", c.args, code, out, errs, c.code, c.want)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(prdPage(a, "taken")))
	if err != nil || len(entries) != 1 {
		t.Errorf("the folder holds %v, %v", entries, err)
	}

	r.A.CodeRepo("plain")
	file := writeOldProducts(t)
	before := readFile(t, file)
	code, out, errs := run("run", "prd", "new", "old", "x")
	if code != ExitUsage || out != "" || !strings.Contains(errs, planrepo.ConnectCommand) {
		t.Errorf("unconnected: code=%d out=%q err=%q", code, out, errs)
	}
	if after := readFile(t, file); after != before {
		t.Errorf("products.json changed:\n%s", after)
	}
}

func TestPrdRemove(t *testing.T) {
	r, a, b, on := prdMachines(t)
	newPRD(t, a, "PRD-APP-001", "one")
	newPRD(t, a, "PRD-APP-002", "two")
	newPRD(t, a, "PRD-APP-003", "three")
	writeFile(t, prdPage(a, "three"), readFile(t, prdPage(a, "three"))+"\nSee PRD-APP-001.\n")
	body := filepath.Join(a.Clone.Root, planrepo.PlansDir, "body.md")
	writeFile(t, body, "body\n")
	outside := filepath.Join(t.TempDir(), "outside.md")
	writeFile(t, outside, "text\n")
	for _, c := range []struct {
		arg  string
		code int
		want string
	}{
		{outside, ExitUsage, "is not in the PRD folder"},
		{body, ExitUsage, "is not in the PRD folder"},
		{"PRD-APP-099", ExitFailure, "no PRD with id"},
		{"https://docs.example.com/app/four.md", ExitFailure, "no PRD file for slug"},
	} {
		if code, out, errs := run("run", "prd", "remove", c.arg); code != c.code || out != "" || !strings.Contains(errs, c.want) {
			t.Errorf("%s: code=%d out=%q err=%q", c.arg, code, out, errs)
		}
	}
	for _, f := range []string{body, outside} {
		if _, err := os.Stat(f); err != nil {
			t.Error(err)
		}
	}

	out, _ := mustRun(t, "run", "prd", "remove", "PRD-APP-001")
	for _, want := range []string{"Removed prds/app/one.md. agi removes it for everyone with its next push. git -C " + a.Clone.Root + " show ",
		":prds/app/one.md still shows it.", "These files still name PRD-APP-001: prds/app/three.md"} {
		if !strings.Contains(out, want) {
			t.Errorf("out = %q, want %q", out, want)
		}
	}
	if out, _ := mustRun(t, "run", "prd", "remove", prdPage(a, "two")); !strings.HasPrefix(out, "Removed prds/app/two.md. agi removes it for everyone with its next push. git -C ") {
		t.Errorf("out = %q", out)
	}
	on(r.B, b)
	mustRun(t, "run", "prd", "find", "PRD-APP-003")
	for _, slug := range []string{"one", "two"} {
		if _, err := os.Stat(prdPage(b, slug)); !os.IsNotExist(err) {
			t.Errorf("%s is still on the other machine: %v", slug, err)
		}
	}
}

func TestPrdRemoveOffline(t *testing.T) {
	r, a, _, _ := prdMachines(t)
	newPRD(t, a, "PRD-APP-001", "one")
	if err := os.Rename(r.Remote, r.Remote+".away"); err != nil {
		t.Fatal(err)
	}
	out, _ := mustRun(t, "run", "prd", "remove", "PRD-APP-001")
	if !strings.HasPrefix(out, "Removed prds/app/one.md. agi removes it for everyone with its next push. ") {
		t.Errorf("out = %q", out)
	}
}

// TestPrdRemoveOfAChangedPage: the other machine pushes a change of the page while the command runs.
func TestPrdRemoveOfAChangedPage(t *testing.T) {
	r, a, b, on := prdMachines(t)
	newPRD(t, a, "PRD-APP-001", "one")
	on(r.B, b)
	mustRun(t, "run", "prd", "find", "PRD-APP-001")
	on(r.A, a)
	raced := false
	planrepo.SetAt(t, func(point, _ string) error {
		if raced || point != "committed" {
			return nil
		}
		raced = true
		on(r.B, b)
		defer on(r.A, a)
		writeFile(t, prdPage(b, "one"), readFile(t, prdPage(b, "one"))+"\nchanged\n")
		mustRun(t, "run", "prd", "find", "PRD-APP-001")
		return nil
	})
	code, out, errs := run("run", "prd", "remove", "PRD-APP-001")
	if !raced {
		t.Fatal("nobody raced")
	}
	if code != ExitFailure || out != "" || !strings.Contains(errs, "prds/app/one.md is back") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
	if got := readFile(t, prdPage(a, "one")); !strings.Contains(got, "changed\n") {
		t.Errorf("the page = %q", got)
	}
}

// TestNoCloneNeverReadsProductsJSON: a connected repository without a clone fails, whatever products.json lists.
func TestNoCloneNeverReadsProductsJSON(t *testing.T) {
	_, a, _, _ := prdMachines(t)
	writeOldProducts(t)
	if err := os.RemoveAll(a.Clone.Root); err != nil {
		t.Fatal(err)
	}
	want := (&planrepo.NoCloneError{Key: a.Clone.Key, Root: a.Clone.Root}).Error()
	for _, args := range [][]string{{"run", "products", "list"}, {"run", "prd", "find", "PRD-OLD-001"}} {
		if code, out, errs := run(args...); code != ExitFailure || out != "" || !strings.Contains(errs, want) {
			t.Errorf("%v: code=%d out=%q err=%q, want %q", args, code, out, errs, want)
		}
	}
}
