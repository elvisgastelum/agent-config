package inbox

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planstore"
	"github.com/elvisgastelum/agent-config/internal/private"
)

// The cursor of a session is a file in the data folder of agi, never in a repository. It is not a place in the log of
// events: the ids of events and decisions come from the clocks of many machines, so one that arrives late can have a
// small id. It is the set of what the session has seen, by what the plans say and not by their files, so compacting a
// plan, which leaves what it says, or a new clone of the plan repo repeats nothing and hides nothing.

const cursorVersion = 1

// cursorFolder is the folder of the cursors in the data folder.
const cursorFolder = "inbox"

// forgetAfter is the age at which the cursor of a session that nobody uses any more is removed.
const forgetAfter = 60 * 24 * time.Hour

type cursor struct {
	Version int                   `json:"version"`
	For     string                `json:"for"` // the actor that the plans were read for
	Plans   map[string]planCursor `json:"plans"`
	Context string                `json:"context,omitempty"` // see Repeat
}

// planCursor is what a session has seen of one plan. The keys are
//
//	c:<claim>:<how it ended>
//	b:["<blocker>","<blocked>"]  shown as a blocker; B: when it was left out
//	d:<decision>:<hash>      the hash is of its text; followed by :<id> for each decision for others that supersedes
//	                         it; D: when it was left out
//	p:<problem>
type planCursor struct {
	Known  bool     `json:"known"`            // the session has seen updates of the plan, or that it had none
	Source string   `json:"source,omitempty"` // planstore.TeamPlan.Source when nothing waited; "" to read it again
	Seen   []string `json:"seen,omitempty"`   // sorted
	// Again has the keys of Seen that the session was shown and has to be shown again, see Repeat. Sorted.
	Again []string `json:"again,omitempty"`
}

func (p planCursor) has(key string) bool {
	_, ok := slices.BinarySearch(p.Seen, key)
	return ok
}

// knows reports whether the session has seen what key names and need not see it again.
func (p planCursor) knows(key string) bool {
	_, again := slices.BinarySearch(p.Again, key)
	return p.has(key) && !again
}

// Repeat has the next Read in each repository select again what the session was shown and what still counts. A
// runtime calls it when the context of the session is empty or was summarized, so that the agent may not know it any
// more. What was left out for good stays so, and the end of something that was shown is still told. session is what
// planstore.SessionOr returns, and dataDir is paths.DataDir. It needs no lock of a clone, so nothing holds it up.
func Repeat(dataDir, session string) error {
	if _, err := os.Stat(filepath.Join(dataDir, cursorFolder)); session == "" || errors.Is(err, fs.ErrNotExist) {
		return nil // no session was shown anything yet
	}
	return writeFile(contextFile(dataDir, session), []byte(rand.Text()))
}

// contextFile has a mark that changes with each Repeat. A cursor names the one that it was written under.
func contextFile(dataDir, session string) string {
	sum := sha256.Sum256([]byte(session))
	return filepath.Join(dataDir, cursorFolder, hex.EncodeToString(sum[:16])+".context")
}

// inContext is c for the context that the session has now.
func (c *cursor) inContext(dataDir, session string) *cursor {
	mark, err := os.ReadFile(contextFile(dataDir, session))
	if err != nil || string(mark) == c.Context {
		return c
	}
	now := &cursor{Version: c.Version, For: c.For, Context: string(mark), Plans: map[string]planCursor{}}
	for id, p := range c.Plans {
		now.Plans[id] = p.repeated()
	}
	return now
}

func (p planCursor) repeated() planCursor {
	p.Source, p.Again = "", nil // read the plan, also when nothing changed
	for _, key := range p.Seen {
		if key == unshown(key) {
			continue // it was left out
		}
		p.Again = append(p.Again, key)
	}
	return p
}

func cursorFile(dataDir, planRepo, repo, session string) string {
	sum := sha256.Sum256([]byte(planRepo + "\x00" + repo + "\x00" + session))
	return filepath.Join(dataDir, cursorFolder, hex.EncodeToString(sum[:16])+".json")
}

// loadCursor returns the cursor in file, an empty one without it. A file that cannot be used counts as lost, and
// warning says so.
func loadCursor(file string) (c *cursor, warning string) {
	lost := func(why error) (*cursor, string) {
		return &cursor{}, fmt.Sprintf("agi cannot read what this session has seen, so the inbox starts again: %s: %s", file, why)
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return &cursor{}, ""
	}
	if err != nil {
		return lost(err)
	}
	c = &cursor{}
	if err := json.Unmarshal(data, c); err != nil {
		return lost(err)
	}
	if c.Version != cursorVersion {
		return lost(fmt.Errorf("it has the version %d, and this agi knows %d", c.Version, cursorVersion))
	}
	for _, p := range c.Plans {
		slices.Sort(p.Seen)
		slices.Sort(p.Again)
	}
	return c, ""
}

func (c *cursor) same(o *cursor) bool { return reflect.DeepEqual(c, o) }

func (c *cursor) save(file string) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return writeFile(file, data)
}

// writeFile replaces file, which is in the folder of the cursors.
func writeFile(file string, data []byte) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	if err := private.Mkdir(dir); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if _, err := os.Lstat(file); errors.Is(err, fs.ErrNotExist) {
		forget(dir)
	}
	tmp, err := os.CreateTemp(dir, ".cursor-*") // mode 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// forget removes the files of dir that nobody wrote for forgetAfter.
func forget(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) > forgetAfter {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// nextPlan is the cursor of a plan after the text of c. A key stays only while the plan still has what it names, so
// that something that comes back is new again; while the plan cannot be read or is not for this session, all stay.
func nextPlan(me planstore.Origin, t planstore.TeamPlan, was planCursor, c *choice) planCursor {
	next := planCursor{Known: was.Known}
	keep := func(string) bool { return true }
	looked := false // whether the session was offered what the plan has
	if t.Err == nil {
		if len(c.waits[t.ID]) == 0 {
			next.Source = t.Source
		}
		if forUs := scopeOf(me, t, was); forUs != nil {
			next.Known, looked = true, true
			keep = forUs.still
		} else {
			keep = func(key string) bool { return !strings.HasPrefix(key, "p:") }
		}
	}
	again := map[string]bool{} // decisions that the session was shown as they are now, which replaces what it saw before
	for key := range c.done[t.ID] {
		if strings.HasPrefix(key, "d:") {
			again[goneKey(key)] = true
		}
	}
	for _, key := range was.Seen {
		if again[goneKey(strings.Replace(key, "D:", "d:", 1))] {
			continue
		}
		if keep(key) || c.waits[t.ID][goneKey(key)] {
			next.Seen = append(next.Seen, key)
		}
	}
	for key := range c.done[t.ID] {
		if strings.HasPrefix(key, gone) {
			continue // keep dropped what it is about
		}
		if c.leftOut[t.ID][key] {
			key = unshown(key)
		}
		next.Seen = append(next.Seen, key)
	}
	slices.Sort(next.Seen)
	next.Seen = slices.Compact(next.Seen)
	for _, key := range was.Again {
		if c.waits[t.ID][key] || !looked && !c.done[t.ID][key] { // the others were shown, or do not count any more
			next.Again = append(next.Again, key)
		}
	}
	return next
}

// gone starts the key of an update that says that something the session was shown is not there any more.
const gone = "u:"

// goneKey is that key for the key of a blocker or a decision.
func goneKey(key string) string {
	if id, ok := strings.CutPrefix(key, "d:"); ok {
		id, _, _ = strings.Cut(id, ":") // whoever supersedes it
		key = "d:" + id
	}
	return gone + key
}

// unshown is the key of a blocker or a decision that was left out. No text ever says that it is gone.
func unshown(key string) string {
	if len(key) > 1 && key[1] == ':' {
		return strings.ToUpper(key[:1]) + key[1:]
	}
	return key
}
