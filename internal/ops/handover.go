package ops

import (
	"encoding/json"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/textedit"
)

// Only the record that created a shared file, folder or JSON container says so. When that record
// goes first, what it proves passes to records that stay, so the last one can remove what
// agent-config created. Nothing is inferred: a thing no record says agent-config created stays.
// This is an intentional difference from TypeScript, which drops the proof with the record.

// handOver passes what the undone record r proves about its file to others, the records not undone
// yet. before is the file's text when r's change was still in it, after the text without it. Two records may hold the same
// proof: whatever they created is removed only once it is empty.
func handOver(r *manifest.Record, before, after string, others []*manifest.Record) {
	var same []*manifest.Record
	for _, o := range others {
		if o != r && o.Path == r.Path && sharesFile(o.Kind) && !changeGone(o, &before) {
			same = append(same, o)
		}
	}
	if len(same) == 0 || !sharesFile(r.Kind) {
		return
	}
	switch r.Kind {
	case manifest.KindBlock:
		if r.TrailingNewline != nil && !*r.TrailingNewline {
			// The newline comes off once: with r, or else with the last block.
			taken := !endsInBlock(after)
			for _, o := range same {
				if o.Kind == manifest.KindBlock {
					o.TrailingNewline = boolPtr(taken)
				}
			}
		}
	default:
		root, err := jsonc.ParseJSON(r.Path, before)
		if err != nil {
			return
		}
		if r.Kind == manifest.KindJSONHook {
			handOverHook(r, root, same)
		} else {
			handOverParents(r, root, same)
		}
		// Undoing r may drop a comment beside it, so the file no longer shows it held one.
		if !json.Valid([]byte(before)) {
			return
		}
	}
	if isTrue(r.CreatedFile) {
		for _, o := range same {
			o.CreatedFile = boolPtr(true)
		}
	}
}

// provesFile reports whether o created the file at path and its change is still in it. A file
// without it may be one the user made in its place.
func (e *Engine) provesFile(o *manifest.Record, path string) bool {
	if o.Path != path || !sharesFile(o.Kind) || !isTrue(o.CreatedFile) {
		return false
	}
	state, err := e.RecordState(o)
	return err == nil && state == StateOK
}

// sharesFile reports a kind whose records can edit one file together.
func sharesFile(k manifest.Kind) bool {
	return k == manifest.KindBlock || k == manifest.KindJSONSet || k == manifest.KindJSONHook
}

// handOverParents passes on the parent objects r created that another pointer runs through. r
// proves the parents below depth ExistingDepth; the heir must continue from there without a gap,
// because a parent in the gap is not known to be agent-config's.
func handOverParents(r *manifest.Record, root *jsonc.Value, others []*manifest.Record) {
	if r.ExistingDepth == nil {
		return
	}
	var heir *manifest.Record
	best := *r.ExistingDepth
	for _, o := range others {
		if o.Kind != manifest.KindJSONSet || o.ExistingDepth == nil {
			continue
		}
		if _, present := jsonc.GetAt(root, o.Pointer); !present {
			continue
		}
		shared := 0
		for shared < len(r.Pointer)-1 && shared < len(o.Pointer)-1 && r.Pointer[shared] == o.Pointer[shared] {
			shared++
		}
		if shared > best && *o.ExistingDepth <= shared {
			heir, best = o, shared
		}
	}
	if heir != nil && *heir.ExistingDepth > *r.ExistingDepth {
		depth := *r.ExistingDepth
		heir.ExistingDepth = &depth
	}
}

// The levels of hookLevel.
const (
	hookLevelGroup = 2
	hookLevelEvent = 3
	hookLevelHooks = 4
)

// hookLevel orders how much of a hook's structure a record created: its entry only, the group
// around it, the event around that, and the hooks object. 0 is unknown.
func hookLevel(r *manifest.Record) int {
	if r.HookCreated == nil {
		return 0
	}
	return 1 + slices.Index([]manifest.HookCreated{
		manifest.HookCreatedEntry, manifest.HookCreatedGroup, manifest.HookCreatedEvent, manifest.HookCreatedHooks,
	}, *r.HookCreated)
}

// handOverHook passes on the hook containers r created that hold another record's hook. As with
// parents, the heir must have created everything between its hook and the innermost container it
// shares with r.
func handOverHook(r *manifest.Record, root *jsonc.Value, others []*manifest.Record) {
	level := hookLevel(r)
	if level < hookLevelGroup {
		return
	}
	at := hookGroupOf(root, r)
	if at < 0 {
		return
	}
	var heir *manifest.Record
	best := hookLevelHooks + 1 // the innermost container shared with an heir
	for _, o := range others {
		if o.Kind != manifest.KindJSONHook || hookLevel(o) == 0 {
			continue
		}
		g := hookGroupOf(root, o)
		if g < 0 {
			continue
		}
		shared := hookLevelHooks
		if *o.Event == *r.Event {
			shared = hookLevelEvent
			if g == at {
				shared = hookLevelGroup
			}
		}
		if shared < best && shared <= level && hookLevel(o) >= shared-1 {
			heir, best = o, shared
		}
	}
	if heir != nil && hookLevel(heir) < level {
		created := *r.HookCreated
		heir.HookCreated = &created
	}
}

// hookGroupOf is the index of the group that holds the record's hook, or -1.
func hookGroupOf(root *jsonc.Value, r *manifest.Record) int {
	if r.Event == nil || r.Command == nil {
		return -1
	}
	for i, g := range hookGroups(root, *r.Event) {
		if g.Kind != jsonc.Object {
			continue
		}
		hooks, _ := groupHooks(g)
		for _, h := range hooks {
			// One at a time: a null entry before the hook is an error there, but does not hide it here.
			if j, err := hookIndexStrict([]*jsonc.Value{h}, *r.Command, r.Args); err == nil && j == 0 {
				return i
			}
		}
	}
	return -1
}

// sameHookGroup reports whether hook a in text before and hook b in text after are in the same group.
func sameHookGroup(before string, a *manifest.Record, after string, b *manifest.Record) bool {
	matcher := func(text string, r *manifest.Record) (string, bool) {
		root, err := jsonc.ParseJSON(r.Path, text)
		if err != nil {
			return "", false
		}
		at := hookGroupOf(root, r)
		if at < 0 {
			return "", false
		}
		m, _ := hookGroups(root, *r.Event)[at].Get("matcher")
		return *r.Event + "\x00" + jsonc.CanonicalJSON(m), true
	}
	x, ok := matcher(before, a)
	y, found := matcher(after, b)
	return ok && found && x == y
}

// handOverDirs passes on the folders the undone records created that are still there and hold the
// target of a record that stays and whose change is still in place.
func handOverDirs(undone, remaining []*manifest.Record) {
	for _, r := range undone {
		for _, dir := range r.CreatedDirs {
			if !isRealDir(dir) {
				continue
			}
			var heir *manifest.Record
			for _, o := range remaining {
				if o == r || !underLink(o.Path, dir) || o.Path == dir || changeGone(o, readPtr(o.Path)) {
					continue
				}
				if slices.Contains(o.CreatedDirs, dir) {
					heir = nil
					break
				}
				if heir == nil {
					heir = o
				}
			}
			if heir != nil {
				heir.CreatedDirs = append(slices.Clone(heir.CreatedDirs), dir)
				sort.SliceStable(heir.CreatedDirs, func(i, j int) bool {
					return jsLen(heir.CreatedDirs[i]) > jsLen(heir.CreatedDirs[j])
				})
			}
		}
	}
}

// isRealDir reports a folder that is not a link to one: a link is the user's.
func isRealDir(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.IsDir() && !isLink(path, st)
}

// isTrue reports a present true.
func isTrue(b *bool) bool { return b != nil && *b }

// endsInBlock reports whether the last line of text closes a managed block.
func endsInBlock(text string) bool {
	text = strings.TrimRight(text, "\n")
	last := text[strings.LastIndex(text, "\n")+1:]
	for _, end := range []string{"<!-- END agent-config", "# END agent-config", textedit.LegacyBlockEnd} {
		if strings.HasPrefix(last, end) {
			return true
		}
	}
	return false
}

// dropCreated removes a shared file agent-config created. A link in its place is the user's, so
// then only what it points at is emptied, to rest.
func (e *Engine) dropCreated(path, rest string) error {
	if st, err := os.Lstat(path); err == nil && isLink(path, st) {
		return e.writeAtomic(path, rest, false)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
