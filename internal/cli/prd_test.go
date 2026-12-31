package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const prdHint = "Run agent-config --help for usage.\nRead the guide: agi guide prd\n"

// prdEnv seeds products.json with a yoomi product whose PRDs live in the returned folder.
func prdEnv(t *testing.T) string {
	t.Helper()
	home := contentEnv(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	saveInstalls(t, "", "sprint")
	dir := t.TempDir()
	cfg := filepath.Join(home, ".config", "agent-config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := `{"version":1,"products":[{"id":"yoomi","prd_path":` + jsonQuote(dir) + `,"url_template":"https://docs.example.ts.net/yoomi/{slug}"}]}`
	if err := os.WriteFile(filepath.Join(cfg, "products.json"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func jsonQuote(s string) string { return `"` + jsonEscape(s) + `"` }

func writeCLIPRD(t *testing.T, dir, name, id string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("---\nid: "+id+"\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPrdID(t *testing.T) {
	dir := prdEnv(t)
	code, out, errs := run("run", "prd", "id", "yoomi")
	if code != 0 || out != "PRD-YOOMI-001\n" || errs != "" {
		t.Errorf("empty: %d %q %q", code, out, errs)
	}
	writeCLIPRD(t, dir, "a.md", "PRD-YOOMI-001")
	writeCLIPRD(t, dir, "b.md", "PRD-YOOMI-002")
	code, out, errs = run("run", "prd", "id", "yoomi")
	if code != 0 || out != "PRD-YOOMI-003\n" || errs != "" {
		t.Errorf("two: %d %q %q", code, out, errs)
	}
}

func TestPrdIDDuplicate(t *testing.T) {
	dir := prdEnv(t)
	a := writeCLIPRD(t, dir, "a.md", "PRD-YOOMI-001")
	b := writeCLIPRD(t, dir, "b.md", "PRD-YOOMI-001")
	code, out, errs := run("run", "prd", "id", "yoomi")
	want := "error: duplicate PRD id \"PRD-YOOMI-001\" in " + a + " and " + b + "\n"
	if code != 1 || out != "" || errs != want {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestPrdIDUnknownProduct(t *testing.T) {
	prdEnv(t)
	code, out, errs := run("run", "prd", "id", "nope")
	want := "error: product \"nope\" not found; see agent-config run products list\n" + prdHint
	if code != 2 || out != "" || errs != want {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestPrdFind(t *testing.T) {
	dir := prdEnv(t)
	writeCLIPRD(t, dir, "PRD-YOOMI-001.md", "PRD-YOOMI-001")
	p := writeCLIPRD(t, dir, "PRD-YOOMI-002.md", "PRD-YOOMI-002")
	for _, arg := range []string{"PRD-YOOMI-002", "https://docs.example.ts.net/yoomi/prd-yoomi-002#r4", "https://docs.example.ts.net/yoomi/prd-yoomi-002/", "https://docs.example.ts.net/yoomi/prd-yoomi-002/#r4"} {
		code, out, errs := run("run", "prd", "find", arg)
		if code != 0 || out != p+"\n" || errs != "" {
			t.Errorf("%s: %d %q %q", arg, code, out, errs)
		}
	}
}

func TestPrdFindUnknownURL(t *testing.T) {
	prdEnv(t)
	for _, u := range []string{"https://other.example/x", "https://other.example/x/", "https://other.example/x/#r4"} {
		code, out, errs := run("run", "prd", "find", u)
		want := "error: no product url_template matches \"" + u + "\"\n"
		if code != 1 || out != "" || errs != want {
			t.Errorf("%s: %d %q %q", u, code, out, errs)
		}
	}
}

func TestPrdUsageErrors(t *testing.T) {
	prdEnv(t)
	for _, c := range []struct {
		args []string
		msg  string
	}{
		{[]string{"run", "prd"}, "run prd needs a subcommand: id, new, find, check, scan or remove"},
		{[]string{"run", "prd", "bogus"}, `unknown run prd subcommand "bogus"; expected id, new, find, check, scan or remove`},
		{[]string{"run", "prd", "id", "--json", "yoomi"}, "--json does not apply to run prd id"},
		{[]string{"run", "prd", "id"}, "run prd id needs exactly one product id"},
		{[]string{"run", "prd", "id", "Bad_ID"}, `id "Bad_ID" is not a valid product id; use 1-32 lowercase letters, digits and hyphens, starting with a letter, not ending with a hyphen`},
		{[]string{"run", "prd", "find"}, "run prd find needs exactly one PRD id or URL"},
	} {
		code, out, errs := run(c.args...)
		if code != 2 || out != "" || errs != "error: "+c.msg+"\n"+prdHint {
			t.Errorf("%v: %d %q %q", c.args, code, out, errs)
		}
	}
}

func TestPrdHelp(t *testing.T) {
	contentEnv(t)
	code, out, errs := run("run", "prd", "--help")
	if code != 0 || out != runHelpText("prd")+"\n" || errs != "" || !strings.Contains(out, "prd find") {
		t.Errorf("%d %q", code, errs)
	}
}
