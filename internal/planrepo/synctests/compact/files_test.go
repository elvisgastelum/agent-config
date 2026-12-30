package compact_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// TestOnlyFoldedEventsGo: the sync shares the deletion of an event only when a snapshot folded that very content.
func TestOnlyFoldedEventsGo(t *testing.T) {
	t.Run("not folded", func(t *testing.T) {
		w, _, last := Folded(t)
		w.A.Quiet(func() { Set(w.A, "ana", "T1", "todo") })
		want := State(w.A)
		names := Files(w.A, Events)
		Remove(w.A, Events+filepath.Base(names[2]), last)
		Contains(t, w.A.Command(false, nil), filepath.Base(names[2])+" "+BroughtBack)
		if len(Files(w.A, Events)) != 2 {
			t.Error(Files(w.A, Events))
		}
		w.Same(t, want)
	})
	t.Run("another content", func(t *testing.T) {
		w, _, last := Folded(t)
		w.A.Quiet(func() { w.A.Write(last, strings.Replace(w.A.Read(last), "done", "todo", 1)) })
		want := State(w.A)
		if want[0][0][2] != "todo" {
			t.Fatal(want)
		}
		Remove(w.A, last)
		Contains(t, w.A.Command(false, nil), last+" "+BroughtBack)
		w.Same(t, want)
		*w.Clock = w.Clock.Add(31 * Day)
		w.A.Quiet(func() { // and a compaction folds it again before it can go
			if rep := Compact(w.A, false); rep.Deleted != 1 || rep.Folded != 1 {
				t.Errorf("%+v", rep)
			}
		})
		w.Same(t, want)
		*w.Clock = w.Clock.Add(31 * Day)
		w.A.Quiet(func() {
			if rep := Compact(w.A, false); rep.Deleted != 1 {
				t.Errorf("%+v", rep)
			}
		})
		w.Same(t, want)
	})
	t.Run("the snapshot is deleted here", func(t *testing.T) {
		w, _, _ := Folded(t)
		want := State(w.A)
		Remove(w.A, Snapshots+filepath.Base(Files(w.A, Snapshots)[0]))
		Contains(t, w.A.Command(false, nil), BroughtBack)
		w.Same(t, want)
	})
	t.Run("the snapshot is deleted for everyone meanwhile", func(t *testing.T) {
		w, _, last := Folded(t)
		want := State(w.A)
		*w.Clock = w.Clock.Add(31 * Day)
		if said := w.A.Command(true, func() { Compact(w.A, false) }); said != "" {
			t.Error(said)
		}
		if w.A.Read(last) != "" {
			t.Fatal("the event is there")
		}
		DeleteForEveryone(w.R, Snapshots+filepath.Base(Files(w.A, Snapshots)[0]))
		Contains(t, w.A.Command(false, nil), BroughtBack)
		w.Same(t, want)
	})
}

// TestCompactLeaves: what a compaction does not take.
func TestCompactLeaves(t *testing.T) {
	w := Start(t)
	a := w.A
	token := "ghp_" + strings.Repeat("a1", 20)
	Upstream(w.R, func(git func(args ...string)) { // as a team that had it before the scan
		w.R.A.Write(Events+"01kcn40wg00001.json", fmt.Sprintf(`{"table": "tickets", "key": {"id": "T1"}, "field": "title", "value": %q, "time": "2026-12-01T10:00:00.000Z"}`+"\n", token))
		w.R.A.Write(Events+"01kcn40wg00002.json", fmt.Sprintf(`{"table": "tickets", "key": {"id": "T1"}, "field": "status", "value": "done", "time": %q}`+"\n", w.Clock.Add(48*time.Hour).UTC().Format(time.RFC3339)))
		w.R.A.Write(Events+"01kcn40wg00003.json", `{"table": "tickets", "key": {"id": "T2"}, "field": "status", "value": "done", "time": "2026-12-01T10:00:00.000Z"}`+"\n")
		git("add", "-A")
		git("commit", "-q", "-m", "by hand")
	})
	a.Quiet(func() {
		if rep := Compact(a, false); rep.Folded != 1 || rep.Left != 2 {
			t.Errorf("%+v", rep)
		}
	})
	if text := a.Read(Snapshots + filepath.Base(Files(a, Snapshots)[0])); strings.Contains(text, token) {
		t.Error("the secret is in the snapshot")
	}
	// A plan with a damaged event is not touched.
	a.Write(Events+"01kcn40wg00004.json", "{}\n")
	a.M.Use()
	if _, err := As(a, "x", "").Compact(t.Context(), false); err == nil || !strings.Contains(err.Error(), "01kcn40wg00004") {
		t.Errorf("err = %v", err)
	}
	Remove(a, Events+"01kcn40wg00004.json")
	// Nor is one whose claims are not settled.
	at := w.Clock.UTC().Format(time.RFC3339)
	for _, id := range []string{"01kcn40wg00005", "01kcn40wg00006"} {
		a.Write(Events+id+".json", fmt.Sprintf(`{"table": "claims", "key": {"claim_id": %q, "ticket_id": "T1"}, "field": "*", "value": {}, "time": %q, "actor": "ana"}`+"\n", id, at))
	}
	if _, err := As(a, "x", "").Compact(t.Context(), false); err == nil || !strings.Contains(err.Error(), "more than one open claim") {
		t.Errorf("err = %v", err)
	}
}

// TestSecretTakenOut: a person takes a secret out of the files, as docs/plan-repo.md says, and every machine reads the
// plan without it, before and after the file of the event is gone.
func TestSecretTakenOut(t *testing.T) {
	for _, gone := range []bool{false, true} {
		t.Run(fmt.Sprintf("the event is gone %t", gone), func(t *testing.T) {
			w := Start(t)
			a := w.A
			a.Quiet(func() { Query(a, "ana", "UPDATE tickets SET title = 'the password is hunter2' WHERE id = 'T1'") })
			a.Quiet(func() { Compact(a, false) })
			*w.Clock = w.Clock.Add(31 * Day)
			if gone {
				a.Quiet(func() { Compact(a, false) })
			}
			w.B.Quiet(nil)
			a.Quiet(func() {
				for _, dir := range []string{Events, Snapshots} {
					for _, file := range Files(a, dir) {
						name := dir + filepath.Base(file)
						a.Write(name, strings.ReplaceAll(a.Read(name), "hunter2", "gone"))
					}
				}
			})
			want := State(a)
			if want[0][0][1] != "the password is gone" {
				t.Fatal(want)
			}
			w.Same(t, want)
			for range 2 { // the edited event is folded again, and goes later
				a.Quiet(func() { Compact(a, false) })
				w.Same(t, want)
				*w.Clock = w.Clock.Add(31 * Day)
			}
			if n := len(Files(w.B, Events)); n != 0 {
				t.Errorf("%d events are left", n)
			}
		})
	}
}

// TestSpoiledSnapshot: a snapshot that is damaged, or that lost something, stays on the machine.
func TestSpoiledSnapshot(t *testing.T) {
	w, _, last := Folded(t)
	*w.Clock = w.Clock.Add(31 * Day)
	w.A.Quiet(func() { Compact(w.A, false) })
	want := State(w.A)
	w.Same(t, want)
	name := Snapshots + filepath.Base(Files(w.A, Snapshots)[0])
	good := w.A.Read(name)
	s, err := planrepo.DecodeSnapshot([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSuffix(filepath.Base(last), ".json")
	encode := func(change func(s planrepo.Snapshot) planrepo.Snapshot) string {
		c := planrepo.Snapshot{Time: s.Time, Folded: map[string]string{}, Events: map[string][]byte{id: s.Events[id]}}
		for id, blob := range s.Folded {
			c.Folded[id] = blob
		}
		text, err := change(c).Encode()
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	const only = "only the text in the value of an event may change"
	for _, c := range []struct{ what, text, says string }{
		{"empty", "{}", "damaged snapshot"},
		{"an event is missing", encode(func(s planrepo.Snapshot) planrepo.Snapshot { delete(s.Events, id); return s }), only},
		{"another hash", encode(func(s planrepo.Snapshot) planrepo.Snapshot { s.Folded[id] = strings.Repeat("a", 40); return s }), only},
		{"another time", encode(func(s planrepo.Snapshot) planrepo.Snapshot { s.Time = s.Time.Add(-Day); return s }), only},
		{"another field", strings.Replace(good, `\"status\"`, `\"title\"`, 1), only},
		{"another type", strings.Replace(good, `\"done\"`, "null", 1), only},
	} {
		if c.text == good {
			t.Fatal(c.what)
		}
		w.A.Write(name, c.text)
		Contains(t, w.A.Command(false, nil), name, c.says, "Delete the file")
		w.B.Quiet(nil)
		if got := State(w.B); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: b reads %v", c.what, got)
		}
		Remove(w.A, name)
		Contains(t, w.A.Command(false, nil), BroughtBack)
		if w.A.Read(name) != good {
			t.Errorf("%s: another version came back", c.what)
		}
	}
	// A commit made by hand does not get past the push either.
	w.A.Write(name, "{}")
	w.A.Git("commit", "-q", "-a", "-m", "by hand")
	Contains(t, w.A.Command(false, nil), "damaged snapshot", "made by hand")
	w.B.Quiet(nil)
	if got := State(w.B); !reflect.DeepEqual(got, want) {
		t.Errorf("b reads %v", got)
	}
}

// TestOlderTextComesBack: an event whose file has the text of an older snapshot again stays, because the newer snapshot
// has another text.
func TestOlderTextComesBack(t *testing.T) {
	w, _, last := Folded(t)
	text := w.A.Read(last)
	w.A.Quiet(func() { w.A.Write(last, strings.Replace(text, "done", "todo", 1)) })
	w.A.Quiet(func() { Compact(w.A, false) })
	w.A.Quiet(func() { w.A.Write(last, text) })
	want := State(w.A)
	Remove(w.A, last)
	Contains(t, w.A.Command(false, nil), last+" "+BroughtBack)
	w.Same(t, want)
}

// TestAllowedTextBeside: a text that a person allowed can look like another secret beside a second event. It does not
// stop the compaction.
func TestAllowedTextBeside(t *testing.T) {
	w := Start(t)
	a := w.A
	header := "-----BEGIN " + "PRIVATE KEY-----"
	a.M.Use()
	example := filepath.Join(a.TempDir(), "example")
	if err := os.WriteFile(example, []byte("{\"value\": \"the "+header+" line\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := a.C.AllowSecrets(t.Context(), example, Yes); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	a.Quiet(func() {
		Query(a, "ana", "UPDATE tickets SET title = 'the "+header+" line' WHERE id = 'T1'")
		Query(a, "ana", "UPDATE tickets SET pr_url = 'https://example.com/"+strings.Repeat("Ab1c", 12)+"' WHERE id = 'T2'")
	})
	want := State(a)
	a.Quiet(func() {
		if rep := Compact(a, false); rep.Folded != 2 || rep.Left != 0 || rep.Snapshots != 2 {
			t.Errorf("%+v", rep)
		}
	})
	w.Same(t, want)
}

// redact takes a text out of the snapshots of the machine.
func redact(m *Machine, secret string) {
	m.Helper()
	for _, file := range Files(m, Snapshots) {
		name := Snapshots + filepath.Base(file)
		m.Write(name, strings.ReplaceAll(m.Read(name), secret, "gone"))
	}
}

// TestTwoSecretsTakenOut: two people edit different events of one snapshot at once. Of one event only the same edit
// merges.
func TestTwoSecretsTakenOut(t *testing.T) {
	w := Start(t)
	a, b := w.A, w.B
	a.Quiet(func() {
		Query(a, "ana", "UPDATE tickets SET title = 'first1' WHERE id = 'T1'")
		Query(a, "ana", "UPDATE tickets SET title = 'second2' WHERE id = 'T2'")
	})
	a.Quiet(func() { Compact(a, false) })
	*w.Clock = w.Clock.Add(31 * Day)
	a.Quiet(func() { Compact(a, false) })
	b.Quiet(nil)
	if said := b.Command(true, func() { redact(b, "second2") }); said != "" {
		t.Fatal(said)
	}
	a.Quiet(func() { redact(a, "first1") })
	b.Quiet(nil)
	a.Quiet(nil)
	want := State(a)
	if want[0][0][1] != "gone" || want[0][1][1] != "gone" {
		t.Errorf("%v", want)
	}
	w.Same(t, want)

	name := Snapshots + filepath.Base(Files(a, Snapshots)[0])
	b.Command(true, func() { b.Write(name, strings.Replace(b.Read(name), "gone", "b", 1)) })
	a.Quiet(func() { a.Write(name, strings.Replace(a.Read(name), "gone", "a", 1)) })
	Contains(t, b.Command(false, nil), name, "agi cannot merge the two")
}

// TestSecretStaysOut: a machine that compacted offline, before a secret was taken out of a snapshot, does not bring it
// back.
func TestSecretStaysOut(t *testing.T) {
	w := Start(t)
	a, b := w.A, w.B
	a.Quiet(func() { Query(a, "ana", "UPDATE tickets SET title = 'hunter2' WHERE id = 'T1'") })
	b.Quiet(nil)
	a.Quiet(func() { Compact(a, false) })
	b.Command(true, func() { Compact(b, false) }) // later, so its id is higher
	*w.Clock = w.Clock.Add(31 * Day)
	a.Quiet(func() { Compact(a, false) })
	a.Quiet(func() { redact(a, "hunter2") })
	want := State(a)
	if want[0][0][1] != "gone" {
		t.Fatal(want)
	}
	b.Quiet(nil)
	w.Same(t, want)
}
