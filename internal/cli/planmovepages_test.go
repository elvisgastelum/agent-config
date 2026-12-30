package cli

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// oldPages makes a products.json with the products app and shop, and a company folder, all in one git checkout.
func oldPages(t *testing.T, r *planrepotest.Repo) (dir string) {
	t.Helper()
	saveInstalls(t, "", "prd", "planning")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir = r.A.CodeRepo("gueyp")
	defer t.Chdir(wd)
	for name, text := range map[string]string{
		"app/login.md":                  oldPRD("PRD-APP-001", "Log in"),
		"app/README.md":                 "# About\n",
		"app/draft.md":                  oldPRD("PRD-APP-009", "Mine"),
		"shop/cart.md":                  oldPRD("PRD-SHOP-001", "Cart"),
		"shop/img/a.png":                "x",
		"company/sprint-2026-01.md":     "---\nvelocity_done: 3\n---\n",
		"company/roadmap.md":            "# Roadmap\n",
		"company/budget.md":             "secret plans\n",
		".gitignore":                    "app/draft.md\n",
		"company/sprint-2026-pilot.md":  "pilot\n",
		"company/old/sprint-2020-01.md": "old\n",
	} {
		planrepotest.WriteText(t, filepath.Join(dir, filepath.FromSlash(name)), text, 0o644)
	}
	r.A.Git("-C", dir, "add", ".")
	r.A.Git("-C", dir, "commit", "-q", "-m", "pages")
	saveOldProducts(t, products.File{
		Products: []products.Product{
			{ID: "app", Name: "Another name", PRDPath: filepath.Join(dir, "app"), URLTemplate: "https://docs.example.com/{product}/{slug}", SaaSDefault: "n/a"},
			{ID: "shop", Name: "Shop", PRDPath: filepath.Join(dir, "shop"), URLTemplate: "https://shop.example.com/{slug}/a&b"},
		},
		Company: &products.Company{Path: filepath.Join(dir, "company"), URLTemplate: "https://docs.example.com/{slug}"},
	})
	return dir
}

func saveOldProducts(t *testing.T, f products.File) {
	t.Helper()
	path, err := products.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	saveProducts(t, path, &f)
}

func oldPRD(id, title string) string {
	return "---\nid: " + id + "\ntitle: " + title + "\nstatus: ready\n---\n\n# " + title + "\n"
}

// sameNames gives app the name in products.json that it has in the plan repo, so that nothing differs.
func sameNames(t *testing.T, r *planrepotest.Repo) {
	t.Helper()
	path, err := products.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, strings.Replace(readFile(t, path), `"Another name"`, `"The App"`, 1))
}

func TestPlanMovePages(t *testing.T) {
	r, a, b, on := prdMachines(t)
	old := oldPages(t, r)
	source, home := treeState(t, old), treeState(t, r.A.Home)
	remote := func() string { return r.A.Git("--git-dir="+r.Remote, "rev-parse", "main") }
	before := remote()

	code, out, errs := run("run", "plan", "move", "--pages", "--dry-run")
	if code != ExitFailure {
		t.Errorf("exit code %d", code)
	}
	planrepotest.Contains(t, out, "not changed product app: the plan repo has another name", "would add product shop to plan-repo.json",
		"no such setting: saas_default of app, url_template of company", "PRDs of app: taken as they are in ", "(branch ",
		"would copy prds/app/login.md\n", "left out prds/app/draft.md: git ignores it there", "would copy prds/shop/cart.md\n",
		"would copy sprints/sprint-2026-01.md\n", "would copy sprints/sprint-2026-pilot.md\n", "would copy sprints/roadmap.md\n", "dry run: nothing was changed")
	planrepotest.Contains(t, errs, "not pages: README.md", "not pages: img/", "not pages: budget.md, old/")
	if !reflect.DeepEqual(source, treeState(t, old)) || !reflect.DeepEqual(home, treeState(t, r.A.Home)) || remote() != before {
		t.Error("the dry run changed something")
	}

	sameNames(t, r)
	out, _ = mustRun(t, "run", "plan", "move", "--pages")
	planrepotest.Contains(t, out, "added product shop", "already there product app", "copied prds/app/login.md\n", "copied prds/shop/cart.md\n")
	after := remote()
	if n := strings.TrimSpace(r.A.Git("--git-dir="+r.Remote, "rev-list", "--count", before+".."+after)); n != "1" {
		t.Errorf("%s commits", n)
	}
	out, _ = mustRun(t, "run", "plan", "move", "--pages")
	planrepotest.Contains(t, out, "already there product shop\n", "already there prds/app/login.md\n", "already there sprints/roadmap.md\n")
	if strings.Contains(out, "\ncopied") || remote() != after || !reflect.DeepEqual(source, treeState(t, old)) {
		t.Errorf("the second run changed something, or a source was changed:\n%s", out)
	}

	on(r.B, b)
	if out, _ := mustRun(t, "run", "prd", "find", "https://shop.example.com/cart/a&b"); out != filepath.Join(b.Clone.Root, "prds", "shop", "cart.md")+"\n" {
		t.Errorf("find: %s", out)
	}
	if got := readFile(t, prdPage(b, "login")); got != oldPRD("PRD-APP-001", "Log in") {
		t.Errorf("login.md is %q", got)
	}
	settings, _, err := planrepo.Load(b.Clone.Root)
	if err != nil || len(settings.Products) != 2 || settings.Products[1] != (planrepo.Product{ID: "shop", Name: "Shop", URLTemplate: "https://shop.example.com/{slug}/a&b"}) ||
		settings.Hosts["git.example.com"] != "git" {
		t.Errorf("settings: %+v, %v", settings, err)
	}
	// Work in the plan repo is no difference: a changed page stays, and a removed one does not come back.
	planrepotest.WriteText(t, prdPage(b, "login"), oldPRD("PRD-APP-001", "Sign in"), 0o644)
	mustRun(t, "run", "prd", "remove", "PRD-SHOP-001")
	on(r.A, a)
	out, _ = mustRun(t, "run", "plan", "move", "--pages")
	planrepotest.Contains(t, out, "already there prds/app/login.md, with later changes", "left out prds/shop/cart.md: the plan repo had it, and somebody removed")
	if got := readFile(t, prdPage(a, "login")); !strings.Contains(got, "Sign in") {
		t.Errorf("login.md is %q", got)
	}
}

// TestPlanMovePagesSameID: an id that two pages have is reported, and neither page is copied or renumbered.
func TestPlanMovePagesSameID(t *testing.T) {
	r, a, _, _ := prdMachines(t)
	old := oldPages(t, r)
	sameNames(t, r)
	newPRD(t, a, "PRD-APP-001", "theirs")
	planrepotest.WriteText(t, filepath.Join(old, "shop", "again.md"), oldPRD("prd-shop-001", "Again"), 0o644)
	planrepotest.WriteText(t, filepath.Join(old, "shop", "pay.md"), oldPRD("PRD-SHOP-002", "Pay"), 0o644)
	for _, dry := range [][]string{{"--dry-run"}, nil} {
		code, out, errs := run(append([]string{"run", "plan", "move", "--pages"}, dry...)...)
		if code != ExitFailure {
			t.Errorf("exit code %d", code)
		}
		planrepotest.Contains(t, out,
			"not copied prds/app/login.md from "+filepath.Join(old, "app", "login.md")+": its id PRD-APP-001 is also the one of prds/app/theirs.md of the plan repo",
			"not copied prds/shop/again.md", "its id PRD-SHOP-001 is also the one of "+filepath.Join(old, "shop", "cart.md"),
			"not copied prds/shop/cart.md", "2 with changes that are not committed")
		planrepotest.Contains(t, errs, "the plan repo does not have everything")
	}
	if _, err := os.Stat(filepath.Join(a.Clone.Root, "prds", "shop", "pay.md")); err != nil {
		t.Errorf("the other PRD: %v", err)
	}
	if files := r.A.Git("--git-dir="+r.Remote, "ls-tree", "-r", "--name-only", "main", "prds"); strings.Contains(files, "login") || strings.Contains(files, "cart") {
		t.Errorf("the remote has %s", files)
	}
}

// TestPlanMovePagesSecret: one secret stops the whole move, and is not shown.
func TestPlanMovePagesSecret(t *testing.T) {
	r, a, _, _ := prdMachines(t)
	old := oldPages(t, r)
	sameNames(t, r)
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	planrepotest.WriteText(t, filepath.Join(old, "company", "roadmap.md"), "use "+secret+"\n", 0o644)
	before := treeState(t, a.Clone.Root)
	code, out, errs := run("run", "plan", "move", "--pages")
	if code != ExitFailure || strings.Contains(out+errs, secret) {
		t.Errorf("code %d\n%s%s", code, out, errs)
	}
	planrepotest.Contains(t, out, "not copied sprints/roadmap.md", "it holds what looks like a secret", "not copied prds/app/login.md")
	planrepotest.Contains(t, errs, "nothing was moved")
	if strings.Contains(out, "added") {
		t.Errorf("it says that it added something:\n%s", out)
	}
	for _, name := range []string{"plan-repo.json", "prds/app/login.md"} {
		file := filepath.Join(a.Clone.Root, filepath.FromSlash(name))
		if after := treeState(t, a.Clone.Root); after[file] != before[file] {
			t.Errorf("%s was changed", name)
		}
	}
	out, _ = mustRun(t, "run", "plan", "move", "--pages", "--product", "shop")
	planrepotest.Contains(t, out, "added product shop", "copied prds/shop/cart.md")
	if strings.Contains(out, "sprints/") || strings.Contains(out, "prds/app") {
		t.Errorf("it moved more than the product:\n%s", out)
	}
}

func TestPlanMovePagesRefuses(t *testing.T) {
	r, a, _, _ := prdMachines(t)
	saveInstalls(t, "", "prd", "planning")
	if out, _ := mustRun(t, "run", "plan", "move", "--pages"); !strings.HasPrefix(out, "no products and no sprint pages in ") {
		t.Errorf("without products.json: %s", out)
	}
	old := oldPages(t, r)
	if out, _ := mustRun(t, "run", "plan", "move"); !strings.Contains(out, "agi run plan move --pages --dry-run") {
		t.Errorf("no hint: %s", out)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--pages", "--plan", "x"}, "--plan does not go with --pages"},
		{[]string{"--product", "app"}, "only applies to agi run plan move --pages"},
		{[]string{"--pages", "--product", "nope"}, `has no product "nope"`},
	} {
		if code, _, errs := run(append([]string{"run", "plan", "move"}, c.args...)...); code != ExitUsage || !strings.Contains(errs, c.want) {
			t.Errorf("%v: code %d: %s", c.args, code, errs)
		}
	}
	// A folder that is gone, a page in conflict and a name that Windows cannot have.
	saveOldProducts(t, products.File{Products: []products.Product{
		{ID: "gone", PRDPath: filepath.Join(old, "gone")}, {ID: "con", PRDPath: filepath.Join(old, "app")}, {ID: "shop", PRDPath: filepath.Join(old, "shop")}}})
	planrepotest.WriteText(t, filepath.Join(old, "shop", "cart.md"), oldPRD("PRD-SHOP-001", "x")+"<<<<<<< a\nx\n=======\ny\n>>>>>>> b\n", 0o644)
	planrepotest.WriteText(t, filepath.Join(old, "shop", "noid.md"), "---\ntitle: x\n---\n", 0o644)
	code, out, _ := run("run", "plan", "move", "--pages")
	if code != ExitFailure {
		t.Errorf("exit code %d", code)
	}
	planrepotest.Contains(t, out, "not read PRDs of gone", "not added product con", "not copied prds/con/login.md", "its product cannot be in the plan repo",
		"not copied prds/shop/cart.md", "merge conflict", "not copied prds/shop/noid.md", "no id such as PRD-WEB-001")
	// An edit of the settings file in the clone is not shared with the products.
	file := filepath.Join(a.Clone.Root, planrepo.SettingsFile)
	planrepotest.WriteText(t, file, strings.Replace(readFile(t, file), `"The App"`, `"Mine"`, 1), 0o644)
	shop := []string{"run", "plan", "move", "--pages", "--product", "shop"}
	if code, _, errs := run(shop...); code != ExitFailure || !strings.Contains(errs, "has a change that is not in the plan repo") {
		t.Errorf("code %d: %s", code, errs)
	}
	t.Chdir(r.A.CodeRepo("alone"))
	if code, _, errs := run("run", "plan", "move", "--pages"); code != ExitUsage || !strings.Contains(errs, "is not connected to a plan repo") {
		t.Errorf("code %d: %s", code, errs)
	}
}

// TestPlanMovePagesAgain: a move that was stopped before git knew the pages is finished by the next one, and a checkout
// with the line ends of Windows moves what git has.
func TestPlanMovePagesAgain(t *testing.T) {
	r, _, b, on := prdMachines(t)
	old := oldPages(t, r)
	sameNames(t, r)
	planrepotest.WriteText(t, filepath.Join(old, "app", "login.md"), strings.ReplaceAll(oldPRD("PRD-APP-001", "Log in"), "\n", "\r\n"), 0o644)
	planrepo.SetAt(t, func(point, _ string) error {
		if point == "add pages" {
			return errors.New("killed")
		}
		return nil
	})
	if code, _, errs := run("run", "plan", "move", "--pages"); code != ExitFailure || !strings.Contains(errs, "Run the command again") {
		t.Errorf("code %d: %s", code, errs)
	}
	planrepo.SetAt(t, func(string, string) error { return nil })
	out, _ := mustRun(t, "run", "plan", "move", "--pages")
	planrepotest.Contains(t, out, "\ncopied prds/app/login.md\n", "\ncopied sprints/roadmap.md\n")
	out, _ = mustRun(t, "run", "plan", "move", "--pages")
	planrepotest.Contains(t, out, "\nalready there prds/app/login.md\n")
	on(r.B, b)
	mustRun(t, "status")
	if got := readFile(t, prdPage(b, "login")); got != oldPRD("PRD-APP-001", "Log in") {
		t.Errorf("login.md is %q", got)
	}
}

// TestPlanMovePagesIgnored: agi finds out what git ignores also when a folder spells a letter in two parts, as macOS
// may, and takes nothing from a folder of which it cannot tell.
func TestPlanMovePagesIgnored(t *testing.T) {
	r, a, _, _ := prdMachines(t)
	old := oldPages(t, r)
	const split = "doc\u0065\u0301"
	planrepotest.WriteText(t, filepath.Join(old, ".gitignore"), "private.md\n", 0o644)
	for _, dir := range []string{split, ".plans/prds"} {
		planrepotest.WriteText(t, filepath.Join(old, filepath.FromSlash(dir), "private.md"), oldPRD("PRD-APP-001", "x"), 0o644)
	}
	planrepotest.WriteText(t, filepath.Join(old, split, split+".md"), oldPRD("PRD-APP-002", "x"), 0o644)
	saveOldProducts(t, products.File{Products: []products.Product{{ID: "app", PRDPath: filepath.Join(old, split)}, {ID: "plans", PRDPath: filepath.Join(old, ".plans", "prds")}}})
	code, out, _ := run("run", "plan", "move", "--pages")
	if code != ExitFailure {
		t.Errorf("exit code %d", code)
	}
	planrepotest.Contains(t, out, "left out prds/app/private.md: git ignores it there", "1 with changes that are not committed",
		"copied prds/app/doc\u00e9.md\n", "not read PRDs of plans: it is in a .plans folder")
	if _, err := os.Stat(filepath.Join(a.Clone.Root, "prds", "plans")); err == nil {
		t.Error("it took PRDs from .plans")
	}
}

// TestPlanMovePagesExample: an id in the text of a PRD of the plan repo is not its id.
func TestPlanMovePagesExample(t *testing.T) {
	r, a, _, _ := prdMachines(t)
	oldPages(t, r)
	sameNames(t, r)
	newPRD(t, a, "PRD-APP-001", "other")
	planrepotest.WriteText(t, prdPage(a, "other"), oldPRD("PRD-APP-007", "Other")+"```yaml\nid: PRD-APP-001\n```\n", 0o644)
	out, _ := mustRun(t, "run", "plan", "move", "--pages")
	planrepotest.Contains(t, out, "\ncopied prds/app/login.md\n")
}

// TestPlanMovePagesDamagedCheckout: when git cannot read the checkout, agi cannot tell what it ignores.
func TestPlanMovePagesDamagedCheckout(t *testing.T) {
	r, _, _, _ := prdMachines(t)
	old := oldPages(t, r)
	if err := os.Remove(filepath.Join(old, ".git", "HEAD")); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run("run", "plan", "move", "--pages")
	if code != ExitFailure || strings.Contains(out, "\ncopied") {
		t.Errorf("code %d\n%s", code, out)
	}
	planrepotest.Contains(t, out, "not read PRDs of app: ", "not read sprint pages: ")

	// git would answer for a checkout further up, which does not know what the damaged one ignores.
	up := filepath.Dir(old)
	r.A.Git("init", "-q", up)
	code, out, _ = run("run", "plan", "move", "--pages")
	if code != ExitFailure || strings.Contains(out, "\ncopied") {
		t.Errorf("inside another checkout: code %d\n%s", code, out)
	}
	planrepotest.Contains(t, out, "not read PRDs of app: git cannot read the checkout in ")
	if err := os.RemoveAll(filepath.Join(up, ".git")); err != nil {
		t.Fatal(err)
	}

	// A folder in no checkout has nothing that git ignores.
	if err := os.RemoveAll(filepath.Join(old, ".git")); err != nil {
		t.Fatal(err)
	}
	out, _ = mustRun(t, "run", "plan", "move", "--pages", "--product", "shop")
	planrepotest.Contains(t, out, "(not a git checkout)", "\ncopied prds/shop/cart.md\n")
}

// TestPlanMovePagesUnreadableIgnoreFile: git only warns about it, and lists what it ignores as a new file.
func TestPlanMovePagesUnreadableIgnoreFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a file that the user cannot read")
	}
	r, _, _, _ := prdMachines(t)
	ignore := filepath.Join(oldPages(t, r), ".gitignore")
	r.A.Git("-C", filepath.Dir(ignore), "rm", "-q", "--cached", ".gitignore")
	if err := os.Chmod(ignore, 0); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run("run", "plan", "move", "--pages")
	if code != ExitFailure || strings.Contains(out, "\ncopied") {
		t.Errorf("code %d\n%s", code, out)
	}
	planrepotest.Contains(t, out, "not read PRDs of app: agi cannot tell which pages git ignores")
}
