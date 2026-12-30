package planstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// A compaction folds events of a plan into a snapshot (planrepo.Snapshot), a new file that never changes. The
// snapshot names every event that it folded and holds the ones that still count, whole: see counting. So what is read
// is always a set of events, each with its id, and nothing has to know in which kind of file one is:
//
//   - Several snapshots and the events with a file merge as events always do: the highest id of a field wins. It does
//     not matter who compacted what, in which order, or how often.
//   - An event that arrives later with a lower id is one more event of the set, and loses or wins by its id.
//   - The claims keep who made them, when, what they take over and how they ended. Who was first comes from the git
//     history, in which the file of an event was added even when it is gone now.
//
// The events of a snapshot keep their files for the retention period of the plan repo. A later compaction deletes
// them, and that is the only place where agi deletes a file of a plan repo's history.
//
// It works only with what the remote has: events that everybody can see are folded, and files are deleted only once
// the snapshot that holds them is pushed. So the changes of this machine that wait for their push are left alone, and
// no crash or dropped commit can leave a deletion without its snapshot.
//
// Plans in .plans of a code repo are not compacted. Every branch and worktree has its own copy of those, no format
// number keeps an older agi from reading a plan without its snapshots, and agi does not commit or merge them.

// ErrCompactNeedsRepo means that a plan is not in a plan repo.
var ErrCompactNeedsRepo = errors.New("only a plan of a plan repo can be compacted: in .plans every branch has its own copy of the events, and an older agi would read the plan without its snapshots")

const (
	// A snapshot folds at most this much, so that its file stays far below the size limit of the plan repo, also
	// when every character of the events is escaped.
	maxFoldBytes  = 1 << 20
	maxFoldEvents = 10_000
)

// snapshotRel is the path of a snapshot file relative to the plan directory.
func snapshotRel(id string) string { return planrepo.SnapshotsDir + "/" + id + ".json" }

// planSnapshot is a snapshot of a plan with the id that names its file, and the name that git gives its content.
type planSnapshot struct {
	id, blob string
	planrepo.Snapshot
}

// readSnapshots returns the snapshots of the plan in dir by id. It fails for a damaged one, because without its events
// the plan would show an older state.
func readSnapshots(dir string) ([]planSnapshot, error) {
	entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(planrepo.SnapshotsDir)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("planstore: read %s: %w", planrepo.SnapshotsDir, err)
	}
	var out []planSnapshot
	for _, e := range entries { // sorted by name
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if e.IsDir() || !ok {
			continue
		}
		if !validEventID(id) {
			return nil, fmt.Errorf("planstore: %s/%s: a snapshot is named <id>.json, with an id agi makes", planrepo.SnapshotsDir, PlainText(e.Name(), 0))
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(snapshotRel(id))))
		if err != nil {
			return nil, fmt.Errorf("planstore: read %s: %w", snapshotRel(id), err)
		}
		s, err := planrepo.DecodeSnapshot(data)
		if err == nil {
			_, err = decodeEvents(s.Events, func(event string) string { return PlainText(event, plainTextMax) + " in the snapshot" })
		}
		if err != nil {
			return nil, fmt.Errorf("planstore: %s is damaged, so agi does not read the plan: %w", snapshotRel(id), err)
		}
		out = append(out, planSnapshot{id, planrepo.BlobID(data), s})
	}
	return out, nil
}

// heldEvents are the events in the snapshots by id. When somebody edited an event between two compactions, the text
// in the newer snapshot counts, on every machine.
func heldEvents(snaps []planSnapshot) map[string][]byte {
	held := map[string][]byte{}
	for _, s := range snaps {
		for id, data := range s.Events {
			held[id] = data
		}
	}
	return held
}

// counting returns the ids of the events, which are sorted by id, that still count. The others can go without a
// trace: whatever other events there are or arrive later, the plan and its claims read the same without them.
//
//   - The newest event of each field, and of each row (rowField). fold needs no other: an event of a session's field
//     that is older than the newest event of its row has no effect, and the same goes for any event that comes later.
//   - Every claim and every release.
//   - The last sign of each session until now, by which its claims are stale or not (see setSeen).
func counting(events []Event, now time.Time) map[string]bool {
	keep := map[string]bool{}
	newest := map[string]string{}
	last := map[[2]string]Event{}
	for _, e := range events {
		if e.Table == claimsTable && e.Field != seenField {
			keep[e.ID] = true
		} else {
			newest[e.Table+"\x00"+keyText(eventKeyColumns(e.Table), e.Key)+"\x00"+e.Field] = e.ID
		}
		who := [2]string{e.Actor, e.Session}
		if was, ok := last[who]; e.Actor != "" && !eventTime(e).After(now) && (!ok || !eventTime(e).Before(eventTime(was))) {
			last[who] = e
		}
	}
	for _, id := range newest {
		keep[id] = true
	}
	for _, e := range last {
		keep[e.ID] = true
	}
	return keep
}

// CompactReport says what a compaction did, or would do.
type CompactReport struct {
	Folded    int // events that were folded
	Counting  int // those of them that still count
	Snapshots int // new snapshots
	Deleted   int // files of events that an earlier compaction folded
	Waiting   int // files of folded events that stay until the retention period is over
	Unpushed  int // events that the remote does not have yet
	Left      int // events that keep their file: see foldable and secretEvents
	Retention int // days
}

// Compact folds the events of the plan that are pushed and in no snapshot yet, and deletes the files of the events
// that were folded longer ago than the retention period of the plan repo. With dry it only counts. The sync after the
// command shares the result.
func (p Plan) Compact(ctx context.Context, dry bool) (CompactReport, error) {
	var rep CompactReport
	if p.Repo == nil {
		return rep, ErrCompactNeedsRepo
	}
	ctx, leave, err := p.enter(ctx)
	if err != nil {
		return rep, err
	}
	defer leave()
	settings, _, err := planrepo.Load(p.Repo.Root)
	if err != nil {
		return rep, err
	}
	rep.Retention = settings.EventRetentionDays
	loose, err := looseEvents(p.Dir)
	if err != nil {
		return rep, err
	}
	snaps, err := readSnapshots(p.Dir)
	if err != nil {
		return rep, err
	}
	// A plan that agi cannot read is not touched. This also reads the text of every event.
	events, err := decodeEvents(unionBodies(heldEvents(snaps), loose), fileWhere)
	if err != nil {
		return rep, err
	}
	open := openClaims(foldClaims(events))
	for _, ticket := range sortedKeys(open) {
		if len(open[ticket]) > 1 {
			return rep, fmt.Errorf("%s has more than one open claim, and the next sync that reaches the plan repo settles which one counts; compact the plan after that", ticketName(p.Dir, ticket))
		}
	}
	dir := planrepo.PlansDir + "/" + p.ID + "/"
	remote, err := p.Repo.PushedBlobs(ctx, dir+"progress")
	if err != nil {
		return rep, err
	}
	now := eventClock()

	fold, gone, err := p.choose(&rep, loose, snaps, remote, now)
	if err != nil {
		return rep, err
	}
	files := map[string][]byte{}
	// add makes snapshots of the events. The text of several can look like a secret where each of them does not, or is
	// allowed (planrepo's shape of a private key takes in what follows it), so then it goes on by halves.
	var add func(fold []Event) error
	add = func(fold []Event) error {
		data, count, err := foldInto(fold, loose, now)
		if err != nil {
			return err
		}
		id, err := ids.textAfter("")
		if err != nil {
			return err
		}
		rel := snapshotRel(id)
		err = p.Repo.CheckWrite(p.Dir, map[string][]byte{rel: data}, nil)
		var secret *planrepo.SecretError
		switch {
		case errors.As(err, &secret) && len(fold) > 1:
			if err := add(fold[:len(fold)/2]); err != nil {
				return err
			}
			return add(fold[len(fold)/2:])
		case errors.As(err, &secret):
			rep.Folded--
			rep.Left++
			return nil
		case err != nil:
			return err
		}
		files[rel] = data
		rep.Snapshots++
		rep.Counting += count
		return nil
	}
	for len(fold) > 0 {
		n, size := 0, 0
		for n < len(fold) && n < maxFoldEvents && size+len(loose[fold[n].ID]) <= maxFoldBytes {
			size += len(loose[fold[n].ID])
			n++
		}
		if err := add(fold[:n]); err != nil {
			return rep, err
		}
		fold = fold[n:]
	}
	if dry {
		return rep, nil
	}
	for _, rel := range sortedKeys(files) {
		if err := writeNew(filepath.Join(p.Dir, filepath.FromSlash(rel)), files[rel]); err != nil {
			return rep, err
		}
	}
	for _, id := range gone {
		if err := os.Remove(filepath.Join(p.Dir, filepath.FromSlash(eventRel(id)))); err != nil {
			return rep, fmt.Errorf("planstore: delete a folded event: %w", err)
		}
	}
	return rep, nil
}

// choose decides which events to fold, and the files of which events to delete. remote is what the remote has.
func (p Plan) choose(rep *CompactReport, loose map[string][]byte, snaps []planSnapshot, remote map[string]string, now time.Time) (toFold []Event, gone []string, err error) {
	dir := planrepo.PlansDir + "/" + p.ID + "/"
	isPushed := func(rel, blob string) bool { return remote[dir+rel] == blob }
	folded := map[string]bool{} // by event and content, in any snapshot
	aged := map[string]bool{}   // in one that is pushed and old enough
	var shared []planSnapshot
	for _, s := range snaps {
		pushed := isPushed(snapshotRel(s.id), s.blob)
		if pushed {
			shared = append(shared, s)
		}
		for id, blob := range s.Folded {
			folded[id+blob] = true
			if pushed && now.Sub(s.Time) > time.Duration(rep.Retention)*24*time.Hour {
				aged[id+blob] = true
			}
		}
	}
	held := heldEvents(shared)
	pushed := map[string][]byte{}
	for id, data := range loose {
		if isPushed(eventRel(id), planrepo.BlobID(data)) {
			pushed[id] = data
		} else {
			rep.Unpushed++
		}
	}
	// Only what everybody has decides whether an event still counts.
	keep := counting(readableEvents(unionBodies(held, pushed)), now)
	secret, err := p.secretEvents(pushed)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range readableEvents(pushed) {
		data := pushed[e.ID]
		at := e.ID + planrepo.BlobID(data)
		switch copied, has := held[e.ID]; {
		case !folded[at] && !secret[e.ID] && foldable(e, data, now):
			toFold = append(toFold, e)
			rep.Folded++
		case !folded[at]:
			rep.Left++
		case !aged[at] || has && string(copied) != string(data) || !has && keep[e.ID] || eventTime(e).After(now):
			rep.Waiting++ // or, which only an edit by hand leads to, the snapshots do not replace it
		default:
			gone = append(gone, e.ID)
			rep.Deleted++
		}
	}
	return toFold, gone, nil
}

// foldable reports whether a snapshot can take the event. It leaves an event of the future, which is of a wrong clock:
// nobody can tell yet whether it is the last sign of its session. It also leaves one that is no text or too large.
func foldable(e Event, data []byte, now time.Time) bool {
	return !eventTime(e).After(now) && len(data) <= maxFoldBytes && utf8.Valid(data)
}

// secretEvents returns which of the events look like they hold a secret. A compaction leaves them, so that the secret
// is in one file only.
func (p Plan) secretEvents(events map[string][]byte) (map[string]bool, error) {
	found := map[string]bool{}
	var look func(ids []string) error
	look = func(ids []string) error { // by halves, because most plans have none
		files := make(map[string][]byte, len(ids))
		for _, id := range ids {
			files[eventRel(id)] = events[id]
		}
		err := p.Repo.CheckWrite(p.Dir, files, nil)
		var secret *planrepo.SecretError
		if !errors.As(err, &secret) {
			return err
		}
		if len(ids) == 1 {
			found[ids[0]] = true
			return nil
		}
		return errors.Join(look(ids[:len(ids)/2]), look(ids[len(ids)/2:]))
	}
	return found, look(sortedKeys(events))
}

// foldInto makes the text of a snapshot of events, whose files are in bodies. count is how many of them still count.
// It looks at these events alone, so the snapshot stands for them whatever becomes of the rest.
func foldInto(events []Event, bodies map[string][]byte, now time.Time) (data []byte, count int, err error) {
	s := planrepo.Snapshot{Time: now, Folded: map[string]string{}, Events: map[string][]byte{}}
	keep := counting(events, now)
	for _, e := range events {
		s.Folded[e.ID] = planrepo.BlobID(bodies[e.ID])
		if keep[e.ID] {
			s.Events[e.ID] = bodies[e.ID]
		}
	}
	if data, err = s.Encode(); err != nil {
		return nil, 0, err
	}
	back, err := planrepo.DecodeSnapshot(data) // the files of the events will go, so be sure
	if err != nil {
		return nil, 0, fmt.Errorf("planstore: a snapshot does not read back: %w", err)
	}
	if !slices.Equal(sortedKeys(back.Events), sortedKeys(s.Events)) || len(back.Folded) != len(s.Folded) {
		return nil, 0, errors.New("planstore: a snapshot does not read back")
	}
	return data, len(keep), nil
}
