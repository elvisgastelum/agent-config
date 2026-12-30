package planrepo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"reflect"
	"regexp"
	"strings"
	"time"
)

// A snapshot holds what some events of a plan come to, so that the files of these events can go. A person makes one
// with agi run plan compact (planstore.Plan.Compact). agi never changes or removes its file, and shares only one change
// that a person makes in it: another text in the value of an event, to take out a secret (see unfitSnapshot). Several
// snapshots of one plan are read together with the events that still have a file; HeldEvents says
// which text of an event counts when two hold it with different ones.
//
// The sync brings back every record that is gone, and an event is one. The only exception is an event that a snapshot
// in the same commit folded with exactly the content that git has, see foldedAway.

// EventsDir and SnapshotsDir are the folders of a plan with its events and its snapshots.
const (
	EventsDir    = "progress/events"
	SnapshotsDir = "progress/snapshots"
)

// Snapshot is the content of one snapshot file.
type Snapshot struct {
	Time time.Time // when it was made; the files of its events stay for the retention period after that
	// Folded are all events that it stands for: by id, the name that git gives the content of the event's file.
	Folded map[string]string
	// Events are those of them that still count, with the exact text of their files, unless a person edited it here.
	Events map[string][]byte
}

type snapshotFile struct {
	Time   string            `json:"time"`
	Folded map[string]string `json:"folded"`
	Events map[string]string `json:"events"`
}

var blobName = regexp.MustCompile(`^[0-9a-f]{40}$`)

// BlobID is the name that git gives a file with this content.
func BlobID(data []byte) string { return blobID(data) }

// Encode returns the text of the snapshot file.
func (s Snapshot) Encode() ([]byte, error) {
	f := snapshotFile{Time: s.Time.UTC().Format(time.RFC3339), Folded: s.Folded, Events: map[string]string{}}
	for id, data := range s.Events {
		f.Events[id] = string(data)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(f)
	return buf.Bytes(), err
}

// DecodeSnapshot reads a snapshot file. It refuses one that holds an event which it does not say it folded.
func DecodeSnapshot(data []byte) (Snapshot, error) {
	var f snapshotFile
	if err := json.Unmarshal(data, &f); err != nil {
		return Snapshot{}, err
	}
	s := Snapshot{Folded: f.Folded, Events: make(map[string][]byte, len(f.Events))}
	var err error
	if s.Time, err = time.Parse(time.RFC3339, f.Time); err != nil {
		return Snapshot{}, errors.New("it has no valid time")
	}
	if len(f.Folded) == 0 {
		return Snapshot{}, errors.New("it names no folded event")
	}
	for id, blob := range f.Folded {
		if !blobName.MatchString(blob) {
			return Snapshot{}, fmt.Errorf("the hash of event %q is not valid", id)
		}
	}
	for id, text := range f.Events {
		if f.Folded[id] == "" {
			return Snapshot{}, fmt.Errorf("it holds event %q and does not say that it folded it", id)
		}
		if !json.Valid([]byte(text)) {
			return Snapshot{}, fmt.Errorf("event %q is not valid JSON", id)
		}
		s.Events[id] = []byte(text)
	}
	return s, nil
}

// HeldEvents returns the events that the snapshots of a plan hold, by id. snaps are in the order of their ids. Of
// different texts of one event, one that a person edited in its snapshot counts, so that a snapshot which somebody
// made offline before that does not bring a secret back. Among those the one in the snapshot with the highest id counts,
// and so it does when there is none.
func HeldEvents(snaps []Snapshot) map[string][]byte {
	held, edited := map[string][]byte{}, map[string]bool{}
	for _, s := range snaps {
		for id, text := range s.Events {
			if edit := blobID(text) != s.Folded[id]; edit || !edited[id] {
				held[id], edited[id] = text, edit
			}
		}
	}
	return held
}

// mergeSnapshots merges two versions of a snapshot in which persons edited events. ok is false when they are not
// versions of one snapshot, or edited the same event in different ways.
func mergeSnapshots(base, ours, theirs []byte) (merged []byte, ok bool) {
	var s [3]Snapshot
	for i, data := range [][]byte{base, ours, theirs} {
		var err error
		if s[i], err = DecodeSnapshot(data); err != nil {
			return nil, false
		}
		if !s[i].Time.Equal(s[0].Time) || !maps.Equal(s[i].Folded, s[0].Folded) || len(s[i].Events) != len(s[0].Events) {
			return nil, false
		}
	}
	for id, was := range s[0].Events {
		our, their := s[1].Events[id], s[2].Events[id]
		switch {
		case our == nil || their == nil:
			return nil, false
		case bytes.Equal(our, was):
			s[1].Events[id] = their
		case !bytes.Equal(their, was) && !bytes.Equal(our, their):
			return nil, false
		}
	}
	merged, err := s[1].Encode()
	return merged, err == nil
}

func isSnapshot(name string) bool {
	return kindOf(name) == recordFile && strings.HasSuffix(path.Dir(name), "/"+SnapshotsDir)
}

// unfitSnapshot says why agi does not share data as a new version of a snapshot, "" when it does. was is the git name
// of the version before it, "" when there is none.
func (s *Sync) unfitSnapshot(ctx context.Context, was string, data []byte) (string, error) {
	now, err := DecodeSnapshot(data)
	if err != nil {
		return "is a damaged snapshot (" + err.Error() + ")", nil
	}
	if was == "" {
		return "", nil
	}
	var before Snapshot
	damaged := false
	if err := s.c.blobs(ctx, []string{was}, func(_ int, data []byte) error {
		var err error
		before, err = DecodeSnapshot(data)
		damaged = err != nil
		return nil
	}); err != nil || damaged { // whatever repairs a damaged one is welcome
		return "", err
	}
	same := now.Time.Equal(before.Time) && maps.Equal(now.Folded, before.Folded) && len(now.Events) == len(before.Events)
	for id, text := range now.Events {
		same = same && (bytes.Equal(text, before.Events[id]) || sameButValue(before.Events[id], text))
	}
	if !same {
		return "is a snapshot, in which only the text in the value of an event may change", nil
	}
	return "", nil
}

// sameButValue reports whether two texts of an event differ only in strings of its value.
func sameButValue(a, b []byte) bool {
	var was, is map[string]any
	for _, d := range []struct {
		data []byte
		to   *map[string]any
	}{{a, &was}, {b, &is}} {
		dec := json.NewDecoder(bytes.NewReader(d.data))
		dec.UseNumber()
		if dec.Decode(d.to) != nil {
			return false
		}
	}
	if !sameShape(was["value"], is["value"]) {
		return false
	}
	_, had := was["value"]
	_, has := is["value"]
	delete(was, "value")
	delete(is, "value")
	return had == has && reflect.DeepEqual(was, is)
}

// sameShape reports whether two JSON values are the same but for the text of strings.
func sameShape(a, b any) bool {
	switch a := a.(type) {
	case string:
		_, ok := b.(string)
		return ok
	case map[string]any:
		b, ok := b.(map[string]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for k, v := range a {
			if w, ok := b[k]; !ok || !sameShape(v, w) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

// foldedAway reports whether commit has a snapshot that folded the event with the file name and the content blob, so
// that the plan reads the same without the file. It is false for every other file. Only the content counts: an event of
// the same name with another text is not folded, nor is one of which the snapshots now hold another text.
func (s *Sync) foldedAway(ctx context.Context, commit, name, blob string) (bool, error) {
	dir, file := path.Split(name)
	plan, isEvent := strings.CutSuffix(dir, "/"+EventsDir+"/")
	id, isJSON := strings.CutSuffix(file, ".json")
	if commit == "" || blob == "" || !isEvent || !isJSON || kindOf(name) != recordFile {
		return false, nil
	}
	key := commit + ":" + plan
	folded, known := s.folded[key]
	if !known {
		files, err := s.c.blobsIn(ctx, commit, plan+"/"+SnapshotsDir)
		if err != nil {
			return false, err
		}
		var ids []string
		for _, name := range sortedKeys(files) {
			if kindOf(name) == recordFile {
				ids = append(ids, files[name])
			}
		}
		folded = map[string]bool{}
		var snaps []Snapshot
		if err := s.c.blobs(ctx, ids, func(_ int, data []byte) error {
			if snap, err := DecodeSnapshot(data); err == nil { // a damaged one proves nothing
				for id, blob := range snap.Folded {
					folded[id+" "+blob] = true
				}
				snaps = append(snaps, snap)
			}
			return nil
		}); err != nil {
			return false, err
		}
		held := HeldEvents(snaps)
		maps.DeleteFunc(folded, func(at string, _ bool) bool {
			id, blob, _ := strings.Cut(at, " ")
			return held[id] != nil && blobID(held[id]) != blob
		})
		if s.folded == nil {
			s.folded = map[string]map[string]bool{}
		}
		s.folded[key] = folded
	}
	return folded[id+" "+blob], nil
}

// blobsIn returns the files in the folder dir of commit, by name, with the names that git gives their contents.
func (c *Clone) blobsIn(ctx context.Context, commit, dir string) (map[string]string, error) {
	out, err := c.Git(ctx, "ls-tree", "-r", "-z", "--full-tree", commit, "--", ":(literal)"+dir)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for _, entry := range strings.Split(out, "\x00") {
		meta, name, ok := strings.Cut(entry, "\t")
		if f := strings.Fields(meta); ok && len(f) == 3 && strings.HasPrefix(f[0], "100") {
			files[name] = f[2]
		}
	}
	return files, nil
}

// PushedBlobs returns the files in the folder dir, a slash path in the plan repo, as the newest commit of the remote
// that agi knows has them: by name, the name that git gives the content.
func (c *Clone) PushedBlobs(ctx context.Context, dir string) (map[string]string, error) {
	r, err := c.refs(ctx)
	if err != nil || r.remote == "" {
		return nil, err
	}
	return c.blobsIn(ctx, r.remote, dir)
}
