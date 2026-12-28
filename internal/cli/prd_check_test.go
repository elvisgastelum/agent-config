package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// checkFixtureDir is absolute because every test changes the working directory.
var checkFixtureDir = func() string {
	d, err := filepath.Abs("../prd/testdata/check")
	if err != nil {
		panic(err)
	}
	return d
}()

// copyCheckFixture copies a PRD fixture of internal/prd into a temp dir and returns its path.
func copyCheckFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(checkFixtureDir, name+".md"))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), name+".md")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPrdCheckReady(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "sprint")
	p := copyCheckFixture(t, "ready")
	code, out, errs := run("run", "prd", "check", p)
	if code != 0 || out != p+": ready\n" || errs != "" {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestPrdCheckReadyWithCode(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "sprint")
	p := copyCheckFixture(t, "rule-with-code")
	code, out, errs := run("run", "prd", "check", p)
	if code != 0 || out != p+": ready\n" || errs != "" {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestPrdCheckFailures(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "sprint")
	for _, c := range []struct {
		fixture string
		lines   []string
	}{
		{"no-example", []string{"22: R1 (#r1): no Ejemplo line"}},
		{"saas-scope-missing", []string{"1: saas_scope is not set (all-tenants | configurable | single-tenant | n/a)"}},
		{"saas-scope-invalid", []string{`8: saas_scope "todos" is not all-tenants, configurable, single-tenant or n/a`}},
		{"out-of-scope-empty", []string{"39: out of scope: section is empty"}},
		{"out-of-scope-missing", []string{`1: out of scope: no "## Fuera de alcance" section`}},
		{"question-blocks", []string{"43: Q1 blocks R2 (#r2)"}},
		{"heading-not-bare", []string{`22: R1: heading "### R1 — Primera" is not bare; its anchor is #r1--primera, not #r1 (put the name in bold on the next line)`}},
		{"unclosed-fence", []string{
			`1: out of scope: no "## Fuera de alcance" section`,
			"32: code fence opened here is never closed",
		}},
		{"no-rules", []string{`1: no live rule: add a "### R1" heading with its name in bold on the next line`}},
		{"no-frontmatter", []string{
			"1: no frontmatter: the file must start with a --- line",
			"1: saas_scope is not set (all-tenants | configurable | single-tenant | n/a)",
		}},
	} {
		p := copyCheckFixture(t, c.fixture)
		want := ""
		for _, l := range c.lines {
			want += p + ":" + l + "\n"
		}
		code, out, errs := run("run", "prd", "check", p)
		if code != 1 || out != want || errs != "" {
			t.Errorf("%s: %d %q %q", c.fixture, code, out, errs)
		}
	}
}

func TestPrdCheckMissingFile(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "sprint")
	code, out, errs := run("run", "prd", "check", filepath.Join(t.TempDir(), "nope.md"))
	if code != 1 || out != "" || !strings.HasPrefix(errs, "error: ") {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestPrdCheckUsage(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "sprint")
	for _, args := range [][]string{{"run", "prd", "check"}, {"run", "prd", "check", "a.md", "b.md"}} {
		code, out, errs := run(args...)
		if code != 2 || out != "" || errs != "error: run prd check needs exactly one PRD file\n"+prdHint {
			t.Errorf("%v: %d %q %q", args, code, out, errs)
		}
	}
}

func TestPrdCheckHelp(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "sprint")
	code, out, errs := run("run", "prd", "check", "--help")
	if code != 0 || errs != "" || out != runHelpText("prd")+"\n" || !strings.Contains(out, "prd check") || !strings.Contains(out, "Ejemplo") {
		t.Errorf("%d %q %q", code, out, errs)
	}
}
