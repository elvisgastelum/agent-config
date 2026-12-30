package planrepo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
)

// A snapshot holds what some events of a plan come to, so that the files of these events can go. A person makes one
// with agi run plan compact (planstore.Plan.Compact). Its file never changes and never goes. Several snapshots of
// one plan are read together, in any order, with the events that still have a file.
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
	// Events are those of them that still count, with the exact text of their files.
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

// DecodeSnapshot reads a snapshot file. It refuses one whose events are not the ones that it says it folded.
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
		if blobID([]byte(text)) != f.Folded[id] {
			return Snapshot{}, fmt.Errorf("event %q does not have the content that was folded", id)
		}
		s.Events[id] = []byte(text)
	}
	return s, nil
}

// foldedAway reports whether commit has a snapshot that folded the event with the file name and the content blob. It
// is false for every other file. Only the content counts: an event of the same name with another text is not folded.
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
		if err := s.c.blobs(ctx, ids, func(_ int, data []byte) error {
			if snap, err := DecodeSnapshot(data); err == nil { // a damaged one proves nothing
				for id, blob := range snap.Folded {
					folded[id+" "+blob] = true
				}
			}
			return nil
		}); err != nil {
			return false, err
		}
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
