package config

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// extras is the members of a saved object that are not read, as compact JSON object text in
// file order; "" when there are none. A string keeps the types holding it comparable.
type extras string

// writeMember adds one member to the compact object text being built in b.
func writeMember(b *strings.Builder, key, raw string) {
	if b.Len() == 0 {
		b.WriteByte('{')
	} else {
		b.WriteByte(',')
	}
	writeString(b, key)
	b.WriteByte(':')
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(raw)); err != nil {
		b.WriteString(raw)
		return
	}
	b.Write(buf.Bytes())
}

// extrasOf keeps the members of the object v whose key is not known.
func extrasOf(v value, known func(string) bool) extras {
	var b strings.Builder
	for _, k := range v.keys {
		if !known(k) {
			writeMember(&b, k, v.obj[k].raw)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	b.WriteByte('}')
	return extras(b.String())
}

// appendTo adds the kept members after m, skipping any key m already has.
func (e extras) appendTo(m []member) []member {
	if e == "" {
		return m
	}
	v, err := decodeDocument([]byte(e))
	if err != nil {
		return m
	}
	for _, k := range v.keys {
		if !slices.ContainsFunc(m, func(x member) bool { return x.key == k }) {
			m = append(m, member{k, outRaw(v.obj[k].raw)})
		}
	}
	return m
}

// with is e's members and then those of other whose key e does not have.
func (e extras) with(other extras) extras {
	var b strings.Builder
	for _, m := range other.appendTo(e.appendTo(nil)) {
		writeMember(&b, m.key, m.val.str)
	}
	if b.Len() == 0 {
		return ""
	}
	b.WriteByte('}')
	return extras(b.String())
}

// isTokenKey reports whether key looks like a token; such keys are never kept in plan settings.
func isTokenKey(key string) bool { return strings.Contains(strings.ToLower(key), "token") }

// documentExtras collects the unknown members of the saved document's fixed objects.
func documentExtras(root value) map[string]extras {
	var all map[string]extras
	keep := func(path string, v value, known func(string) bool) {
		if e := extrasOf(v, known); e != "" {
			if all == nil {
				all = map[string]extras{}
			}
			all[path] = e
		}
	}
	keep("", root, func(k string) bool {
		switch k {
		// The legacy runtimes list is read into the catalog and not written back.
		case "version", "components", "tiers", "reviewTiers", "minLines", "catalog", "plans", "kaneoInstances", DesignRootKey, ChannelKey, InboxModeKey, GuideRemovedKey, "runtimes":
			return true
		}
		return false
	})
	saved, _ := root.get("tiers")
	keep("tiers", saved, func(k string) bool { return tiers.IsRuntime(k) })
	for _, r := range tiers.Runtimes {
		byTier, _ := saved.get(string(r))
		path := joinPath("tiers", string(r))
		keep(path, byTier, func(k string) bool { return tiers.IsTier(k) })
		for _, t := range tiers.Tiers {
			tm, _ := byTier.get(string(t))
			keep(joinPath(path, string(t)), tm, func(k string) bool { return k == "model" || k == "effort" })
		}
	}
	review, _ := root.get("reviewTiers")
	keep("reviewTiers", review, func(k string) bool { return tiers.IsReviewLens(k) })
	plans, _ := root.get("plans")
	keep("plans", plans, func(k string) bool { return k == "tracking" || k == "kaneo" || isTokenKey(k) })
	kaneo, _ := plans.get("kaneo")
	keep("plans.kaneo", kaneo, func(k string) bool {
		return k == "instance" || k == "url" || k == "project" || isTokenKey(k)
	})
	return all
}

// UnknownEntry is a saved catalog entry of an item this binary does not have. Entry is the
// parsed view of it.
type UnknownEntry struct {
	Entry
	// raw is the source text that Marshal writes.
	raw string
}

// parseUnknownEntry returns the entry when it names an item opts does not have.
func parseUnknownEntry(raw value, opts Options) (UnknownEntry, bool) {
	item, ok := raw.get("item")
	if !ok || !item.isString() {
		return UnknownEntry{}, false
	}
	if _, known := savedItem(item.str, opts); known {
		return UnknownEntry{}, false
	}
	entry := Entry{Item: item.str, Runtimes: []tiers.Runtime{}, Settings: Settings{}}
	if p, ok := raw.get("project"); ok && p.isString() {
		entry.Project = p.str
	}
	if r, ok := raw.get("runtimes"); ok && r.kind == kindArray {
		entry.Runtimes = runtimesOf(r)
	}
	if s, ok := raw.get("settings"); ok {
		entry.Settings = settingsOf(s)
	}
	return UnknownEntry{Entry: entry, raw: raw.raw}, true
}

// ForgetUnknown drops the runtimes from the unknown entries match selects, and drops an entry
// once its saved runtimes are all gone. An empty runtimes drops every matching entry. The
// rest of an entry, runtime names this binary does not know included, stays as saved.
func (c *Config) ForgetUnknown(match func(Entry) bool, runtimes []tiers.Runtime) {
	var out []UnknownEntry
	for _, u := range c.Unknown {
		if !match(u.Entry) {
			out = append(out, u)
		} else if len(runtimes) > 0 {
			if left, ok := u.without(runtimes); ok {
				out = append(out, left)
			}
		}
	}
	c.Unknown = out
}

// without is u with the runtimes removed, and false when that leaves it with none.
func (u UnknownEntry) without(runtimes []tiers.Runtime) (UnknownEntry, bool) {
	v, err := decodeDocument([]byte(u.raw))
	if err != nil {
		return u, true
	}
	saved, ok := v.get("runtimes")
	if !ok || saved.kind != kindArray {
		return u, true
	}
	var left []string
	for _, r := range saved.arr {
		if !r.isString() || !slices.Contains(runtimes, tiers.Runtime(r.str)) {
			left = append(left, r.raw)
		}
	}
	if len(left) == len(saved.arr) {
		return u, true
	}
	if len(left) == 0 {
		return UnknownEntry{}, false
	}
	var b strings.Builder
	for _, k := range v.keys {
		raw := v.obj[k].raw
		if k == "runtimes" {
			raw = "[" + strings.Join(left, ",") + "]"
		}
		writeMember(&b, k, raw)
	}
	b.WriteByte('}')
	u.raw = b.String()
	u.Runtimes = slices.DeleteFunc(slices.Clone(u.Runtimes), func(r tiers.Runtime) bool { return slices.Contains(runtimes, r) })
	return u, true
}

// HasUnknownRuntimes reports whether the entry was saved for a runtime this binary does not have.
func (e Entry) HasUnknownRuntimes() bool { return len(e.unknownRuntimes) > 0 }

// KeepUnknownKeys returns e with old's unknown keys and runtime names where e has none of its own.
func (e Entry) KeepUnknownKeys(old Entry) Entry {
	if e.extra == "" {
		e.extra = old.extra
	}
	if e.settingsExtra == "" {
		e.settingsExtra = old.settingsExtra
	}
	if e.unknownRuntimes == nil {
		e.unknownRuntimes = old.unknownRuntimes
	}
	return e
}
