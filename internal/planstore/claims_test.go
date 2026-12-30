package planstore

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// TestSettleTicketIgnoresIDsAndTimes: the winner is the first in the history, whatever ids and times the claims have,
// and does not depend on the order in which they are looked at.
func TestSettleTicketIgnoresIDsAndTimes(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 500 {
		n := 2 + rnd.IntN(5)
		list := make([]*Claim, n)
		place := map[string]int{}
		first := n // the lowest place, n when nothing was pushed
		for i := range list {
			id := formatTextID(rnd.Uint64()&(1<<45-1), rnd.Uint64()&(1<<25-1))
			list[i] = &Claim{ID: id, event: id, Made: time.Unix(rnd.Int64N(1<<32), 0)}
			if at := rnd.IntN(n + 1); at < n {
				place[id] = at
				first = min(first, at)
			}
		}
		won := settleTicket(list, place)
		if at, pushed := place[won.event]; pushed != (first < n) || pushed && at != first {
			t.Fatalf("won at %d (%v), the first is %d", at, pushed, first)
		}
		rnd.Shuffle(n, func(i, j int) { list[i], list[j] = list[j], list[i] })
		if again := settleTicket(list, place); again != won {
			t.Fatal("another winner in another order")
		}
	}
}

func TestClaimEventsAreChecked(t *testing.T) {
	const id = "01kcn40wg00001"
	event := func(key, field, value string) string {
		return `{"table": "claims", "key": ` + key + `, "field": "` + field + `", "value": ` + value + `, "time": "2026-12-29T00:00:00Z"}`
	}
	good := `{"claim_id": "` + id + `", "ticket_id": "T1"}`
	for _, c := range []struct{ text, want string }{
		{event(good, "*", `{}`), ""},
		{event(good, "*", `{"takes": "`+id+`", "seen": "x", "newer": 1}`), ""},
		{event(good, "released", `null`), ""},
		{event(good, "released", `"`+id+`"`), ""},
		{event(good, "seen", `null`), ""},
		{event(good, "*", `null`), "must be an object"},
		{event(good, "*", `{"takes": 1}`), "takes must be a text"},
		{event(good, "released", `"../x"`), "released must be null or the id"},
		{event(good, "seen", `1`), "seen must be null"},
		{event(good, "owner", `null`), "not a field of a claim"},
		{event(good, `\u001b[2J`, `null`), `"\x1b[2J" is not a field`},
		{event(`{"claim_id": 1, "ticket_id": "T1"}`, "*", `{}`), "claim_id must be a text"},
		{event(`{"claim_id": "x", "ticket_id": "T1"}`, "*", `{}`), "claim_id must be an id"},
		{event(`{"ticket_id": "T1"}`, "*", `{}`), "key must be an object of claim_id, ticket_id"},
	} {
		_, err := decodeEvent(id, id, []byte(c.text))
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", c.text, err, c.want)
		}
	}
}

// TestSeenIgnoresAWrongClock: one event from the far future does not hide the later signs of a session.
func TestSeenIgnoresAWrongClock(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	at := func(d time.Duration) Event {
		return Event{Origin: Origin{Actor: "ana"}, Time: now.Add(d).Format(time.RFC3339)}
	}
	for _, made := range []time.Duration{-72 * time.Hour, 72 * time.Hour} {
		c := &Claim{Origin: Origin{Actor: "ana"}, Made: now.Add(made)}
		setSeen(map[string]*Claim{"x": c}, []Event{at(240 * time.Hour), at(-time.Hour)})
		if !c.Seen.Equal(now.Add(-time.Hour)) {
			t.Errorf("made %s: seen %s", made, c.Seen)
		}
	}
}

func TestStale(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	for ago, want := range map[time.Duration]bool{0: false, StaleAfter: false, StaleAfter + 1: true, -time.Hour: false, -48 * time.Hour: true} {
		if c := (Claim{Seen: now.Add(-ago)}); c.Stale(now) != want {
			t.Errorf("seen %s ago: %v", ago, !want)
		}
	}
	if !(Claim{}).Stale(now) {
		t.Error("a claim without a time is not stale")
	}
}
