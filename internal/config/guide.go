package config

import (
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// GuideItem is the catalog item that explains agi to agents; removing it is remembered.
const GuideItem = "guide"

// GuideRemovedKey is the config key listing the runtimes the user removed the guide from.
const GuideRemovedKey = "guideRemovedFrom"

// RemoveGuide remembers that the user removed the guide from runtimes.
func (c *Config) RemoveGuide(runtimes []tiers.Runtime) {
	c.GuideRemoved = inRuntimeOrder(slices.Concat(c.GuideRemoved, runtimes))
}

// KeepGuide forgets that the user removed the guide from runtimes.
func (c *Config) KeepGuide(runtimes []tiers.Runtime) {
	c.GuideRemoved = inRuntimeOrder(slices.DeleteFunc(slices.Clone(c.GuideRemoved), func(r tiers.Runtime) bool {
		return slices.Contains(runtimes, r)
	}))
}

// ResetGuideRemoval forgets every removal of the guide.
func (c *Config) ResetGuideRemoval() { c.GuideRemoved, c.unknownGuideRemoved = nil, nil }

// HasGuideRemoval reports whether some removal of the guide is remembered.
func (c *Config) HasGuideRemoval() bool {
	return len(c.GuideRemoved) > 0 || len(c.unknownGuideRemoved) > 0
}

// inRuntimeOrder is the known runtimes among runtimes, in tiers.Runtimes order without repeats;
// nil when there are none.
func inRuntimeOrder(runtimes []tiers.Runtime) []tiers.Runtime {
	var out []tiers.Runtime
	for _, r := range tiers.Runtimes {
		if slices.Contains(runtimes, r) {
			out = append(out, r)
		}
	}
	return out
}

// guideRemovedOf reads a saved removal list: the known runtimes and the other names.
func guideRemovedOf(v value) ([]tiers.Runtime, []string) {
	if v.kind != kindArray {
		return nil, nil
	}
	var unknown []string
	for _, name := range unknownRuntimesOf(v) {
		if !slices.Contains(unknown, name) {
			unknown = append(unknown, name)
		}
	}
	return inRuntimeOrder(runtimesOf(v)), unknown
}

// guideRemovedOut is the saved form of a removal list.
func guideRemovedOut(known []tiers.Runtime, unknown []string) out {
	names := []out{}
	for _, r := range known {
		names = append(names, outString(string(r)))
	}
	for _, name := range unknown {
		names = append(names, outString(name))
	}
	return outArray(names)
}

// CarryGuideRemoval returns the config bytes saved, about to be restored over live, with the
// removals recorded in live: they join saved's list and leave its guide entry. Every other member
// stays as saved. saved is returned as it is when nothing changes, and may be nil for no file.
func CarryGuideRemoval(live, saved []byte) []byte {
	liveRoot, err := decodeDocument(live)
	if err != nil {
		return saved
	}
	liveList, _ := liveRoot.get(GuideRemovedKey)
	known, unknown := guideRemovedOf(liveList)
	if len(known) == 0 && len(unknown) == 0 {
		return saved
	}
	if saved == nil {
		return renderDocument([]member{{GuideRemovedKey, guideRemovedOut(known, unknown)}})
	}
	root, err := decodeDocument(saved)
	if err != nil || root.kind != kindObject {
		return saved
	}
	savedList, _ := root.get(GuideRemovedKey)
	savedKnown, savedUnknown := guideRemovedOf(savedList)
	changed := slices.ContainsFunc(known, func(r tiers.Runtime) bool { return !slices.Contains(savedKnown, r) }) ||
		slices.ContainsFunc(unknown, func(n string) bool { return !slices.Contains(savedUnknown, n) })
	known = inRuntimeOrder(slices.Concat(known, savedKnown))
	// live's names go first, so that carrying a result again gives the same bytes.
	for _, name := range savedUnknown {
		if !slices.Contains(unknown, name) {
			unknown = append(unknown, name)
		}
	}
	// The whole list, not only live's: a result carried again has all of it as live's.
	removed := slices.Clone(known)
	for _, name := range unknown {
		removed = append(removed, tiers.Runtime(name))
	}

	members, found := []member{}, false
	for _, k := range root.keys {
		v := root.obj[k]
		m := member{k, outRaw(v.raw)}
		switch {
		case k == GuideRemovedKey:
			m.val, found = guideRemovedOut(known, unknown), true
		case k == "catalog" && v.kind == kindArray:
			if entries, dropped := withoutGuide(v.arr, removed); dropped {
				m.val, changed = outArray(entries), true
			}
		}
		members = append(members, m)
	}
	if !changed {
		return saved
	}
	if !found {
		members = append(members, member{GuideRemovedKey, guideRemovedOut(known, unknown)})
	}
	return renderDocument(members)
}

// withoutGuide is the saved catalog entries with runtimes removed from the user-scope guide, and
// whether that changed anything.
func withoutGuide(entries []value, runtimes []tiers.Runtime) (kept []out, changed bool) {
	kept = []out{}
	for _, e := range entries {
		item, _ := e.get("item")
		project, _ := e.get("project")
		if !item.isString() || item.str != GuideItem || (project.isString() && project.str != "") {
			kept = append(kept, outRaw(e.raw))
			continue
		}
		left, ok := UnknownEntry{raw: e.raw}.without(runtimes)
		changed = changed || !ok || left.raw != e.raw
		if ok {
			kept = append(kept, outRaw(left.raw))
		}
	}
	return kept, changed
}

// renderDocument is the file text of a document with members.
func renderDocument(members []member) []byte {
	var b strings.Builder
	outObject(members).render(&b, 0)
	b.WriteByte('\n')
	return []byte(b.String())
}
