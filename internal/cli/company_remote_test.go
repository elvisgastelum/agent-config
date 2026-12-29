package cli

import (
	"os"
	"path/filepath"
	"strings"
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

// TestCompanySetWithoutRemoteUnchanged pins the output and file of company set without --remote.
// An absolute path is stored as it was given, so on Windows it keeps its backslashes.
func TestCompanySetWithoutRemoteUnchanged(t *testing.T) {
	file, home := companyRemoteEnv(t)
	moved := filepath.Join(home, "moved")
	code, out, errs := run("run", "company", "set", "--path", moved, "--url-template", "https://x.example/{slug}")
	if code != 0 || out != "Updated company.\n" || errs != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errs)
	}
	want := `{
  "version": 1,
  "products": [
    {
      "id": "yoomi",
      "prd_path": "` + filepath.ToSlash(filepath.Join(home, "prds")) + `"
    }
  ],
  "company": {
    "path": "` + jsonText(moved) + `",
    "url_template": "https://x.example/{slug}"
  }
}
`
	if got := readFile(t, file); got != want {
		t.Errorf("products.json:\n%s\nwant:\n%s", got, want)
	}
}

func TestCompanySetRemote(t *testing.T) {
	file, _ := companyRemoteEnv(t)
	code, out, errs := run("run", "company", "set", "--remote", "git@gitlab.com:gueyp/company.git")
	if code != 0 || out != "Updated company.\n" || errs != "" {
		t.Fatalf("set: code=%d stdout=%q stderr=%q", code, out, errs)
	}
	if got := readFile(t, file); !strings.Contains(got, `"remote": "git@gitlab.com:gueyp/company.git"`) {
		t.Fatalf("products.json has no remote:\n%s", got)
	}
	code, out, errs = run("run", "company", "show")
	if code != 0 || !strings.Contains(out, "remote:        git@gitlab.com:gueyp/company.git\n") || errs != "" {
		t.Errorf("show: code=%d stdout=%q stderr=%q", code, out, errs)
	}
	// An empty value removes the key.
	code, out, errs = run("run", "company", "set", "--remote", "")
	if code != 0 || out != "Updated company.\n" || errs != "" {
		t.Fatalf("clear: code=%d stdout=%q stderr=%q", code, out, errs)
	}
	if got := readFile(t, file); strings.Contains(got, `"remote"`) {
		t.Errorf("products.json still has a remote:\n%s", got)
	}
}

func TestCompanySetRemoteRefused(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"run", "company", "set", "--remote", "nope"}, `error: --remote "nope" is not a git remote URL; use https://host/path, ssh://user@host/path or user@host:path` + "\n" + usageTailFor("company")},
		{[]string{"run", "company", "set", "--remote", "https://user:tok@gitlab.com/gueyp/company.git"}, `error: --remote "https://user:tok@gitlab.com/gueyp/company.git" must not carry credentials` + "\n" + usageTailFor("company")},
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

// TestCompanySetRemoteNeedsPath: --remote alone cannot create the company, which needs a path.
func TestCompanySetRemoteNeedsPath(t *testing.T) {
	home := contentEnv(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	saveInstalls(t, "", "sprint")
	code, out, errs := run("run", "company", "set", "--remote", "git@gitlab.com:gueyp/company.git")
	if code != ExitUsage || out != "" || errs != "error: --path is missing\n"+usageTailFor("company") {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errs)
	}
}

// TestProductsPRDRemoteUnchanged: products keeps --prd-remote; --remote is company's alone.
func TestProductsPRDRemoteUnchanged(t *testing.T) {
	file, _ := companyRemoteEnv(t)
	code, out, errs := run("run", "products", "set", "yoomi", "--prd-remote", "git@gitlab.com:gueyp/prds.git")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errs)
	}
	if got := readFile(t, file); !strings.Contains(got, `"prd_remote": "git@gitlab.com:gueyp/prds.git"`) {
		t.Errorf("products.json has no prd_remote:\n%s", got)
	}
}
