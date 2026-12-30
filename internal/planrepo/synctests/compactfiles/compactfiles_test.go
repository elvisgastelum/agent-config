// Package compactfiles_test has which files of events and snapshots the sync lets go, and what it does with damaged
// and changed ones.
package compactfiles_test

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

// TestChangedEventLeavesTheSnapshot: what somebody made of an event, whatever it is, wins over the text in a snapshot
// that waits for its push. That snapshot goes, since the plan repo has all of its events.
func TestChangedEventLeavesTheSnapshot(t *testing.T) {
	for _, now := range []string{"null", "[]", `"-----BEGIN ` + `PRIVATE KEY-----"`} {
		t.Run(now, func(t *testing.T) {
			w := Start(t)
			a, b := w.A, w.B
			a.Quiet(func() {
				Query(a, "ana", "UPDATE tickets SET pr_url = 'https://hunter2@h/x' WHERE id = 'T1'")
				Query(a, "ana", "UPDATE tickets SET pr_url = 'https://h/y' WHERE id = 'T2'")
			})
			b.Quiet(nil)
			want := State(a)
			Offline(w, b, func() {
				if rep := Compact(b, false); rep.Folded != 2 {
					t.Errorf("%+v", rep)
				}
			})
			name := Events + filepath.Base(Files(a, Events)[0])
			good := a.Read(name)
			a.M.Use()
			edit := strings.Replace(good, `"https://hunter2@h/x"`, now, 1)
			if strings.Contains(now, "PRIVATE") {
				example := filepath.Join(a.TempDir(), "example")
				if err := os.WriteFile(example, []byte(edit), 0o600); err != nil {
					t.Fatal(err)
				}
				if n, err := a.C.AllowSecrets(t.Context(), example, Yes); n != 1 || err != nil {
					t.Fatal(n, err)
				}
			}
			a.Quiet(func() { a.Write(name, edit) })
			if now == "[]" { // no value of an event: b takes it in, and the file is repaired later
				b.Quiet(nil)
				a.Quiet(func() { a.Write(name, good) })
			} else {
				want = State(a)
				a.Quiet(func() { Compact(a, false) })
				*w.Clock = w.Clock.Add(31 * Day)
				a.Quiet(func() { Compact(a, false) })
				if now == "null" && len(Files(a, Events)) != 0 {
					t.Error("the event is left")
				}
				b.Quiet(nil)
			}
			w.Same(t, want)
			for _, file := range Files(b, Snapshots) {
				if text := b.Read(Snapshots + filepath.Base(file)); strings.Contains(text, "hunter2") {
					t.Error(text)
				}
			}
			if n, m := len(Files(b, Snapshots)), len(Files(a, Snapshots)); n != m {
				t.Errorf("%d and %d snapshots", n, m)
			}
		})
	}
}

// TestRestLooksLikeASecret: without the event that somebody changed, the rest of a snapshot can look like a secret that
// nobody could allow. The sync of the machine that made it goes on, also when a person took a secret out of the snapshot.
func TestRestLooksLikeASecret(t *testing.T) {
	for _, edited := range []bool{false, true} {
		t.Run(fmt.Sprintf("edited %t", edited), func(t *testing.T) { restLooksLikeASecret(t, edited) })
	}
}

func restLooksLikeASecret(t *testing.T, edited bool) {
	w := Start(t)
	a, b := w.A, w.B
	header := "-----BEGIN " + "PRIVATE KEY-----"
	for _, m := range []*Machine{a, b} {
		m.M.Use()
		example := filepath.Join(m.TempDir(), "example")
		if err := os.WriteFile(example, []byte("{\"value\": \"the "+header+" line\"}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if n, err := m.C.AllowSecrets(t.Context(), example, Yes); n != 1 || err != nil {
			t.Fatal(n, err)
		}
	}
	a.Quiet(func() {
		Query(a, "ana", "UPDATE tickets SET title = 'the "+header+" line' WHERE id = 'T1'")
		Query(a, "ana", "UPDATE tickets SET title = 'a ----- line' WHERE id = 'T2'")
		Query(a, "ana", "UPDATE tickets SET pr_url = 'https://example.com/"+strings.Repeat("Ab1c", 12)+"' WHERE id = 'T2'")
		Query(a, "ana", "UPDATE tickets SET pr_url = 'https://hunter2@h/x' WHERE id = 'T1'")
	})
	b.Quiet(nil)
	Offline(w, b, func() {
		if rep := Compact(b, false); rep.Folded != 4 || rep.Snapshots != 1 {
			t.Errorf("%+v", rep)
		}
	})
	if edited {
		b.Command(true, func() {
			Redact(b, "hunter2")
			last := Events + filepath.Base(Files(b, Events)[3])
			b.Write(last, strings.Replace(b.Read(last), "hunter2", "gone", 1))
		})
	}
	name := Events + filepath.Base(Files(a, Events)[1])
	a.Quiet(func() { a.Write(name, strings.Replace(a.Read(name), "a ----- line", "a line", 1)) })
	b.Quiet(nil)
	want := State(b)
	if want[0][1][1] != "a line" || edited != (want[0][0][3] == "https://gone@h/x") {
		t.Error(want)
	}
	w.Same(t, want)
	b.Quiet(func() { // nothing is lost: it can fold them again
		if rep := Compact(b, false); rep.Folded != 4 {
			t.Errorf("%+v", rep)
		}
	})
	w.Same(t, want)
}

// TestTwoEditsLookLikeASecret: a person took a secret out of two events, in their files and in the snapshot that waits.
// Without the events between them the two edited texts can look like another secret. The sync goes on, and the secret
// stays out of the plan and of every file, also when only snapshots are left.
func TestTwoEditsLookLikeASecret(t *testing.T) {
	for i, changed := range map[int]string{1: "a ----- line", 3: "https://h/x"} {
		t.Run(fmt.Sprintf("event %d changed", i), func(t *testing.T) {
			w := Start(t)
			a, b := w.A, w.B
			header := "-----BEGIN " + "PRIVATE KEY-----"
			for _, m := range []*Machine{a, b} {
				m.M.Use()
				example := filepath.Join(m.TempDir(), "example")
				if err := os.WriteFile(example, []byte("{\"value\": \"the "+header+" line\"}\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				if n, err := m.C.AllowSecrets(t.Context(), example, Yes); n != 1 || err != nil {
					t.Fatal(n, err)
				}
			}
			a.Quiet(func() {
				Query(a, "ana", "UPDATE tickets SET title = 'the "+header+" line hunter2' WHERE id = 'T1'")
				Query(a, "ana", "UPDATE tickets SET title = 'a ----- line' WHERE id = 'T2'")
				Query(a, "ana", "UPDATE tickets SET pr_url = 'https://hunter2@example.com/"+strings.Repeat("Ab1c", 12)+"' WHERE id = 'T2'")
				Query(a, "ana", "UPDATE tickets SET pr_url = 'https://h/x' WHERE id = 'T1'")
			})
			b.Quiet(nil)
			Offline(w, b, func() {
				if rep := Compact(b, false); rep.Folded != 4 || rep.Snapshots != 1 {
					t.Errorf("%+v", rep)
				}
			})
			if said := b.Command(true, func() {
				Redact(b, "hunter2")
				for _, file := range Files(b, Events) {
					name := Events + filepath.Base(file)
					b.Write(name, strings.Replace(b.Read(name), "hunter2", "gone", 1))
				}
			}); said != "" {
				t.Fatal(said)
			}
			name := Events + filepath.Base(Files(a, Events)[i])
			a.Quiet(func() { a.Write(name, strings.Replace(a.Read(name), changed, "other", 1)) })
			b.Quiet(nil)
			want := State(b)
			if text := fmt.Sprint(want); strings.Contains(text, "hunter2") || strings.Count(text, "gone") != 2 || !strings.Contains(text, "other") {
				t.Error(want)
			}
			w.Same(t, want)
			for range 2 {
				b.Quiet(func() { Compact(b, false) })
				w.Same(t, want)
				*w.Clock = w.Clock.Add(31 * Day)
			}
			if n := len(Files(b, Events)); n != 0 {
				t.Errorf("%d events are left", n)
			}
			for _, file := range Files(b, Snapshots) {
				if strings.Contains(b.Read(Snapshots+filepath.Base(file)), "hunter2") {
					t.Errorf("the secret is in %s", file)
				}
			}
		})
	}
}
