package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

func claimFixture(t *testing.T) {
	t.Helper()
	mustRun(t, "run", "plan", "new", "feat", "demo", "build it")
	for _, id := range []string{"T1", "T2"} {
		mustRun(t, "run", "query", "INSERT INTO tickets (id, epic_id, kind, title, outcome, done_when, size, touches, tracker_id) VALUES ('"+
			id+"', NULL, 'story', 'Title "+id+"', 'o', 'd', 'P1', 'x', 'SHOP-"+id[1:]+"')")
	}
}

// TestClaim: the command says after its push whether the claim counts.
func TestClaim(t *testing.T) {
	r, a, b, on := syncMachines(t)
	claimFixture(t)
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
	fails("SHOP-1 belongs to ", "run", "claim", "T1")
	fails("so the claim is not stale", "run", "claim", "T1", "--take-over")
	fails("only they can release it", "run", "claim", "T1", "--release")
	fails("nobody has SHOP-2", "run", "claim", "T2", "--take-over")
	fails("nobody has SHOP-2", "run", "claim", "T2", "--release")
	fails("has the ticket T9", "run", "claim", "T9")
	fails("do not go together", "run", "claim", "T1", "--take-over", "--release")
	fails("name the ticket", "run", "claim", "--release")
	if out, _ := mustRun(t, "run", "claim"); !strings.Contains(out, "SHOP-1  claimed  ") || !strings.Contains(out, "(session s1") {
		t.Errorf("out = %q", out)
	}

	// Offline the claim is pending. Meanwhile the other machine claims the ticket, so the claim is lost.
	if err := os.Rename(r.Remote, r.Remote+".away"); err != nil {
		t.Fatal(err)
	}
	if out, errs := mustRun(t, "run", "claim", "T2"); !strings.HasPrefix(out, "pending SHOP-2: Title T2\n") || !strings.Contains(errs, "could not reach") {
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
	mustRun(t, "run", "claim", "T2")
	on(r.B, b)
	t.Setenv("T3CODE_THREAD_ID", "s2")
	if _, errs := mustRun(t, "status"); !strings.Contains(errs, "(Title T2) belongs to ") || !strings.Contains(errs, "your claim is released") {
		t.Errorf("err = %q", errs)
	}

	on(r.A, a)
	t.Setenv("T3CODE_THREAD_ID", "s3")
	fails("That is you in another session: --take-over", "run", "claim", "T1")
	if out, _ := mustRun(t, "run", "claim", "T1", "--take-over"); !strings.Contains(out, "claimed SHOP-1: Title T1, taken over from ") {
		t.Errorf("out = %q", out)
	}
	if out, _ := mustRun(t, "run", "claim", "T1", "--release"); out != "released SHOP-1\n" {
		t.Errorf("out = %q", out)
	}
	mustRun(t, "run", "query", "UPDATE tickets SET status = 'done' WHERE id = 'T2'")
	if out, _ := mustRun(t, "run", "claim"); out != "no open claims\n" {
		t.Errorf("a claim of a done ticket is listed: %q", out)
	}
}

// TestClaimLostInTheRace: another machine pushes its claim while the command runs. The exit code says so.
func TestClaimLostInTheRace(t *testing.T) {
	r, a, b, on := syncMachines(t)
	claimFixture(t)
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
		if code, out, errs := run("run", "claim", "T1"); code != ExitOK || !strings.HasPrefix(out, "claimed ") {
			t.Errorf("the rival: code=%d out=%q err=%q", code, out, errs)
		}
		return nil
	})
	code, out, errs := run("run", "claim", "T1")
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
		"claim":   {nil, []string{"run", "claim", "T1"}, "pending SHOP-1: Title T1\nThis agi is too old to push the claim"},
		"release": {[]string{"run", "claim", "T1"}, []string{"run", "claim", "T1", "--release"}, "released SHOP-1 (on this machine;"},
	} {
		t.Run(name, func(t *testing.T) {
			r, a, _, on := syncMachines(t)
			claimFixture(t)
			if tc.before != nil {
				mustRun(t, tc.before...)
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
			if out, errs := mustRun(t, tc.args...); !strings.HasPrefix(out, tc.want) || !strings.Contains(errs, "too old") {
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
