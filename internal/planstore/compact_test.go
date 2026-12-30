package planstore

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// randomEvents makes n events with the ids that make returns, about few enough rows that they meet often.
func randomEvents(t *testing.T, rnd *rand.Rand, n int, now time.Time) map[string][]byte {
	t.Helper()
	pick := func(from ...any) any { return from[rnd.IntN(len(from))] }
	out := map[string][]byte{}
	for len(out) < n {
		id := fmt.Sprintf("01kcn40wg%05d", rnd.IntN(100_000))
		claim := fmt.Sprintf("01kcn40wh%05d", rnd.IntN(4))
		e := Event{ID: id, Time: now.Add(-time.Duration(rnd.IntN(100*3600)) * time.Second).UTC().Format("2006-01-02T15:04:05.000Z"),
			Origin: Origin{Actor: pick("", "ana", "ben").(string), Session: pick("", "s1", "s2").(string)}}
		ticket := pick("T1", "T2").(string)
		switch rnd.IntN(8) {
		case 0, 1, 2:
			e.Table, e.Key = "tickets", map[string]any{"id": ticket}
			e.Field, e.Value = pick("status", "pr_url", "title").(string), pick("todo", "done", "in_progress", "x")
		case 3:
			e.Table, e.Key, e.Field = "tickets", map[string]any{"id": ticket}, rowField
			e.Value = pick(nil, map[string]any{})
		case 4:
			e.Table, e.Key, e.Field = "ticket_sessions", map[string]any{"ticket_id": ticket, "session_id": "s1"}, rowField
			e.Value = pick(nil, map[string]any{"started_at": id}, map[string]any{"ended_at": id})
		case 5:
			e.Table, e.Key = "ticket_sessions", map[string]any{"ticket_id": ticket, "session_id": "s1"}
			e.Field, e.Value = pick("started_at", "last_seen_at", "ended_at").(string), id
		case 6:
			e.Table, e.Key, e.Field = claimsTable, map[string]any{"claim_id": claim, "ticket_id": ticket}, rowField
			e.Value = pick(map[string]any{}, map[string]any{"takes": "01kcn40wh00001", "seen": e.Time})
		case 7:
			e.Table, e.Key, e.Field = claimsTable, map[string]any{"claim_id": claim, "ticket_id": ticket}, pick(releasedField, seenField).(string)
			if e.Field == releasedField {
				e.Value = pick(nil, "01kcn40wh00002")
			}
		}
		data, err := encodeEvent(e)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decodeEvent(id, id, data); err != nil {
			t.Fatal(err)
		}
		out[id] = data
	}
	return out
}

// reads is everything that a plan reads from its events.
func reads(t *testing.T, bodies map[string][]byte) (folded, map[string]*Claim) {
	t.Helper()
	events, err := decodeEvents(bodies, fileWhere)
	if err != nil {
		t.Fatal(err)
	}
	claims := foldClaims(events)
	setSeen(claims, events)
	return fold(events), claims
}

// TestCompactKeepsTheState: machines get events in any order, fold any part of what they have at any time, and delete
// folded events. Whatever they did, everybody who has all files reads what they would without any of it.
func TestCompactKeepsTheState(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	SetClock(t, func() time.Time { return now })
	dropped := 0
	for seed := range uint64(100) {
		rnd := rand.New(rand.NewPCG(seed, 64))
		all := randomEvents(t, rnd, 5+rnd.IntN(60), now)
		waiting := sortedKeys(all)
		rnd.Shuffle(len(waiting), func(i, j int) { waiting[i], waiting[j] = waiting[j], waiting[i] })
		type machine struct {
			files map[string][]byte
			snaps []planSnapshot
		}
		shared := machine{files: map[string][]byte{}}
		arrived := map[string][]byte{}
		for step := 0; len(waiting) > 0 || step < 12; step++ {
			n := min(len(waiting), rnd.IntN(12))
			for _, id := range waiting[:n] { // the rest is on a machine that is offline
				shared.files[id], arrived[id] = all[id], all[id]
			}
			waiting = waiting[n:]
			// Up to three machines compact at once: none sees the snapshot of another.
			var made []planSnapshot
			for m := range rnd.IntN(4) {
				var part []Event
				for _, e := range readableEvents(shared.files) {
					if rnd.IntN(3) > 0 {
						part = append(part, e)
					}
				}
				if len(part) == 0 {
					continue
				}
				data, _, err := foldInto(part, shared.files, now)
				if err != nil {
					t.Fatal(err)
				}
				s, err := planrepo.DecodeSnapshot(data)
				if err != nil {
					t.Fatal(err)
				}
				made = append(made, planSnapshot{fmt.Sprintf("%d-%d", step, m), "", s})
			}
			shared.snaps = append(shared.snaps, made...)
			rnd.Shuffle(len(shared.snaps), func(i, j int) { shared.snaps[i], shared.snaps[j] = shared.snaps[j], shared.snaps[i] })
			for id, data := range shared.files {
				if rnd.IntN(3) == 0 && slices.ContainsFunc(shared.snaps, func(s planSnapshot) bool { return s.Folded[id] == planrepo.BlobID(data) }) {
					delete(shared.files, id)
				}
			}
			have := unionBodies(heldEvents(shared.snaps), shared.files)
			dropped += len(arrived) - len(have)
			wantState, wantClaims := reads(t, arrived)
			state, claims := reads(t, have)
			if !reflect.DeepEqual(state, wantState) || !reflect.DeepEqual(claims, wantClaims) {
				t.Fatalf("seed %d, step %d: the state changed\n%+v\n%+v", seed, step, state, wantState)
			}
			if newestEventID(have) != newestEventID(arrived) {
				t.Fatalf("seed %d: a new event could get the id of an old one", seed)
			}
		}
	}
	if dropped == 0 {
		t.Error("nothing was ever compacted away")
	}
}

// TestDamagedSnapshot: a plan with a snapshot that agi cannot trust is refused, not shown without it.
func TestDamagedSnapshot(t *testing.T) {
	dir := t.TempDir()
	event := `{"table": "tickets", "key": {"id": "T1"}, "field": "status", "value": "done", "time": "2026-12-17T10:00:00.000Z"}`
	s := planrepo.Snapshot{Time: time.Now(), Folded: map[string]string{"01kcn40wg00001": planrepo.BlobID([]byte(event))},
		Events: map[string][]byte{"01kcn40wg00001": []byte(event)}}
	good, err := s.Encode()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, filepath.FromSlash(snapshotRel("01kcn40wg00009")))
	write := func(text string) (map[string][]byte, error) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return eventFiles(dir)
	}
	if got, err := write(string(good)); err != nil || !maps.EqualFunc(got, s.Events, func(a, b []byte) bool { return string(a) == string(b) }) {
		t.Fatalf("%v, %v", got, err)
	}
	for name, text := range map[string]string{
		"cut off":         string(good[:len(good)/2]),
		"a broken event":  strings.Replace(string(good), `{\"table`, `\"table`, 1),
		"no such event":   strings.Replace(string(good), `\"tickets\"`, `\"nothing\"`, 1),
		"not folded":      strings.Replace(string(good), `"01kcn40wg00001": "`+planrepo.BlobID([]byte(event)), `"01kcn40wg00002": "`+planrepo.BlobID([]byte(event)), 1),
		"no time":         strings.Replace(string(good), `"time": "20`, `"time": "x20`, 1),
		"no folded event": `{"time": "2026-12-17T10:00:00Z"}`,
		"a bad hash":      strings.Replace(string(good), planrepo.BlobID([]byte(event)), "x", 1),
	} {
		if text == string(good) {
			t.Fatalf("%s: nothing changed", name)
		}
		if _, err := write(text); err == nil || !strings.Contains(err.Error(), "progress/snapshots/01kcn40wg00009.json is damaged, so agi does not read the plan") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := os.Rename(file, filepath.Join(filepath.Dir(file), "copy of it.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := eventFiles(dir); err == nil || !strings.Contains(err.Error(), "a snapshot is named <id>.json") {
		t.Errorf("err = %v", err)
	}
}

// TestCompactNeedsARepo: a plan in .plans is refused.
func TestCompactNeedsARepo(t *testing.T) {
	if _, err := (Plan{ID: "12-2026/x"}).Compact(t.Context(), false); err != ErrCompactNeedsRepo {
		t.Errorf("err = %v", err)
	}
}
