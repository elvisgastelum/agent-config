// Package compactsecrets_test has people who take a secret out of a plan that was compacted, while others are offline.
package compactsecrets_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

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
	if said := b.Command(true, func() { Redact(b, "second2") }); said != "" {
		t.Fatal(said)
	}
	a.Quiet(func() { Redact(a, "first1") })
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

// TestSecretStaysOut: a machine that compacted offline, with the old text of an event and a higher id, does not bring
// back a secret that was taken out, whichever file somebody took it out of.
func TestSecretStaysOut(t *testing.T) {
	for _, from := range []string{"the event", "the snapshot"} {
		for _, late := range []bool{false, true} {
			if from == "the snapshot" && !late {
				continue // TestSecretsTakenOutOneByOne has it
			}
			t.Run(fmt.Sprintf("%s, late %t", from, late), func(t *testing.T) {
				w := Start(t)
				a, b := w.A, w.B
				a.Quiet(func() { Query(a, "ana", "UPDATE tickets SET title = 'hunter2' WHERE id = 'T1'") })
				b.Quiet(nil)
				if from == "the event" {
					name := Events + filepath.Base(Files(a, Events)[0])
					a.Quiet(func() { a.Write(name, strings.Replace(a.Read(name), "hunter2", "gone", 1)) })
				}
				a.Quiet(func() { Compact(a, false) })
				CompactOffline(w, b)
				sync := func() { // the event goes before b syncs, or after it
					*w.Clock = w.Clock.Add(31 * Day)
					a.Quiet(func() { Compact(a, false) })
					if len(Files(a, Events)) != 0 {
						t.Error("the event is left")
					}
				}
				if late {
					sync()
				}
				if from == "the snapshot" {
					a.Quiet(func() {
						Redact(a, "hunter2")
						for _, file := range Files(a, Events) {
							name := Events + filepath.Base(file)
							a.Write(name, strings.Replace(a.Read(name), "hunter2", "gone", 1))
						}
					})
				}
				want := State(a)
				if want[0][0][1] != "gone" {
					t.Fatal(want)
				}
				b.Quiet(nil)
				w.Same(t, want)
				if !late {
					sync()
				}
				w.Same(t, want)
				for _, m := range []*Machine{a, b} {
					for _, file := range Files(m, Snapshots) {
						if strings.Contains(m.Read(Snapshots+filepath.Base(file)), "hunter2") {
							t.Errorf("%s: the secret is in %s", m.M.Name, file)
						}
					}
				}
			})
		}
	}
}

// TestSecretTakenOutBeforeTheDeletionIsPushed: the file of the event is gone on this machine only, when a person takes
// the secret out of the snapshot.
func TestSecretTakenOutBeforeTheDeletionIsPushed(t *testing.T) {
	w := Start(t)
	a := w.A
	a.Quiet(func() { Query(a, "ana", "UPDATE tickets SET title = 'hunter2' WHERE id = 'T1'") })
	a.Quiet(func() { Compact(a, false) })
	*w.Clock = w.Clock.Add(31 * Day)
	if said := a.Command(true, func() { Compact(a, false) }); said != "" || len(Files(a, Events)) != 0 {
		t.Fatal(said, Files(a, Events))
	}
	Redact(a, "hunter2")
	a.Quiet(nil)
	want := State(a)
	if want[0][0][1] != "gone" {
		t.Fatal(want)
	}
	w.Same(t, want)
}

// TestSecretCrossesASnapshot: the edit waits on one machine while the other pushes its snapshot with the old text.
func TestSecretCrossesASnapshot(t *testing.T) {
	w := Start(t)
	a, b := w.A, w.B
	a.Quiet(func() { Query(a, "ana", "UPDATE tickets SET title = 'hunter2' WHERE id = 'T1'") })
	b.Quiet(nil)
	a.Quiet(func() { Compact(a, false) })
	CompactOffline(w, b)
	*w.Clock = w.Clock.Add(31 * Day)
	a.Quiet(func() { Compact(a, false) })
	if said := a.Command(true, func() { Redact(a, "hunter2") }); said != "" {
		t.Fatal(said)
	}
	want := State(a)
	b.Quiet(nil)
	a.Quiet(nil)
	if want[0][0][1] != "gone" || len(Files(a, Snapshots)) != 2 || len(Files(a, Events)) != 0 {
		t.Fatal(want, Files(a, Snapshots), Files(a, Events))
	}
	w.Same(t, want)
}

// TestSecretsTakenOutOneByOne: a snapshot waits for its push while somebody edits its events more than once.
func TestSecretsTakenOutOneByOne(t *testing.T) {
	for _, event := range []bool{false, true} {
		t.Run(fmt.Sprintf("the event is there %t", event), func(t *testing.T) {
			w := Start(t)
			a, b := w.A, w.B
			a.Quiet(func() { Query(a, "ana", "UPDATE tickets SET title = 'one1 two2 three3' WHERE id = 'T1'") })
			b.Quiet(nil)
			a.Quiet(func() { Compact(a, false) })
			CompactOffline(w, b)
			if !event {
				*w.Clock = w.Clock.Add(31 * Day)
				a.Quiet(func() { Compact(a, false) })
			}
			for _, secret := range []string{"one1", "two2", "three3"} {
				a.Quiet(func() {
					Redact(a, secret)
					for _, file := range Files(a, Events) {
						name := Events + filepath.Base(file)
						a.Write(name, strings.Replace(a.Read(name), secret, "gone", 1))
					}
				})
				if said := b.Command(true, nil); said != "" { // a planning session takes it in and does not push
					t.Fatal(said)
				}
			}
			want := State(a)
			if want[0][0][1] != "gone gone gone" {
				t.Fatal(want)
			}
			w.Same(t, want)
			for range 2 {
				a.Quiet(func() { Compact(a, false) })
				*w.Clock = w.Clock.Add(31 * Day)
			}
			if len(Files(a, Events)) != 0 {
				t.Error("the event is left")
			}
			w.Same(t, want)
		})
	}
}

// TestEditedSnapshotKeepsTheRest: a snapshot in which somebody took a secret out keeps that edit when it loses another
// event.
func TestEditedSnapshotKeepsTheRest(t *testing.T) {
	w := Start(t)
	a, b := w.A, w.B
	a.Quiet(func() {
		Query(a, "ana", "UPDATE tickets SET title = 'hunter2' WHERE id = 'T1'")
		Query(a, "ana", "UPDATE tickets SET title = 'second' WHERE id = 'T2'")
	})
	b.Quiet(nil)
	Offline(w, b, func() { Compact(b, false) })
	b.Command(true, func() { Redact(b, "hunter2") })
	name := Events + filepath.Base(Files(a, Events)[1])
	a.Quiet(func() { a.Write(name, strings.Replace(a.Read(name), "second", "other", 1)) })
	b.Quiet(nil)
	if left := Files(b, Snapshots); len(left) != 1 {
		t.Error(left)
	} else if text := b.Read(Snapshots + filepath.Base(left[0])); strings.Contains(text, "hunter2") || strings.Contains(text, "second") || !strings.Contains(text, "gone") {
		t.Error(text)
	}
	w.Same(t, State(a))
}

// TestEditOfAWaitingSnapshot: what a person takes out of a snapshot that is not pushed stays out, although the plan
// repo still has the old text.
func TestEditOfAWaitingSnapshot(t *testing.T) {
	w := Start(t)
	a, b := w.A, w.B
	a.Quiet(func() { Query(a, "ana", "UPDATE tickets SET title = 'hunter2' WHERE id = 'T1'") })
	b.Quiet(nil)
	CompactOffline(w, b)
	if said := b.Command(true, func() { Redact(b, "hunter2") }); said != "" {
		t.Fatal(said)
	}
	a.Quiet(func() { Set(a, "ana", "T2", "done") })
	b.Quiet(nil)
	if text := b.Read(Snapshots + filepath.Base(Files(b, Snapshots)[0])); strings.Contains(text, "hunter2") {
		t.Error(text)
	}
	w.Same(t, State(a))
}
