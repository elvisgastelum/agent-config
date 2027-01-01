package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// claimFixture makes a plan with two tickets and returns their ids.
func claimFixture(t *testing.T) (t1, t2 string) {
	t.Helper()
	mustRun(t, "run", "plan", "new", "feat", "demo", "build it")
	ticket := func(n string) string {
		return addRecord(t, "INSERT INTO tickets (epic_id, kind, title, outcome, done_when, size, touches, tracker_id) VALUES (NULL, 'story', 'Title T"+n+"', 'o', 'd', 'P1', 'x', 'SHOP-"+n+"')")
	}
	return ticket("1"), ticket("2")
}

// addRecord runs the INSERT and returns the id that agi made.
func addRecord(t *testing.T, sql string) string {
	t.Helper()
	out, _ := mustRun(t, "run", "query", "--json", sql+" RETURNING id")
	id := regexp.MustCompile(`"[A-Z]{3}-[0-9A-Z]+"`).FindString(out)
	if id == "" {
		t.Fatalf("%s: no id in %s", sql, out)
	}
	return strings.Trim(id, `"`)
}

// TestClaim: the command says after its push whether the claim counts.
func TestClaim(t *testing.T) {
	r, a, b, on := syncMachines(t)
	t1, t2 := claimFixture(t)
	fails := func(want string, args ...string) {
		t.Helper()
		if code, out, errs := run(args...); code == ExitOK || out != "" || !strings.Contains(errs, want) {
			t.Errorf("%v: code=%d out=%q err=%q, want %q", args, code, out, errs, want)
		}
	}
	if out, _ := mustRun(t, "run", "claim"); out != "no open claims\n" {
		t.Errorf("out = %q", out)
	}
	t.Setenv("T3CODE_THREAD_ID", "s1")
	for range 2 { // the second time it is already theirs
		if out, errs := mustRun(t, "run", "claim", "shop-1"); out != "claimed SHOP-1: Title T1\n" || errs != "" {
			t.Errorf("out = %q, err = %q", out, errs)
		}
	}
	on(r.B, b)
	t.Setenv("T3CODE_THREAD_ID", "s2")
	fails("SHOP-1 belongs to ", "run", "claim", t1)
	fails("so the claim is not stale", "run", "claim", t1, "--take-over")
	fails("only they can release it", "run", "claim", t1, "--release")
	fails("nobody has SHOP-2", "run", "claim", t2, "--take-over")
	fails("nobody has SHOP-2", "run", "claim", t2, "--release")
	fails("has the ticket T9", "run", "claim", "T9")
	fails("do not go together", "run", "claim", t1, "--take-over", "--release")
	fails("name the ticket", "run", "claim", "--release")
	if out, _ := mustRun(t, "run", "claim"); !strings.Contains(out, "SHOP-1  claimed  ") || !strings.Contains(out, "(session s1") {
		t.Errorf("out = %q", out)
	}

	// Offline the claim is pending. Meanwhile the other machine claims the ticket, so the claim is lost.
	if err := os.Rename(r.Remote, r.Remote+".away"); err != nil {
		t.Fatal(err)
	}
	if out, errs := mustRun(t, "run", "claim", t2); !strings.HasPrefix(out, "pending SHOP-2: Title T2\n") || !strings.Contains(errs, "could not reach") {
		t.Errorf("out = %q, err = %q", out, errs)
	}
	if out, _ := mustRun(t, "run", "claim"); !strings.Contains(out, "SHOP-2  pending  ") {
		t.Errorf("out = %q", out)
	}
	if err := os.Rename(r.Remote+".away", r.Remote); err != nil {
		t.Fatal(err)
	}
	on(r.A, a)
	t.Setenv("T3CODE_THREAD_ID", "s1")
	mustRun(t, "run", "claim", t2)
	on(r.B, b)
	t.Setenv("T3CODE_THREAD_ID", "s2")
	if _, errs := mustRun(t, "status"); !strings.Contains(errs, "(Title T2) belongs to ") || !strings.Contains(errs, "your claim is released") {
		t.Errorf("err = %q", errs)
	}

	on(r.A, a)
	t.Setenv("T3CODE_THREAD_ID", "s3")
	fails("That is you in another session: --take-over", "run", "claim", t1)
	if out, _ := mustRun(t, "run", "claim", t1, "--take-over"); !strings.Contains(out, "claimed SHOP-1: Title T1, taken over from ") {
		t.Errorf("out = %q", out)
	}
	if out, _ := mustRun(t, "run", "claim", t1, "--release"); out != "released SHOP-1\n" {
		t.Errorf("out = %q", out)
	}
	mustRun(t, "run", "query", "UPDATE tickets SET status = 'done' WHERE id = '"+t2+"'")
	if out, _ := mustRun(t, "run", "claim"); out != "no open claims\n" {
		t.Errorf("a claim of a done ticket is listed: %q", out)
	}
}

// TestClaimLostInTheRace: another machine pushes its claim while the command runs. The exit code says so.
func TestClaimLostInTheRace(t *testing.T) {
	r, a, b, on := syncMachines(t)
	t1, _ := claimFixture(t)
	raced := false
	planrepo.SetAt(t, func(string, string) error {
		if raced {
			return nil
		}
		// The claim of this command is written, and its fetch is over.
		if found, err := a.Clone.ClaimEvents(); err != nil || len(found) == 0 {
			return err
		}
		raced = true
		on(r.B, b)
		defer on(r.A, a)
		if code, out, errs := run("run", "claim", t1); code != ExitOK || !strings.HasPrefix(out, "claimed ") {
			t.Errorf("the rival: code=%d out=%q err=%q", code, out, errs)
		}
		return nil
	})
	code, out, errs := run("run", "claim", t1)
	if code != ExitFailure || out != "" || !strings.Contains(errs, "error: lost SHOP-1: it belongs to ") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
	if !raced {
		t.Error("nobody raced")
	}
}

// TestClaimMeetsARaisedMinimum: somebody raises the minimum while the command runs. The claim waits on this machine, which
// is no failure, and later commands refuse.
func TestClaimMeetsARaisedMinimum(t *testing.T) {
	for name, tc := range map[string]struct {
		before []string
		args   []string
		want   string
	}{
		"claim":   {nil, []string{"run", "claim"}, "pending SHOP-1: Title T1\nThis agi is too old to push the claim"},
		"release": {[]string{"run", "claim"}, []string{"run", "claim", "--release"}, "released SHOP-1 (on this machine;"},
	} {
		t.Run(name, func(t *testing.T) {
			r, a, _, on := syncMachines(t)
			t1, _ := claimFixture(t)
			if tc.before != nil {
				mustRun(t, append(tc.before, t1)...)
			}
			events := func() int {
				files, err := filepath.Glob(filepath.Join(a.Clone.Plans, "*", "*", "progress", "events", "*.json"))
				if err != nil {
					t.Fatal(err)
				}
				return len(files)
			}
			had := events()
			raced := false
			planrepo.SetAt(t, func(string, string) error {
				if raced || events() == had {
					return nil
				}
				raced = true
				planrepotest.Upstream(r, func(git func(args ...string)) {
					r.A.Write(planrepo.SettingsFile, strings.Replace(r.A.Read(planrepo.SettingsFile), `"format": 1`, `"format": 9`, 1))
					git("commit", "-q", "-a", "-m", "newer")
				})
				on(r.A, a)
				return nil
			})
			if out, errs := mustRun(t, append(tc.args, t1)...); !strings.HasPrefix(out, tc.want) || !strings.Contains(errs, "too old") {
				t.Errorf("out = %q, err = %q", out, errs)
			}
			if code, _, errs := run("run", "claim"); !raced || code == ExitOK || !strings.Contains(errs, "error: ") || !strings.Contains(errs, "too old") {
				t.Errorf("raced %v; later: code=%d err=%q", raced, code, errs)
			}
		})
	}
}

// TestClaimNeedsAPlanRepo: without one nothing decides who was first.
func TestClaimNeedsAPlanRepo(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	contentEnv(t) // hides git
	t.Setenv("PATH", filepath.Dir(git))
	saveInstalls(t, "", "planning")
	t.Chdir(repo)
	if code, out, errs := run("run", "claim", "T1"); code != ExitUsage || out != "" || !strings.Contains(errs, "not connected to a plan repo") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
}
