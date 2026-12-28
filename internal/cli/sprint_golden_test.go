package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSprintTallyGolden compares `run sprint tally --json` on testdata/golden/sprint/tally/input.json
// with the stdout file next to it; -update rewrites it.
func TestSprintTallyGolden(t *testing.T) {
	dir, err := filepath.Abs("../../testdata/golden/sprint/tally")
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile(filepath.Join(dir, "input.json"))
	if err != nil {
		t.Fatal(err)
	}
	sprintEnv(t, false)
	var out, errb bytes.Buffer
	if code := executeWith([]string{"run", "sprint", "tally", "--json"}, strings.NewReader(string(input)), &out, &errb); code != 0 || errb.Len() != 0 {
		t.Fatalf("code %d stderr %q", code, errb.String())
	}
	golden := filepath.Join(dir, "stdout")
	if updatingGoldens() {
		if err := os.WriteFile(golden, out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != string(want) {
		t.Errorf("stdout differs from %s:\n%s", golden, out.String())
	}
}
