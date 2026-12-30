package prd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// Two people can take the same PRD id at once: their files have different names, so git sees no conflict. A sync
// therefore looks for ids that two pages of the plan repo have, before it pushes anything, and gives the later page
// the next number.
//
// The page that had the id in the plan repo first keeps it: the order is that of the pushed commits, never a clock.
// A page whose pushed text has another id, and one that was never pushed, come after every page that was pushed with
// the id. When both were pushed with it, which happens only without agi, every machine must find the same number, so
// it counts only the ids in the plan repo.

func init() { planrepo.AfterFetch(planrepo.OrderPRDIDs, "PRD ids", settleIDs) }

var (
	goodID   = regexp.MustCompile(`^PRD-[A-Z0-9][A-Z0-9-]*-[0-9]{1,9}$`)
	idLineRE = regexp.MustCompile(`(?mi)^["']?id["']?[ \t]*:[ \t]*["']?(PRD-[A-Z0-9-]+)["']?[ \t]*(?:#.*)?\r?$`)
)

// page is a PRD of the plan repo.
type page struct {
	name string // slash path in the plan repo
	text []byte
	id   string // in upper case; "" when it has none that agi gives out
	open bool   // in conflict: text is the version of the plan repo, and only a person changes the file
}

// product is the id of the product whose folder holds the page.
func (p page) product() string { return path.Base(path.Dir(p.name)) }

// readPages reads the PRDs in the folders of all products, in the order of their names.
func readPages(root string) ([]page, error) {
	dirs, err := os.ReadDir(filepath.Join(root, planrepo.PRDsDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []page
	for _, d := range dirs {
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, planrepo.PRDsDir, d.Name())
		names, err := mdFiles(dir)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if strings.HasPrefix(name, ".") {
				continue
			}
			text, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return nil, err
			}
			list = append(list, page{name: path.Join(planrepo.PRDsDir, d.Name(), name), text: text, id: idOf(text)})
		}
	}
	return list, nil
}

// idOf is the id of a PRD, also when its frontmatter has a mistake somewhere else.
func idOf(text []byte) string {
	fm, ok, err := ParseFrontmatter(text)
	if !ok {
		return ""
	}
	id := strings.ToUpper(strings.TrimSpace(fm.ID))
	if err != nil {
		if m := idLineRE.FindSubmatch(text); m != nil {
			id = strings.ToUpper(string(m[1]))
		}
	}
	if !goodID.MatchString(id) {
		return ""
	}
	return id
}

// idsIn returns the id of a PRD and whatever else looks like one, for a page with a mistake or in conflict.
func idsIn(text []byte) []string {
	ids := []string{idOf(text)}
	for _, m := range idLineRE.FindAllSubmatch(text, -1) {
		ids = append(ids, strings.ToUpper(string(m[1])))
	}
	return ids
}

// nextNumber is the id after the highest number that a product has in ids.
func nextNumber(productID string, ids []string) string {
	prefix, highest := Prefix(productID), 0
	for _, id := range ids {
		if rest, ok := strings.CutPrefix(id, prefix); ok && allDigits(rest) && goodID.MatchString(id) {
			if n, err := strconv.Atoi(rest); err == nil {
				highest = max(highest, n)
			}
		}
	}
	return fmt.Sprintf("%s%03d", prefix, highest+1)
}

// NextInRepo is the next free id of a product in the plan repo at root. A page with a mistake in it, or in conflict,
// stops nobody: every line of it that looks like an id counts.
func NextInRepo(root, productID string) (string, error) {
	list, err := readPages(root)
	if err != nil {
		return "", err
	}
	var ids []string
	for _, p := range list {
		ids = append(ids, idsIn(p.text)...)
	}
	return nextNumber(productID, ids), nil
}

// settleIDs is the step of a sync. commit is the newest one of the plan repo. When an editor saves a page meanwhile,
// it starts again with the new text.
func settleIDs(ctx context.Context, c *planrepo.Clone, commit string) error {
	s := settler{Clone: c, commit: commit}
	for range 5 {
		err := s.settle(ctx)
		if errors.Is(err, planrepo.ErrPageChanged) {
			continue
		}
		if err == nil && !s.wrote {
			c.Unchanged()
		}
		return err
	}
	return errors.New("the PRDs keep changing while agi works on them; a later command settles their ids")
}

// settler is one run of settleIDs.
type settler struct {
	*planrepo.Clone
	commit string
	pushed map[string][]byte // the PRDs of commit; nil until they are needed
	given  []string          // ids that pushed pages got in this run
	wrote  bool
}

// texts returns the PRDs of the commit.
func (c *settler) texts(ctx context.Context) (map[string][]byte, error) {
	if c.pushed == nil {
		var err error
		if c.pushed, err = c.PRDsAt(ctx, c.commit); err != nil {
			return nil, err
		}
	}
	return c.pushed, nil
}

func (c *settler) settle(ctx context.Context) error {
	list, err := readPages(c.Root)
	if err != nil {
		return err
	}
	for i := range list {
		if p := &list[i]; planrepo.HasConflictMarkers(string(p.text)) {
			pushed, err := c.texts(ctx)
			if err != nil {
				return err
			}
			p.open, p.text, p.id = true, pushed[p.name], idOf(pushed[p.name])
		}
	}
	stuck := map[string]bool{} // names of pages that only a person can change
	for {
		first, late, bothPushed, err := c.sameID(ctx, list, stuck)
		if err != nil {
			return err
		}
		if late == nil {
			break
		}
		if late.open { // the sync names it after every command
			stuck[late.name] = true
			continue
		}
		var ids []string
		if bothPushed {
			pushed, err := c.texts(ctx)
			if err != nil {
				return err
			}
			for _, text := range pushed {
				ids = append(ids, idsIn(text)...)
			}
			ids = append(ids, c.given...)
		} else {
			for _, p := range list {
				ids = append(ids, p.id)
			}
		}
		old, id := late.id, nextNumber(late.product(), ids)
		text := replaceID(late.text, old, id)
		if idOf(text) != id {
			why := fmt.Sprintf("%s has the id %s, which %s had first, and agi cannot change it. Edit the id line of %s; the next number is %s",
				late.name, old, first.name, filepath.Join(c.Root, filepath.FromSlash(late.name)), id)
			if !bothPushed {
				return errors.New(why)
			}
			if err := c.Say(why); err != nil {
				return err
			}
			stuck[late.name] = true
			continue
		}
		mentions, err := Mentions(ctx, c.Clone, old, late.name, first.name)
		if err != nil {
			return err
		}
		said := fmt.Sprintf("%s has the id %s now: %s had %s first", late.name, id, first.name, old)
		if mentions != "" {
			said += ". Check which of the two is meant where " + old + " is named: " + mentions
		}
		if err := c.Say(said); err != nil {
			return err
		}
		if err := c.ReplacePage(late.name, late.text, text); err != nil {
			return err
		}
		late.text, late.id, c.wrote = text, id, true
		if bothPushed {
			c.given = append(c.given, id)
		}
	}
	return nil
}

// mentionsShown is how many files Mentions names.
const mentionsShown = 10

// Mentions lists the files of the plan repo that name the id, without the files except; "" when there are none.
func Mentions(ctx context.Context, c *planrepo.Clone, id string, except ...string) (string, error) {
	names, err := c.FilesNaming(ctx, id)
	if err != nil {
		return "", err
	}
	names = slices.DeleteFunc(names, func(name string) bool { return slices.Contains(except, name) })
	if n := len(names); n > mentionsShown {
		names = append(names[:mentionsShown:mentionsShown], fmt.Sprintf("and %d more", n-mentionsShown))
	}
	return strings.Join(names, ", "), nil
}

// sameID finds two pages with one id: first keeps it and late does not. late is nil when every id is unique. Pages
// that were both pushed with the id come before the others, so what they get does not depend on this machine.
func (c *settler) sameID(ctx context.Context, list []page, stuck map[string]bool) (first, late *page, bothPushed bool, err error) {
	byID := map[string][]*page{}
	for i := range list {
		if p := &list[i]; p.id != "" && !stuck[p.name] {
			byID[p.id] = append(byID[p.id], p)
		}
	}
	var ids, names []string
	for id, pages := range byID {
		if len(pages) > 1 {
			ids = append(ids, id)
			for _, p := range pages {
				names = append(names, p.name)
			}
		}
	}
	if len(ids) == 0 {
		return nil, nil, false, nil
	}
	slices.Sort(ids)
	pushed, err := c.texts(ctx)
	if err != nil {
		return nil, nil, false, err
	}
	place, err := c.PushedOrder(ctx, c.commit, names)
	if err != nil {
		return nil, nil, false, err
	}
	const never = 1 << 30
	at := func(p *page) int {
		if text, ok := pushed[p.name]; !ok {
			return never + 1
		} else if idOf(text) != p.id {
			return never
		}
		return place[p.name]
	}
	for _, id := range ids {
		pages := byID[id]
		slices.SortFunc(pages, func(a, b *page) int { return cmp.Or(cmp.Compare(at(a), at(b)), cmp.Compare(a.name, b.name)) })
		if at(pages[1]) < never {
			return pages[0], pages[1], true, nil
		}
	}
	pages := byID[ids[0]]
	return pages[0], pages[1], false, nil
}

// replaceID puts id in the place of old everywhere in text, in any letter case. PRD-WEB-001 is not in
// PRD-WEB-0012 or X-PRD-WEB-001.
func replaceID(text []byte, old, id string) []byte {
	part := func(b byte) bool { return b == '-' || b == '_' || isASCIILetter(b) || b >= '0' && b <= '9' }
	var out []byte
	at := 0
	for _, m := range regexp.MustCompile("(?i)"+regexp.QuoteMeta(old)).FindAllIndex(text, -1) {
		if m[0] > 0 && part(text[m[0]-1]) || m[1] < len(text) && part(text[m[1]]) {
			continue
		}
		out = append(append(out, text[at:m[0]]...), id...)
		at = m[1]
	}
	return append(out, text[at:]...)
}

// ID is the id of a PRD in upper case, "" when its frontmatter has none that agi gives out.
func ID(text []byte) string { return idOf(text) }

// IDsInRepo returns the PRDs of the plan repo at root by their ids, as slash paths there.
func IDsInRepo(root string) (map[string][]string, error) {
	list, err := readPages(root)
	if err != nil {
		return nil, err
	}
	names := map[string][]string{}
	for _, p := range list {
		ids := []string{p.id}
		if p.id == "" || planrepo.HasConflictMarkers(string(p.text)) {
			ids = slices.Sorted(slices.Values(idsIn(p.text))) // any of them may be the one
		}
		for _, id := range slices.Compact(ids) {
			if id != "" {
				names[id] = append(names[id], p.name)
			}
		}
	}
	return names, nil
}
