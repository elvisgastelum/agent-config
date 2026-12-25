package ops

import (
	"path/filepath"
	"slices"
	"sort"

	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/textedit"
)

// proofs says which records still prove what they created. Once a record's change is gone, the user
// may have made its file and folders again, so the record alone proves nothing. Another change of
// the same item that is still in the file or folder, as it was written, does: an item is always written as a whole, so
// had the user made them again, both would have been recorded afresh. Another item's change does
// not: it may have come later.
type proofs struct {
	records []*manifest.Record
	gone    map[*manifest.Record]bool
	// intact has the records whose change is exactly as agent-config wrote it.
	intact map[*manifest.Record]bool
}

// readProofs looks at the records before a plan or an uninstall changes any file.
func readProofs(records []*manifest.Record) *proofs {
	p := &proofs{records: slices.Clone(records), gone: map[*manifest.Record]bool{}, intact: map[*manifest.Record]bool{}}
	texts := map[string]*string{}
	for _, r := range records {
		text, ok := texts[r.Path]
		if !ok {
			text = readPtr(r.Path)
			texts[r.Path] = text
		}
		p.gone[r] = changeGone(r, text)
		if h, err := handlerFor(r.Kind); err == nil && !p.gone[r] {
			state, err := h.state(nil, r, *text)
			p.intact[r] = err == nil && state == StateOK
		}
	}
	return p
}

// changeGone reports whether what the record wrote is no longer in its file, whose text is current.
// A value the user changed is still there.
func changeGone(r *manifest.Record, current *string) bool {
	if current == nil {
		return true
	}
	switch r.Kind {
	case manifest.KindBlock:
		return !textedit.HasBlock(*current, textedit.Markers(r.Markers))
	case manifest.KindFrontmatter:
		return r.Key != nil && !textedit.GetFrontmatter(*current, *r.Key).Present
	case manifest.KindJSONHook, manifest.KindJSONSet:
		root, err := jsonc.ParseJSON(r.Path, *current)
		if err != nil {
			return false
		}
		if r.Kind == manifest.KindJSONHook {
			return hookGroupOf(root, r) < 0
		}
		_, present := jsonc.GetAt(root, r.Pointer)
		return !present
	}
	return false
}

// siblings are the records of r's item whose change is intact, those that in accepts.
func (p *proofs) siblings(r *manifest.Record, in func(*manifest.Record) bool) []*manifest.Record {
	var out []*manifest.Record
	for _, o := range p.records {
		if o != r && p.intact[o] && itemOf(o) == itemOf(r) && in(o) {
			out = append(out, o)
		}
	}
	return out
}

// settlePlan settles every record of the items in plan, in set. It runs before the first write: what
// the plan writes proves nothing about what was there before, and a plan can leave some of an item
// out or fail on it.
func (p *proofs) settlePlan(plan []Planned, set *recordSet) {
	items := map[string]bool{}
	for _, planned := range plan {
		items[planned.Op.Item] = true
		if planned.Record != nil {
			items[itemOf(planned.Record)] = true
		}
		if r := set.get(manifest.OpKey(planned.Op)); r != nil && planned.Record == nil {
			items[itemOf(r)] = true
		}
	}
	for _, r := range p.records {
		// Another value may be in a file the user made again: writing over it must not make that
		// file, or its folder, agent-config's.
		if r.Kind == manifest.KindJSONSet && !p.intact[r] && items[itemOf(r)] {
			p.gone[r] = true
		}
		if key := manifest.RecordKey(r); p.gone[r] && items[itemOf(r)] && set.get(key) == r {
			settled := p.settle(r)
			p.gone[settled] = true
			set.set(key, settled)
		}
	}
}

// itemOf is the record's item, "" when it has none.
func itemOf(r *manifest.Record) string {
	if r.Item == nil {
		return ""
	}
	return *r.Item
}

// settle returns r with only the proof that still holds: r itself while its change is in place.
// What the rest of its item in the same file and folders still proves goes to those records.
func (p *proofs) settle(r *manifest.Record) *manifest.Record {
	if !p.gone[r] {
		return r
	}
	p.passOn(r)
	out := *r
	out.CreatedDirs = []string{}
	out.CreatedFile, out.TrailingNewline = nil, nil
	out.HookCreated, out.ExistingDepth = nil, nil
	if r.Kind == manifest.KindJSONSet {
		// Without a depth an undo takes every parent for a created one.
		depth := len(r.Pointer) - 1
		out.ExistingDepth = &depth
	}
	return &out
}

// passOn gives what the gone r created to the records of its item that are still in it.
func (p *proofs) passOn(r *manifest.Record) {
	handOverDirs([]*manifest.Record{r}, p.siblings(r, func(*manifest.Record) bool { return true }))
	same := p.siblings(r, func(o *manifest.Record) bool { return o.Path == r.Path && sharesFile(o.Kind) })
	if len(same) == 0 {
		return
	}
	if isTrue(r.CreatedFile) {
		for _, o := range same {
			o.CreatedFile = boolPtr(true)
		}
	}
	text, _ := readText(r.Path)
	root, err := jsonc.ParseJSON(r.Path, text)
	if err != nil {
		return
	}
	switch r.Kind {
	case manifest.KindJSONSet:
		handOverParents(r, root, same)
	case manifest.KindJSONHook:
		// Which group r was in is not recorded. When it created the event, or all hooks, its item
		// also created the groups its other hooks of that event are in, so any of them stands for it.
		level := hookLevel(r)
		if level < hookLevelEvent || r.Event == nil {
			return
		}
		for _, o := range same {
			if o.Kind != manifest.KindJSONHook || hookLevel(o) == 0 || hookLevel(o) >= level {
				continue
			}
			// The hook of another event shares only the hooks object with r.
			if *o.Event == *r.Event || hookLevel(o) == hookLevelEvent {
				created := *r.HookCreated
				o.HookCreated = &created
			}
		}
	}
}

// addMissingDirs adds the folders that writing the record's file is about to create.
func addMissingDirs(r *manifest.Record) {
	r.CreatedDirs = slices.Clone(r.CreatedDirs)
	for _, dir := range missingDirs(filepath.Dir(r.Path)) {
		if !slices.Contains(r.CreatedDirs, dir) {
			r.CreatedDirs = append(r.CreatedDirs, dir)
		}
	}
	sort.SliceStable(r.CreatedDirs, func(i, j int) bool { return jsLen(r.CreatedDirs[i]) > jsLen(r.CreatedDirs[j]) })
}
