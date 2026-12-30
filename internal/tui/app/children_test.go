package tuiapp

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Each command runs once the one before it succeeded, and what is typed after enter is left for the app.
func TestChildren(t *testing.T) {
	// This test binary, once without a test to run and once with a flag that it does not have.
	const ok, fail = "-test.run=^$", "-test.none"
	for _, c := range []struct {
		list []string
		ran  int
		fail bool
	}{
		{[]string{ok, ok}, 2, false},
		{[]string{ok, fail, ok}, 1, true},
	} {
		// A file, as the terminal is one: a command gets it as it is, and these read nothing from it.
		path := filepath.Join(t.TempDir(), "in")
		if err := os.WriteFile(path, []byte("x\rq"), 0o600); err != nil {
			t.Fatal(err)
		}
		in, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = in.Close() }()
		run := &children{}
		for _, arg := range c.list {
			run.list = append(run.list, exec.Command(os.Args[0], arg))
		}
		var out, errs bytes.Buffer
		run.SetStdin(in)
		run.SetStdout(&out)
		run.SetStderr(&errs)
		err = run.Run()
		if (err != nil) != c.fail || strings.Contains(errs.String(), "exit status") != c.fail {
			t.Errorf("%v: error %v, stderr %q", c.list, err, errs.String())
		}
		if got := strings.Count(out.String(), "PASS\n"); got != c.ran || !strings.Contains(out.String(), "Press enter") {
			t.Errorf("%v: %d commands ran, want %d: %q", c.list, got, c.ran, out.String())
		}
		if left, _ := io.ReadAll(in); string(left) != "q" {
			t.Errorf("%v: left %q for the app", c.list, left)
		}
	}
}
