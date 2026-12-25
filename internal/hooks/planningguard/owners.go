package planningguard

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/products"
)

// Owner is a folder a guarded run may write in, commit in and push from: a product's PRD folder
// or, with Company set, the company folder. Remote is the remote its checkout may push to; empty
// means unset.
type Owner struct {
	ID, Dir, Remote string
	Company         bool
}

// HasOrigin reports whether dir's checkout has an origin remote: only such checkouts qualify as
// owners.
func (g *Guard) HasOrigin(dir string) bool {
	url, err := g.Git(dir, "config", "--get", "remote.origin.url")
	return err == nil && url != ""
}

// HasGitComponent reports whether any component of rel is .git, in any letter case: a write
// there (hooks, config) would run code or move git elsewhere.
func HasGitComponent(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	return false
}

// OwnersOf returns the owners in list whose folder holds folder's repository root, the most
// specific only: of nested folders the deepest wins, and owners that share it all own the
// checkout. A folder in no work tree git can name has no owner.
func (g *Guard) OwnersOf(list []Owner, folder string) []Owner {
	root := g.topLevel(folder)
	if root == "" {
		return nil
	}
	var found []Owner
	best := -1
	for _, o := range list {
		rel, ok := g.Rel(o.Dir, root, folder)
		if !ok {
			continue
		}
		// A smaller rel means a deeper folder: count the components rel still has to walk.
		depth := 0
		if rel != "." {
			depth = len(strings.Split(filepath.ToSlash(rel), "/"))
		}
		switch {
		case best < 0 || depth < best:
			best, found = depth, []Owner{o}
		case depth == best:
			found = append(found, o)
		}
	}
	return found
}

// PushDenial checks a git push from folder by its owners (non-empty, from OwnersOf): every push
// URL of origin (pushurl and insteadOf rewrites applied, as git remote get-url --push --all
// reports them) must name each owner's remote, as products.SameRemote decides. Owners are
// checked in order and the first objection is returned; "" allows the push. For an owner with
// no remote, unset gives the detail, or "" to check it like any other owner. mismatch gives the
// detail for an owner whose remote a push URL does not name, with that URL ("" when origin has
// no push URL).
func (g *Guard) PushDenial(owners []Owner, folder string, unset func(Owner) string, mismatch func(o Owner, origin string) string) string {
	out, err := g.Git(g.RepoRoot(folder), "remote", "get-url", "--push", "--all", "origin")
	urls := slices.DeleteFunc(strings.Split(out, "\n"), func(s string) bool { return strings.TrimSpace(s) == "" })
	for _, o := range owners {
		if o.Remote == "" {
			if detail := unset(o); detail != "" {
				return detail
			}
		}
		if err != nil || len(urls) == 0 {
			return mismatch(o, "")
		}
		for _, u := range urls {
			if !products.SameRemote(o.Remote, strings.TrimSpace(u)) {
				return mismatch(o, strings.TrimSpace(u))
			}
		}
	}
	return ""
}
