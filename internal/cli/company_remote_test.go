package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// companyRemoteEnv seeds products.json with a company that has no remote and returns its path
// and the home folder.
func companyRemoteEnv(t *testing.T) (file, home string) {
	t.Helper()
	home = contentEnv(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	saveInstalls(t, "", "sprint")
	file = filepath.Join(home, ".config", "agent-config", "products.json")
	seed := `{
  "version": 1,
  "products": [
    {
      "id": "yoomi",
      "prd_path": "` + filepath.ToSlash(filepath.Join(home, "prds")) + `"
    }
  ],
  "company": {
    "path": "` + filepath.ToSlash(filepath.Join(home, "company")) + `",
    "url_template": "https://docs.example.ts.net/company/{slug}"
  }
}
`
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	return file, home
}

// TestCompanyRemoteFlagRefused: --remote is a flag of company set alone.
func TestCompanyRemoteFlagRefused(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"run", "company", "show", "--remote", "x"}, "error: --remote does not apply to run company show\n" + usageTailFor("company")},
		{[]string{"status", "--remote", "x"}, "error: --remote only applies to run company\n" + usageTailFor("status")},
		{[]string{"install", "--remote", "x"}, "error: --remote only applies to run company\n" + usageTailFor("install")},
		{[]string{"run", "fix-claude-code", "--remote", "x"}, "error: --remote only applies to run company\n" + usageTailFor("fix-claude-code")},
		{[]string{"run", "products", "list", "--remote", "x"}, "error: --remote does not apply to run products\n" + usageTailFor("products")},
		{[]string{"run", "delegate", "read", "--remote", "x", "task"}, "error: --remote does not apply to run delegate\n" + usageTailFor("delegate")},
	}
	for _, tt := range tests {
		file, _ := companyRemoteEnv(t)
		before := readFile(t, file)
		code, out, errs := run(tt.args...)
		if code != ExitUsage || out != "" || errs != tt.want {
			t.Errorf("%v: code=%d stdout=%q stderr=%q, want stderr %q", tt.args, code, out, errs, tt.want)
		}
		if after := readFile(t, file); after != before {
			t.Errorf("%v: products.json changed", tt.args)
		}
	}
}
