package basic_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// TestRaisedMinimum: a machine that has a clone refuses every read and write once the plan repo needs a newer agi, also
// when the remote is out of reach later. It loses nothing, and goes on after the update, or when the minimum is lowered.
func TestRaisedMinimum(t *testing.T) {
	old := version.Version
	t.Cleanup(func() { version.Version = old })
	version.Version = "0.37.0"
	w := Start(t)
	a, b := w.A, w.B
	needs := func(from, to string) {
		Upstream(w.R, func(git func(args ...string)) {
			w.R.A.Write(planrepo.SettingsFile, strings.Replace(w.R.A.Read(planrepo.SettingsFile), from, to, 1))
			git("commit", "-q", "-a", "-m", "minimum")
		})
	}
	ask := func(sql string) error {
		b.M.Use()
		_, err := planstore.Query(t.Context(), As(b, "ben", "s1"), sql, planstore.Options{})
		return err
	}
	refused := func() {
		t.Helper()
		for _, sql := range []string{"SELECT id FROM tickets", "UPDATE tickets SET status = 'done' WHERE id = 'T1'"} {
			if err := ask(sql); !errors.Is(err, planrepo.ErrTooOld) || !strings.Contains(err.Error(), "agi 0.38.0") || !strings.Contains(err.Error(), "agi self-update") {
				t.Errorf("%s: %v", sql, err)
			}
		}
	}

	needs(`"0.30.0"`, `"0.38.0"`)
	body := Plan + "tickets/T1.md"
	Contains(t, b.Command(false, func() {
		refused()
		b.Write(body, "typed meanwhile\n")
	}), "needs agi 0.38.0")
	Offline(w, b, refused)
	needs(`"format": 1`, `"format": one`)
	Contains(t, b.Command(false, refused), "invalid JSON")
	needs(`"format": one`, `"format": 1`)
	Contains(t, b.Command(false, nil), "needs agi 0.38.0")
	if got := len(Files(b, Plan+"progress/events")); got != 0 {
		t.Errorf("%d events were written", got)
	}

	version.Version = "0.38.0"
	if err := ask("SELECT id FROM tickets"); err != nil {
		t.Errorf("after the update, before a sync: %v", err)
	}
	b.Quiet(nil)
	a.Quiet(nil)
	if a.Read(body) != "typed meanwhile\n" || !strings.Contains(b.Read(planrepo.SettingsFile), "0.38.0") {
		t.Error("what waited did not arrive")
	}

	needs(`"0.38.0"`, `"0.39.0"`)
	Contains(t, b.Command(false, nil), "needs agi 0.39.0")
	needs(`"0.39.0"`, `"0.38.0"`)
	// A new clone goes by its own files alone.
	if err := os.Rename(b.C.Root, filepath.Join(t.TempDir(), "old")); err != nil {
		t.Fatal(err)
	}
	b.M.Use()
	if o, err := b.C.Open(t.Context(), Yes, TestLimit); err != nil {
		t.Errorf("a new clone: %+v, %v", o, err)
	}
	needs(`"0.38.0"`, `"0.39.0"`)
	Contains(t, b.Command(false, nil), "needs agi 0.39.0")
	needs(`"0.39.0"`, `"0.38.0"`)
	b.Quiet(func() {
		if err := ask("SELECT id FROM tickets"); err != nil {
			t.Errorf("after the minimum was lowered: %v", err)
		}
	})
	b.Clean()
}
