package planrepo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/version"
)

// settingsMark is in Clone.Home: the blob ids of the settings file that a move of this machine wrote last, and
// of the committed one that it changed. The sync commits exactly this change of the file and no other, see wroteSettings.
const settingsMark = "moved-settings"

// MovedPage is a page as CheckMove and Move take it: a folder that is only one file.
func MovedPage(name string, text []byte) Moved {
	return Moved{Dir: name, Files: map[string][]byte{"": text}}
}

// PageProblem says why agi could not share or merge the text of a page, "" when it can.
func PageProblem(text []byte) string {
	if why := notText(text); why != "" {
		return why
	}
	if HasConflictMarkers(string(text)) {
		return "has the markers of a merge conflict"
	}
	return ""
}

// PageText returns the text of a page of the clone as it is now.
func (c *Clone) PageText(name string) (text []byte, there bool, err error) { return c.readFile(name) }

// UnknownPages returns the pages of the clone that git does not know yet, so no sync shares them.
func (c *Clone) UnknownPages(ctx context.Context) (map[string]bool, error) {
	out, err := c.Git(ctx, "ls-files", "-z", "--others", "--", PRDsDir, SprintsDir)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, name := range strings.Split(out, "\x00") {
		if name != "" {
			names[name] = true
		}
	}
	return names, nil
}

// PagesHad returns the texts, by their git names (see BlobID), that each of the pages has or had in the commits of
// the plan branch of this machine. A page that no commit ever had is missing.
func (c *Clone) PagesHad(ctx context.Context, names []string) (map[string]map[string]bool, error) {
	had := map[string]map[string]bool{}
	r, err := c.refs(ctx)
	if err != nil || r.local == "" {
		return had, err
	}
	for part := range slices.Chunk(names, 200) {
		versions, err := c.versions(ctx, r.local, part)
		if err != nil {
			return nil, err
		}
		for _, v := range versions {
			if had[v.name] == nil {
				had[v.name] = map[string]bool{}
			}
			had[v.name][v.by.Content] = true
		}
	}
	return had, nil
}

// MovePages writes the settings file, unless settings is nil, and the pages, and tells git about the pages and about
// known, pages that are in the clone already. The next sync shares all of it with one commit. It runs with the lock,
// after CheckMove, CheckWrite and SettingsToChange. When it fails, done says how many of the pages are in the clone.
func (c *Clone) MovePages(ctx context.Context, settings []byte, pages []Moved, known []string) (done int, err error) {
	if settings != nil {
		ids, err := c.blobIDs(ctx, "HEAD", []string{SettingsFile})
		if err != nil {
			return 0, err
		}
		// First the mark: without it the sync would hold the file back.
		if err := writeWhole(filepath.Join(c.Home, settingsMark), []byte(ids[SettingsFile]+" "+blobID(settings)+"\n")); err != nil {
			return 0, err
		}
		if err := at("settings", ""); err != nil {
			return 0, err
		}
		if err := writeWhole(c.file(SettingsFile), settings); err != nil {
			return 0, err
		}
	}
	if len(pages) > 0 {
		done, err = c.Move(pages)
	}
	add := slices.Clone(known)
	for _, p := range pages[:done] {
		add = append(add, p.Dir)
	}
	if atErr := at("add pages", ""); atErr != nil {
		return done, atErr
	}
	for part := range slices.Chunk(add, 200) { // Windows limits the length of a command
		if _, addErr := c.Git(ctx, append([]string{"--literal-pathspecs", "add", "--force", "--"}, part...)...); addErr != nil {
			return done, errors.Join(err, addErr)
		}
	}
	return done, err
}

// wroteSettings reports whether data is the settings file as the last move of this machine wrote it, and committed,
// the blob id of the committed one, still the file that it changed. An editor that saves an old text later would else
// undo what others did since.
func (c *Clone) wroteSettings(committed string, data []byte) (bool, error) {
	mark, err := readSmall(filepath.Join(c.Home, settingsMark))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil && strings.TrimSpace(string(mark)) == committed+" "+blobID(data), err
}

// SettingsToChange returns the settings file of the clone for a change by agi. It fails when somebody edited the file
// in the clone, since the change would share that edit too.
func (c *Clone) SettingsToChange(ctx context.Context) ([]byte, error) {
	file := c.file(SettingsFile)
	data, err := readSettings(file)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	ids, err := c.blobIDs(ctx, "HEAD", []string{SettingsFile})
	if err != nil || ids[SettingsFile] == blobID(data) {
		return data, err
	}
	ours, err := c.wroteSettings(ids[SettingsFile], data)
	if err == nil && !ours {
		err = fmt.Errorf("%s has a change that is not in the plan repo, and agi does not share it. Make that change in your own clone of the plan repo and push it, then put the file back with git -C %s checkout -- %s",
			file, ShellWord(c.Root), SettingsFile)
	}
	return data, err
}

// AddedProduct says what AddProducts did with a product.
type AddedProduct struct {
	New     bool     // it was not in the file
	Set     []string // keys that the product in the file did not have
	Differs []string // keys that have another value in the file, which stays
	Err     error    // it cannot be in the file
}

// AddProducts adds the products to the text of a settings file, and the keys that a product there does not have. It
// changes no value that is there. Everything outside of "products" keeps its bytes, and out is data itself when there is nothing to add.
func AddProducts(data []byte, add []Product) (out []byte, did []AddedProduct, err error) {
	s, _, err := parse(data, version.Running(), version.ReleaseLine())
	if err != nil {
		return nil, nil, err
	}
	list, changed := slices.Clone(s.Products), false
	for _, p := range add {
		var a AddedProduct
		i := slices.IndexFunc(list, func(q Product) bool { return q.ID == p.ID })
		switch {
		case i < 0:
			text, err := productsJSON([]Product{p})
			if err == nil {
				_, err = parseProducts(text)
			}
			if a.Err = err; err == nil {
				list, a.New = append(list, p), true
			}
		default:
			want := list[i]
			for _, k := range []struct {
				name     string
				old, new *string
			}{{"name", &want.Name, &p.Name}, {"urlTemplate", &want.URLTemplate, &p.URLTemplate}} {
				switch {
				case *k.new == "" || *k.new == *k.old:
				case *k.old != "":
					a.Differs = append(a.Differs, k.name)
				default:
					*k.old = *k.new
					a.Set = append(a.Set, k.name)
				}
			}
			if len(a.Set) > 0 {
				text, err := productsJSON([]Product{want})
				if err == nil {
					_, err = parseProducts(text)
				}
				if err != nil {
					a = AddedProduct{Err: err}
				} else {
					list[i] = want
				}
			}
		}
		changed = changed || a.New || len(a.Set) > 0
		did = append(did, a)
	}
	if !changed {
		return data, did, nil
	}
	text, err := productsJSON(list)
	if err != nil {
		return nil, nil, err
	}
	if out, err = setProducts(data, text); err != nil {
		return nil, nil, err
	}
	if len(out) > maxSettingsSize {
		return nil, nil, fmt.Errorf("%s would be larger than %d KiB", SettingsFile, maxSettingsSize>>10)
	}
	_, _, err = parse(out, version.Running(), version.ReleaseLine())
	return out, did, err
}

// productsJSON is the value of "products" as NewSettings writes it.
func productsJSON(list []Product) ([]byte, error) {
	type product struct {
		ID          string `json:"id"`
		Name        string `json:"name,omitempty"`
		URLTemplate string `json:"urlTemplate,omitempty"`
	}
	items := make([]product, len(list))
	for i, p := range list {
		items[i] = product(p)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("  ", "  ")
	err := enc.Encode(items)
	return bytes.TrimSpace(buf.Bytes()), err
}

// setProducts puts value in the place of "products" of a valid settings file, or adds the key at the end.
func setProducts(data, value []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	last := int64(0)
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var old json.RawMessage
		if err := dec.Decode(&old); err != nil {
			return nil, err
		}
		last = dec.InputOffset()
		if key == "products" {
			return slices.Concat(data[:last-int64(len(old))], value, data[last:]), nil
		}
	}
	return slices.Concat(data[:last], []byte(",\n  \"products\": "), value, data[last:]), nil // format is always there
}

// mergeSettings merges a settings file to which this machine only added products, or keys of products, with the one
// of the plan repo. Where both set a key, the plan repo wins, and a product that it removed stays removed. ok is false
// for any other change.
func mergeSettings(base, ours, theirs []byte) (merged []byte, ok bool) {
	was, _, err := parse(base, version.Running(), version.ReleaseLine())
	if err != nil {
		return nil, false
	}
	now, _, err := parse(ours, version.Running(), version.ReleaseLine())
	if err != nil {
		return nil, false
	}
	other, _, err := parse(theirs, version.Running(), version.ReleaseLine())
	if err != nil {
		return nil, false
	}
	again, _, err := AddProducts(base, now.Products)
	if err != nil {
		return nil, false
	}
	if only, _, err := parse(again, version.Running(), version.ReleaseLine()); err != nil || !reflect.DeepEqual(only, now) {
		return nil, false
	}
	find := func(list []Product, id string) (Product, bool) {
		i := slices.IndexFunc(list, func(p Product) bool { return p.ID == id })
		if i < 0 {
			return Product{}, false
		}
		return list[i], true
	}
	var add []Product
	for _, p := range now.Products {
		old, had := find(was.Products, p.ID)
		if _, there := find(other.Products, p.ID); had && !there {
			continue
		}
		// Only what this machine set, so a key that they took out stays out.
		if old.Name != "" {
			p.Name = ""
		}
		if old.URLTemplate != "" {
			p.URLTemplate = ""
		}
		add = append(add, p)
	}
	merged, _, err = AddProducts(theirs, add)
	return merged, err == nil
}
