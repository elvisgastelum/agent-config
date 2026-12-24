package make_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// This file exists only on the gueyp branch: make install from it builds a
// gueyp-line agi and refuses to stamp another line.

// TestInstallKeepsGueypLine runs make install through a go wrapper that logs
// its arguments (-trimpath keeps -ldflags out of the binary's build info) and
// checks that the default build stamps the gueyp line and never main. The
// stamp is belt and braces: internal/version/line_gueyp.go makes the gueyp
// branch's code gueyp whatever is stamped (TestStampedLineCannotLeaveGueyp).
func TestInstallKeepsGueypLine(t *testing.T) {
	requireMake(t)
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not found on PATH")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "go-args.log")
	wrapper := filepath.Join(dir, "go-wrapper")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'" + log + "'\nexec '" + goBin + "' \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	prefix := t.TempDir()
	runMake(t, buildOut(t), "install", "PREFIX="+prefix, "VERSION=1.2.3", "GO="+wrapper)
	if !exists(filepath.Join(prefix, "bin", "agi")) {
		t.Fatal("make install did not install agi")
	}
	args, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if want := "internal/version.Line=gueyp"; !strings.Contains(string(args), want) {
		t.Fatalf("make install built without %q:\n%s", want, args)
	}
	if strings.Contains(string(args), "internal/version.Line=main") {
		t.Fatalf("make install stamped the main line:\n%s", args)
	}
}

func TestBuildRefusesMainLine(t *testing.T) {
	requireMake(t)
	cmd := exec.Command("make", "OUT="+buildOut(t), "build", "LINE=main")
	cmd.Dir = repoRoot(t)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("make build LINE=main succeeded, want a refusal:\n%s", out)
	}
	if want := "LINE must be gueyp on the gueyp branch, got main"; !strings.Contains(string(out), want) {
		t.Fatalf("make build LINE=main output lacks %q:\n%s", want, out)
	}
}
