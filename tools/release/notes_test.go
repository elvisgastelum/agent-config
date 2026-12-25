package release_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

const notesStepName = "Release notes from CHANGELOG.md"

// notesStepScript returns the run script of the release notes step of the
// goreleaser job, after pinning where the step sits in the job.
func notesStepScript(t *testing.T) string {
	t.Helper()
	jobs := workflowJobs(t, "release.yml")
	steps := releaseJobSteps(t, jobs, "goreleaser")

	notes, checkout, action := -1, -1, -1
	var script string
	for i, step := range steps {
		if name, _ := step["name"].(string); name == notesStepName {
			notes = i
			script, _ = step["run"].(string)
		}
		if uses, _ := step["uses"].(string); strings.HasPrefix(uses, "actions/checkout@") && checkout < 0 {
			checkout = i
		}
		if uses, _ := step["uses"].(string); strings.HasPrefix(uses, "goreleaser/goreleaser-action@") {
			action = i
			with := asMap(t, step["with"], "goreleaser with")
			const wantArgs = "release --clean --release-notes ${{ runner.temp }}/release-notes.md"
			if with["args"] != wantArgs {
				t.Errorf("goreleaser-action args must be %q, got %v", wantArgs, with["args"])
			}
		}
	}
	if notes < 0 {
		t.Fatalf("jobs.goreleaser must have a step named %q", notesStepName)
	}
	if script == "" {
		t.Fatalf("step %q must have a run script", notesStepName)
	}
	if checkout < 0 || action < 0 {
		t.Fatalf("jobs.goreleaser must have an actions/checkout step and a goreleaser-action step, got %d and %d", checkout, action)
	}
	if !(checkout < notes && notes < action) {
		t.Errorf("step %q (%d) must come after actions/checkout (%d) and before goreleaser-action (%d)", notesStepName, notes, checkout, action)
	}

	for _, step := range releaseJobSteps(t, jobs, "attest-existing") {
		if name, _ := step["name"].(string); name == notesStepName {
			t.Errorf("attest-existing must not have the step %q: it builds nothing", notesStepName)
		}
		run, _ := step["run"].(string)
		with, _ := step["with"].(map[string]any)
		args, _ := with["args"].(string)
		if strings.Contains(run, "--release-notes") || strings.Contains(args, "--release-notes") {
			t.Errorf("attest-existing must not mention --release-notes, got step %v", step)
		}
	}
	return script
}

// runNotesStep runs the step script for tag in a temp dir holding changelog
// and returns the notes file content, the combined output and the run error.
func runNotesStep(t *testing.T, script, changelog, tag string) (string, string, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "CHANGELOG.md"), []byte(changelog), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-e", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(paths.FromOS().Environ(), "TAG="+tag, "RUNNER_TEMP="+dir)
	out, err := cmd.CombinedOutput()
	notes, _ := os.ReadFile(filepath.Join(dir, "release-notes.md"))
	return string(notes), string(out), err
}

// expectedNotes computes the section of tag in changelog independently of the
// workflow script: the lines under its heading up to the next "## " heading,
// blank edges trimmed.
func expectedNotes(t *testing.T, changelog, tag string) string {
	t.Helper()
	var section []string
	in := false
	for _, line := range strings.Split(changelog, "\n") {
		if strings.HasPrefix(line, "## ") {
			if in {
				break
			}
			if line == "## "+tag || strings.HasPrefix(line, "## "+tag+" (") {
				in = true
			}
			continue
		}
		if in {
			section = append(section, line)
		}
	}
	for len(section) > 0 && strings.TrimSpace(section[0]) == "" {
		section = section[1:]
	}
	for len(section) > 0 && strings.TrimSpace(section[len(section)-1]) == "" {
		section = section[:len(section)-1]
	}
	if len(section) == 0 {
		t.Fatalf("CHANGELOG.md has no non-empty section for %s", tag)
	}
	return strings.Join(section, "\n") + "\n"
}

// TestReleaseNotesFromChangelog pins the release notes step of release.yml and
// runs its script against the real CHANGELOG.md and small fixtures.
func TestReleaseNotesFromChangelog(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the release notes step runs under bash on Linux")
	}
	for _, tool := range []string{"bash", "awk"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	script := notesStepScript(t)

	raw, err := os.ReadFile(repoPath("CHANGELOG.md"))
	if err != nil {
		t.Fatalf("read CHANGELOG.md: %v", err)
	}
	changelog := string(raw)

	t.Run("real v0.32.0", func(t *testing.T) {
		notes, out, err := runNotesStep(t, script, changelog, "v0.32.0")
		if err != nil {
			t.Fatalf("v0.32.0 must succeed: %v\n%s", err, out)
		}
		if want := expectedNotes(t, changelog, "v0.32.0"); notes != want {
			t.Errorf("v0.32.0 notes = %q, want %q", notes, want)
		}
		for _, want := range []string{"### Upgrade notes"} {
			if !strings.Contains(notes, want) {
				t.Errorf("v0.32.0 notes must contain %q, got %q", want, notes)
			}
		}
		for _, bad := range []string{"## v0.32.0", "## v0.31.1"} {
			if strings.Contains(notes, bad) {
				t.Errorf("v0.32.0 notes must not contain %q, got %q", bad, notes)
			}
		}
	})

	t.Run("real v0.31.1 with a date", func(t *testing.T) {
		notes, out, err := runNotesStep(t, script, changelog, "v0.31.1")
		if err != nil {
			t.Fatalf("v0.31.1 must succeed: %v\n%s", err, out)
		}
		if !strings.HasPrefix(notes, "### ") {
			t.Errorf("v0.31.1 notes must start with \"### \", got %q", notes)
		}
		if want := expectedNotes(t, changelog, "v0.31.1"); notes != want {
			t.Errorf("v0.31.1 notes = %q, want %q", notes, want)
		}
	})

	t.Run("real pre-release", func(t *testing.T) {
		notes, out, err := runNotesStep(t, script, changelog, "v0.30.0-beta.1")
		if err != nil {
			t.Fatalf("v0.30.0-beta.1 must succeed: %v\n%s", err, out)
		}
		if want := expectedNotes(t, changelog, "v0.30.0-beta.1"); notes != want {
			t.Errorf("v0.30.0-beta.1 notes = %q, want %q", notes, want)
		}
	})

	// Every push to gueyp publishes the next vX.Y.Z-gueyp.exp.N with these notes, so an empty
	// Unreleased section would stop the release after the merge.
	t.Run("real next gueyp release", func(t *testing.T) {
		notes, out, err := runNotesStep(t, script, changelog, "v9.9.9-gueyp.exp.1")
		if err != nil {
			t.Fatalf("a push to gueyp must have release notes: %v\n%s", err, out)
		}
		if want := expectedNotes(t, changelog, "Unreleased"); notes != want {
			t.Errorf("notes = %q, want %q", notes, want)
		}
	})

	for _, tag := range []string{"v0.3", "v0.32", "v0.32.0-beta.1", "v9.9.9"} {
		t.Run("real "+tag+" has no section", func(t *testing.T) {
			_, out, err := runNotesStep(t, script, changelog, tag)
			if err == nil {
				t.Fatalf("%s must fail, output:\n%s", tag, out)
			}
			if want := `"## ` + tag + `"`; !strings.Contains(out, want) {
				t.Errorf("%s output must mention %s, got %q", tag, want, out)
			}
		})
	}

	fixtures := []struct {
		name      string
		changelog string
		tag       string
		wantErr   string // empty means success
		wantNotes string
	}{
		{"empty section", "## v1.0.0\n\n## v0.9.0\n- x\n", "v1.0.0", "is empty", ""},
		{"duplicated section", "## v1.0.0\n- a\n## v1.0.0\n- b\n", "v1.0.0", "exactly one", ""},
		{"pre-release heading is not the stable tag", "## v1.0.0-rc.1\n- a\n", "v1.0.0", "exactly one", ""},
		{"last section in the file", "## v1.0.0\n\n- last\n\n", "v1.0.0", "", "- last\n"},
		{"numbered dev tag with its own section", "## Unreleased\n- u\n## v1.0.0-dev.2\n- a\n", "v1.0.0-dev.2", "", "- a\n"},
		{"numbered dev tag takes Unreleased", "## Unreleased\n\n- u\n\n## v0.9.0\n- b\n", "v1.0.0-dev.2", "", "- u\n"},
		{"numbered exp tag takes Unreleased", "## Unreleased\n\n- u\n\n## v0.9.0\n- b\n", "v1.0.0-exp.12", "", "- u\n"},
		{"numbered gueyp tag takes Unreleased", "## Unreleased\n\n- u\n\n## v0.9.0\n- b\n", "v1.0.0-gueyp.exp.3", "", "- u\n"},
		{"numbered gueyp tag with its own section", "## Unreleased\n- u\n## v1.0.0-gueyp.exp.3\n- a\n", "v1.0.0-gueyp.exp.3", "", "- a\n"},
		{"numbered gueyp tag with an empty Unreleased", "## Unreleased\n\n## v0.9.0\n- b\n", "v1.0.0-gueyp.exp.3", "is empty", ""},
		{"gueyp tag without exp never takes Unreleased", "## Unreleased\n- u\n", "v1.0.0-gueyp.3", "exactly one", ""},
		{"numbered tag with an empty Unreleased", "## Unreleased\n\n## v0.9.0\n- b\n", "v1.0.0-exp.1", "is empty", ""},
		{"numbered tag without Unreleased", "## v0.9.0\n- b\n", "v1.0.0-dev.1", "exactly one", ""},
		{"numbered tag with two Unreleased sections", "## Unreleased\n- a\n## Unreleased\n- b\n", "v1.0.0-dev.1", "exactly one", ""},
		{"numbered tag with an empty own section", "## Unreleased\n- u\n## v1.0.0-dev.1\n\n", "v1.0.0-dev.1", "is empty", ""},
		{"numbered tag with a duplicated section", "## v1.0.0-dev.1\n- a\n## v1.0.0-dev.1\n- b\n", "v1.0.0-dev.1", "exactly one", ""},
		{"stable tag never takes Unreleased", "## Unreleased\n- u\n", "v1.0.0", "exactly one", ""},
		{"other pre-release never takes Unreleased", "## Unreleased\n- u\n", "v1.0.0-rc.1", "exactly one", ""},
		{"CRLF line endings", "## v1.0.0\r\n\r\n- a\r\n\r\n## v0.9.0\r\n- b\r\n", "v1.0.0", "", "- a\n"},
	}
	for _, f := range fixtures {
		t.Run("fixture "+f.name, func(t *testing.T) {
			notes, out, err := runNotesStep(t, script, f.changelog, f.tag)
			if f.wantErr != "" {
				if err == nil {
					t.Fatalf("must fail, output:\n%s", out)
				}
				if !strings.Contains(out, f.wantErr) {
					t.Errorf("output must contain %q, got %q", f.wantErr, out)
				}
				return
			}
			if err != nil {
				t.Fatalf("must succeed: %v\n%s", err, out)
			}
			if notes != f.wantNotes {
				t.Errorf("notes = %q, want %q", notes, f.wantNotes)
			}
		})
	}
}
