package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrdScanKinds(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "sprint")
	for _, c := range []struct{ line, kind string }{
		{"-----BEGIN " + "RSA PRIVATE KEY-----", "private key"},
		{"AKIA" + strings.Repeat("X", 16), "AWS access key"},
		{"ghp_" + strings.Repeat("a", 36), "GitHub token"},
		{"github_pat_" + strings.Repeat("a", 30), "GitHub token"},
		{"xoxb-" + "1234567890-abcdef", "Slack token"},
		{"https://hooks." + "slack.com/services/T0123ABC/B0123ABC/" + strings.Repeat("z", 24), "Slack token"},
		{"DB_PASSWORD=hunter2", ".env secret"},
	} {
		p := filepath.Join(t.TempDir(), "PRD-X-001.md")
		if err := os.WriteFile(p, []byte("intro\n"+c.line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		code, out, errs := run("run", "prd", "scan", p)
		wantOut := p + ":2: " + c.kind + "\n"
		wantErr := "error: run prd scan found 1 secret(s); remove them before committing\n"
		if code != 1 || out != wantOut || errs != wantErr {
			t.Errorf("%s: %d %q %q", c.kind, code, out, errs)
		}
	}
}

func TestPrdScanClean(t *testing.T) {
	clean, err := filepath.Abs(filepath.Join("..", "prd", "testdata", "scan", "clean"))
	if err != nil {
		t.Fatal(err)
	}
	contentEnv(t)
	saveInstalls(t, "", "sprint")
	code, out, errs := run("run", "prd", "scan", clean)
	if code != 0 || out != "" || errs != "" {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestPrdScanMissingPath(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "sprint")
	p := filepath.Join(t.TempDir(), "nope")
	code, out, errs := run("run", "prd", "scan", p)
	if code != 1 || out != "" || !strings.HasPrefix(errs, "error: ") || !strings.Contains(errs, p) {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestPrdScanNoArgs(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "sprint")
	code, out, errs := run("run", "prd", "scan")
	want := "error: run prd scan needs at least one file or folder\n" + prdHint
	if code != 2 || out != "" || errs != want {
		t.Errorf("%d %q %q", code, out, errs)
	}
}
