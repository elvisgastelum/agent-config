package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// sprintEnv seeds products.json with a company folder, returned, and fixes the year to 2026.
func sprintEnv(t *testing.T, withCompany bool) string {
	t.Helper()
	home := contentEnv(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	saveInstalls(t, "", "sprint")
	dir := t.TempDir()
	cfg := filepath.Join(home, ".config", "agent-config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := `{"version":1,"products":[]}`
	if withCompany {
		doc = `{"version":1,"products":[],"company":{"path":` + jsonQuote(dir) + `}}`
	}
	if err := os.WriteFile(filepath.Join(cfg, "products.json"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := sprintNow
	sprintNow = func() time.Time { return time.Date(2026, 3, 1, 0, 0, 0, 0, time.Local) }
	t.Cleanup(func() { sprintNow = prev })
	return dir
}

func writeSprintPage(t *testing.T, dir, label string, done int) {
	t.Helper()
	body := "---\nvelocity_done: " + strconv.Itoa(done) + "\n---\n"
	if err := os.WriteFile(filepath.Join(dir, label+".md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runStdin(stdin string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := executeWith(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func TestSprintNextEstimate(t *testing.T) {
	dir := sprintEnv(t, true)
	writeSprintPage(t, dir, "sprint-2026-01", 13)
	code, out, errs := run("run", "sprint", "next")
	want := "sprint-2026-02\ncapacity: estimate (1 of 3 sprint pages with velocity)\n"
	if code != 0 || out != want || errs != "" {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestSprintNextMeanText(t *testing.T) {
	dir := sprintEnv(t, true)
	writeSprintPage(t, dir, "sprint-2026-01", 13)
	writeSprintPage(t, dir, "sprint-2026-02", 10)
	writeSprintPage(t, dir, "sprint-2026-03", 12)
	code, out, errs := run("run", "sprint", "next")
	want := "sprint-2026-04\ncapacity: mean of last 3: 11.7 points (sprint-2026-01: 13, sprint-2026-02: 10, sprint-2026-03: 12)\n"
	if code != 0 || out != want || errs != "" {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestSprintNextJSON(t *testing.T) {
	dir := sprintEnv(t, true)
	writeSprintPage(t, dir, "sprint-2026-01", 13)
	writeSprintPage(t, dir, "sprint-2026-02", 10)
	writeSprintPage(t, dir, "sprint-2026-03", 12)
	code, out, errs := run("run", "sprint", "next", "--json")
	want := `{
  "label": "sprint-2026-04",
  "company_path": ` + jsonQuote(dir) + `,
  "capacity": {
    "source": "mean_of_last_3",
    "points": 11.7,
    "pages": [
      {
        "label": "sprint-2026-01",
        "velocity_done": 13
      },
      {
        "label": "sprint-2026-02",
        "velocity_done": 10
      },
      {
        "label": "sprint-2026-03",
        "velocity_done": 12
      }
    ]
  }
}
`
	if code != 0 || out != want || errs != "" {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestSprintNextJSONEstimate(t *testing.T) {
	dir := sprintEnv(t, true)
	code, out, errs := run("run", "sprint", "next", "--json")
	want := `{
  "label": "sprint-2026-01",
  "company_path": ` + jsonQuote(dir) + `,
  "capacity": {
    "source": "estimate",
    "points": null,
    "pages": []
  }
}
`
	if code != 0 || out != want || errs != "" {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestSprintNextNoCompany(t *testing.T) {
	sprintEnv(t, false)
	code, out, errs := run("run", "sprint", "next")
	want := "error: no company location; set one with: agent-config run company set --path <dir>\n"
	if code != 1 || out != "" || errs != want {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestSprintNextBadVelocityAndLast(t *testing.T) {
	dir := sprintEnv(t, true)
	if err := os.WriteFile(filepath.Join(dir, "sprint-2026-01.md"), []byte("---\nvelocity_done: x\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs := run("run", "sprint", "next")
	want := "error: " + filepath.Join(dir, "sprint-2026-01.md") + ": velocity_done must be a whole number of points, got \"x\"\n"
	if code != 1 || out != "" || errs != want {
		t.Errorf("%d %q %q", code, out, errs)
	}
	dir = sprintEnv(t, true)
	writeSprintPage(t, dir, "sprint-2026-99", 1)
	code, _, errs = run("run", "sprint", "next")
	if code != 1 || errs != "error: sprint-2026-99 is the last sprint number of 2026\n" {
		t.Errorf("%d %q", code, errs)
	}
}

func TestSprintUsageErrors(t *testing.T) {
	sprintEnv(t, true)
	for _, args := range [][]string{
		{"run", "sprint"}, {"run", "sprint", "bogus"}, {"run", "sprint", "next", "extra"}, {"run", "sprint", "tally", "extra"},
		{"run", "sprint", "next", "--runtime", "claude"}, {"run", "sprint", "next", "--bogus"},
	} {
		code, out, errs := runStdin("{}", args...)
		if code != 2 || out != "" || !strings.HasPrefix(errs, "error: ") {
			t.Errorf("%v: %d %q %q", args, code, out, errs)
		}
	}
}

const tallyDoc = `{"sprint":"sprint-2026-01","project":"ACG",
"columns":[{"slug":"to-do","isFinal":false},{"slug":"in-progress","isFinal":false},{"slug":"done","isFinal":true}],
"tasks":[
{"number":3,"title":"Add the thing","status":"done","labels":[{"name":"sprint-2026-01"},{"name":"P3"}]},
{"number":5,"title":"Wire","status":"in-progress","labels":[{"name":"sprint-2026-01"},{"name":"P5"}]},
{"number":10,"title":"None","status":"to-do","labels":[{"name":"sprint-2026-01"}]}]}`

func TestSprintTallyText(t *testing.T) {
	sprintEnv(t, false) // tally needs no company
	code, out, errs := runStdin(tallyDoc, "run", "sprint", "tally")
	want := `sprint-2026-01: 3 points done, 5 points in progress
done         ACG-3    3  Add the thing
in progress  ACG-5    5  Wire
to do        ACG-10   0  None
flag: ACG-10 has no P label; counted at 0
`
	if code != 0 || out != want || errs != "" {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestSprintTallyJSON(t *testing.T) {
	sprintEnv(t, false)
	code, out, errs := runStdin(tallyDoc, "run", "sprint", "tally", "--json")
	if code != 0 || errs != "" || !strings.Contains(out, `"points": {`) || !strings.Contains(out, `"excluded": []`) {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestSprintTallyTerminalStdin(t *testing.T) {
	sprintEnv(t, false)
	prev := sprintStdinIsTerminal
	sprintStdinIsTerminal = func(any) bool { return true }
	t.Cleanup(func() { sprintStdinIsTerminal = prev })
	code, out, errs := runStdin(tallyDoc, "run", "sprint", "tally")
	if code != 2 || out != "" || !strings.HasPrefix(errs, "error: run sprint tally reads its JSON from stdin; pipe it in") {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestSprintFlagBeforeSubcommand(t *testing.T) {
	sprintEnv(t, true)
	code, out, errs := run("run", "sprint", "--dry-run", "next")
	if code != 2 || out != "" || !strings.HasPrefix(errs, "error: ") {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestSprintTallyErrors(t *testing.T) {
	sprintEnv(t, false)
	code, out, errs := runStdin("{nope", "run", "sprint", "tally")
	if code != 1 || out != "" || !strings.HasPrefix(errs, "error: run sprint tally: stdin is not valid JSON: ") {
		t.Errorf("%d %q %q", code, out, errs)
	}
}
