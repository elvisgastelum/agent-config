// Package oldpages copies the PRDs, the sprint pages and the products of the old products.json into a plan repo. It
// changes nothing in the folders that they come from.
package oldpages

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/elvisgastelum/agent-config/internal/gitsafe"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/prd"
	"github.com/elvisgastelum/agent-config/internal/products"
	"github.com/elvisgastelum/agent-config/internal/provider"
)

// Options says what Move copies.
type Options struct {
	Products []string // the PRDs and settings of these products only, and no sprint pages; nil for everything
	DryRun   bool     // look at everything and write nothing
}

// State is what a move did with a page, or would do in a dry run.
type State int

const (
	Copied  State = iota
	There         // the plan repo has it, and maybe later work: see Page.Later
	LeftOut       // see Page.Why; nothing is wrong
	Failed        // see Page.Why
)

// Page is a PRD, a sprint page or the roadmap.
type Page struct {
	Name  string // its slash path in the plan repo
	From  string // the file that it comes from
	State State
	Later bool // There: somebody changed it in the plan repo since
	Why   error

	id   string
	text []byte
}

// Product is what the move did with the settings of a product.
type Product struct {
	ID string
	planrepo.AddedProduct
}

// Source is a folder that pages come from.
type Source struct {
	What  string // such as "PRDs of web"
	Dir   string
	Git   string   // what the folder has checked out, "" when it is no git checkout
	Extra []string // files that are no pages, so they are not copied
	Err   error    // the folder cannot be read
}

// Report is what a move did.
type Report struct {
	File     string // the old products.json
	Products []Product
	Dropped  []string // settings that a plan repo does not have
	Sources  []Source
	Pages    []Page
}

// ProductError is a product of Options that products.json does not have.
type ProductError struct{ ID, File string }

func (e *ProductError) Error() string { return fmt.Sprintf("%s has no product %q", e.File, e.ID) }

// Any reports whether the old products.json of this machine lists something to move.
func Any() bool {
	file, err := products.DefaultPath()
	if err != nil {
		return false
	}
	f, err := products.Load(file)
	return err == nil && (len(f.Products) > 0 || f.Company != nil)
}

// Move copies the products of products.json with their PRDs, and the sprint pages, into the plan repo. The next sync
// shares them. It takes the files as they are in the folders. What the plan repo has is never written over, a PRD id
// that two pages have is reported and never changed, and when one page holds a secret nothing is copied at all. The
// report is complete also with an error, unless it is nil; Products is empty when the settings could not be written.
func Move(ctx context.Context, repo *planrepo.Clone, o Options) (*Report, error) {
	file, err := products.DefaultPath()
	if err != nil {
		return nil, err
	}
	old, err := products.Load(file)
	if err != nil {
		return nil, err
	}
	r := &Report{File: file}
	for _, id := range o.Products {
		if !slices.ContainsFunc(old.Products, func(p products.Product) bool { return p.ID == id }) {
			return nil, &ProductError{ID: id, File: file}
		}
	}
	var add []planrepo.Product
	for _, p := range old.Products {
		if o.Products != nil && !slices.Contains(o.Products, p.ID) {
			continue
		}
		r.Products = append(r.Products, Product{ID: p.ID})
		add = append(add, planrepo.Product{ID: p.ID, Name: p.Name, URLTemplate: p.URLTemplate})
		if p.SaaSDefault != "" {
			r.Dropped = append(r.Dropped, "saas_default of "+p.ID)
		}
		if err := r.read(ctx, "PRDs of "+p.ID, p.PRDPath, path.Join(planrepo.PRDsDir, p.ID), isPRD); err != nil {
			return nil, err
		}
	}
	if c := old.Company; c != nil && o.Products == nil {
		if c.URLTemplate != "" {
			r.Dropped = append(r.Dropped, "url_template of company")
		}
		if err := r.read(ctx, "sprint pages", c.Path, planrepo.SprintsDir, isSprintPage); err != nil {
			return nil, err
		}
	}
	if len(r.Products) == 0 && len(r.Sources) == 0 {
		return r, nil
	}

	ctx, leave, err := repo.Enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	settings, err := repo.SettingsToChange(ctx)
	if err != nil {
		return nil, err
	}
	changed, did, err := planrepo.AddProducts(settings, add)
	if err != nil {
		return nil, fmt.Errorf("%s of the plan repo: %w", planrepo.SettingsFile, err)
	}
	for i, d := range did {
		r.Products[i].AddedProduct = d
		if d.Err != nil {
			for j := range r.Pages {
				if p := &r.Pages[j]; strings.HasPrefix(p.Name, path.Join(planrepo.PRDsDir, r.Products[i].ID)+"/") && p.State == Copied {
					p.fail(errors.New("its product cannot be in the plan repo"))
				}
			}
		}
	}
	known, err := r.compare(ctx, repo)
	if err != nil {
		return nil, err
	}
	if err := r.sameIDs(repo.Root); err != nil {
		return nil, err
	}

	copies := r.copies()
	folders := make([]planrepo.Moved, 0, len(copies))
	var fresh []*Page
	var unadded []string
	for _, p := range copies {
		if known[p.Name] {
			unadded = append(unadded, p.Name)
			continue
		}
		fresh, folders = append(fresh, p), append(folders, planrepo.MovedPage(p.Name, p.text))
	}
	why, err := repo.CheckMove(folders)
	if err != nil {
		return nil, err
	}
	for i := len(why) - 1; i >= 0; i-- {
		if why[i] != nil {
			fresh[i].fail(why[i])
			fresh, folders = slices.Delete(fresh, i, i+1), slices.Delete(folders, i, i+1)
		}
	}
	if err := r.secrets(repo, settings, changed); err != nil {
		if !errors.As(err, new(*planrepo.SecretError)) {
			r = nil
		}
		return r, err
	}
	if bytes.Equal(settings, changed) {
		changed = nil
	}
	if o.DryRun || changed == nil && len(folders) == 0 && len(unadded) == 0 {
		return r, nil
	}
	done, err := repo.MovePages(ctx, changed, folders, unadded)
	if err != nil {
		for _, p := range fresh[done:] {
			p.fail(errors.New("the move stopped before it"))
		}
		if now, _, _ := repo.PageText(planrepo.SettingsFile); changed != nil && !bytes.Equal(now, changed) {
			r.Products = nil // none of them was added
		}
		err = fmt.Errorf("copy the pages into the clone of the plan repo: %w. Run the command again to copy the rest", err)
	}
	return r, err
}

func (p *Page) fail(why error) { p.State, p.Why = Failed, why }

func (r *Report) copies() (list []*Page) {
	for i := range r.Pages {
		if r.Pages[i].State == Copied {
			list = append(list, &r.Pages[i])
		}
	}
	return list
}

var sprintPage = regexp.MustCompile(`^(?:sprint-.+|roadmap)\.md$`)

func isSprintPage(name string) bool { return sprintPage.MatchString(name) }
func isPRD(name string) bool        { return strings.HasSuffix(name, ".md") }

// read adds the pages directly in the folder dir, which go into the folder to of the plan repo. It fails only when
// ctx has ended.
func (r *Report) read(ctx context.Context, what, dir, to string, isPage func(name string) bool) error {
	src := Source{What: what, Dir: dir}
	defer func() { r.Sources = append(r.Sources, src) }()
	entries, err := os.ReadDir(dir)
	if err != nil {
		src.Err = err
		return nil
	}
	git, err := checkout(ctx, dir)
	if err != nil {
		src.Err = err
		return ctx.Err()
	}
	unsaved := 0
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if !e.Type().IsRegular() || !isPage(name) {
			if e.IsDir() {
				name += "/"
			}
			src.Extra = append(src.Extra, name)
			continue
		}
		key := norm.NFC.String(name) // as git spells it, also on macOS
		p := Page{Name: path.Join(to, key), From: filepath.Join(dir, name)}
		if git.ignored[key] {
			p.State, p.Why = LeftOut, errors.New("git ignores it there, so your team does not have it")
			r.Pages = append(r.Pages, p)
			continue
		}
		if p.text, err = os.ReadFile(p.From); err != nil {
			p.fail(err)
			r.Pages = append(r.Pages, p)
			continue
		}
		if git.crlf[key] {
			p.text = unixLines(p.text) // the team gets the line ends that git has, and not those of this checkout
		}
		if to != planrepo.SprintsDir {
			_, front, bad := prd.ParseFrontmatter(p.text)
			if p.id = prd.ID(p.text); p.id == "" {
				if !front {
					src.Extra = append(src.Extra, name) // such as a README
					continue
				}
				if bad == nil {
					bad = errors.New("no id such as PRD-WEB-001")
				}
				p.fail(fmt.Errorf("its frontmatter has %w", bad))
			}
		}
		if why := planrepo.PageProblem(p.text); why != "" {
			p.fail(errors.New("it " + why))
		}
		if git.changed[key] {
			unsaved++
		}
		r.Pages = append(r.Pages, p)
	}
	src.Git = git.about
	if unsaved > 0 {
		src.Git += fmt.Sprintf(", %d with changes that are not committed", unsaved)
	}
	return nil
}

// state is what git says about a folder. The names are those of files directly in it.
type state struct {
	about                  string // "" when the folder is in no checkout
	ignored, changed, crlf map[string]bool
}

func checkout(ctx context.Context, dir string) (state, error) {
	s := state{ignored: map[string]bool{}, changed: map[string]bool{}, crlf: map[string]bool{}}
	folder, err := gitsafe.Real(dir)
	if err != nil {
		return s, err
	}
	at, err := gitsafe.Folder(dir) // where git runs: on Windows it may be another path to the same folder
	if err != nil {
		return s, err
	}
	if gitsafe.OutsidePlans(folder) != folder {
		return s, errors.New("it is in a .plans folder, where agi runs no git, so agi cannot tell which pages git ignores. Move it out of there, or change its path in products.json")
	}
	// Not from git: of a checkout that is damaged it says that there is none, or answers for one further up.
	root, err := checkoutRoot(folder)
	if err == nil && root == "" {
		root, err = checkoutRoot(at)
	}
	if err != nil || root == "" {
		return s, err
	}
	git := func(args ...string) (string, error) {
		var unread error // git only warns when it cannot read an ignore file
		warned := func(text string) {
			if strings.Contains(text, "unable to access") || strings.Contains(text, "could not open") {
				unread = fmt.Errorf("agi cannot tell which pages git ignores: %s", text)
			}
		}
		out, err := provider.ExecRunner{Warned: warned}.Run(ctx, dir, "git", append([]string{"--no-optional-locks"}, args...)...)
		return string(out), errors.Join(err, unread)
	}
	inside, err := git("rev-parse", "--show-toplevel", "--show-prefix")
	if err != nil {
		return s, err
	}
	top, prefix, _ := strings.Cut(strings.ReplaceAll(inside, "\r\n", "\n"), "\n")
	prefix = strings.TrimSuffix(prefix, "\n")
	if same, err := sameFolder(root, top); err != nil || !same {
		return s, errors.Join(fmt.Errorf("git cannot read the checkout in %s, so agi cannot tell which pages it ignores", root), err)
	}
	out, err := git("status", "--porcelain=v1", "-z", "--branch", "--no-renames", "--untracked-files=all", "--ignored=traditional", "--", ".")
	if err != nil {
		return s, err
	}
	for _, entry := range strings.Split(out, "\x00") {
		if len(entry) < 4 {
			continue
		}
		code, name := entry[:2], entry[3:]
		if code == "##" {
			s.about = "branch " + name
			continue
		}
		if name = strings.TrimPrefix(norm.NFC.String(name), norm.NFC.String(prefix)); code == "!!" {
			s.ignored[name] = true
		} else {
			s.changed[name] = true
		}
	}
	if out, err = git("ls-files", "--eol", "-z", "--", "."); err != nil {
		return s, err
	}
	for _, entry := range strings.Split(out, "\x00") {
		about, name, _ := strings.Cut(entry, "\t")
		if f := strings.Fields(about); len(f) >= 2 && f[0] == "i/lf" && f[1] == "w/crlf" {
			s.crlf[norm.NFC.String(name)] = true
		}
	}
	return s, nil
}

// checkoutRoot is the nearest folder with a .git, from folder upwards, or "".
func checkoutRoot(folder string) (string, error) {
	for {
		_, err := os.Lstat(filepath.Join(folder, ".git"))
		if err == nil {
			return folder, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		up := filepath.Dir(folder)
		if up == folder {
			return "", nil
		}
		folder = up
	}
}

func sameFolder(a, b string) (bool, error) {
	of, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	with, err := os.Stat(b)
	return err == nil && os.SameFile(of, with), err
}

func unixLines(data []byte) []byte { return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")) }

// compare looks at what the plan repo has of the pages. known are pages that are in the clone as they are to be, but
// of which git does not know yet: a move was stopped between the two.
func (r *Report) compare(ctx context.Context, repo *planrepo.Clone) (known map[string]bool, err error) {
	copies := r.copies()
	if len(copies) == 0 {
		return nil, nil
	}
	unknown, err := repo.UnknownPages(ctx)
	if err != nil {
		return nil, err
	}
	known = map[string]bool{}
	var names []string
	others := map[string]*Page{}
	there := map[string]bool{}
	for _, p := range copies {
		text, ok, err := repo.PageText(p.Name)
		switch {
		case err != nil:
			p.fail(err)
		case ok && bytes.Equal(unixLines(text), unixLines(p.text)):
			if known[p.Name] = unknown[p.Name]; !unknown[p.Name] {
				p.State = There
			}
		default:
			names, others[p.Name], there[p.Name] = append(names, p.Name), p, ok
		}
	}
	had, err := repo.PagesHad(ctx, names)
	if err != nil {
		return nil, err
	}
	for name, p := range others {
		was := had[name][planrepo.BlobID(p.text)]
		switch {
		case was && there[name]:
			p.State, p.Later = There, true
		case was:
			p.State, p.Why = LeftOut, errors.New("the plan repo had it, and somebody removed or renamed it there")
		case there[name]:
			p.fail(errors.New("the plan repo has another page with this name, and agi does not write over it"))
		}
	}
	return known, nil
}

// sameIDs fails every page that would bring an id that another page has, in the folders or in the plan repo. The
// next sync would give one of the two another number.
func (r *Report) sameIDs(root string) error {
	have, err := prd.IDsInRepo(root)
	if err != nil {
		return err
	}
	byID := map[string][]*Page{}
	for i := range r.Pages {
		// One that failed for another reason has its id too, and comes in a later move.
		if p := &r.Pages[i]; p.id != "" && (p.State == Copied || p.State == Failed) {
			byID[p.id] = append(byID[p.id], p)
		}
	}
	for id, pages := range byID {
		for _, p := range pages {
			var with []string
			for _, name := range have[id] {
				if name != p.Name {
					with = append(with, name+" of the plan repo")
				}
			}
			for _, q := range pages {
				if q != p {
					with = append(with, q.From)
				}
			}
			if len(with) == 0 {
				continue
			}
			why := fmt.Errorf("its id %s is also the one of %s. Give one of them another id, then move again", id, strings.Join(with, ", "))
			if p.State == Failed {
				why = fmt.Errorf("%w; and %w", p.Why, why)
			}
			p.fail(why)
		}
	}
	return nil
}

// secrets fails the whole move when a page that it would copy, or the new settings, hold a secret.
func (r *Report) secrets(repo *planrepo.Clone, settings, changed []byte) error {
	files := map[string][]byte{planrepo.SettingsFile: changed}
	copies := r.copies()
	for _, p := range copies {
		files[p.Name] = p.text
	}
	err := repo.CheckWrite(repo.Root, files, map[string][]byte{planrepo.SettingsFile: settings})
	var secret *planrepo.SecretError
	if !errors.As(err, &secret) {
		return err
	}
	for _, p := range copies {
		why := errors.New("something else of this move holds what looks like a secret")
		if one := repo.CheckWrite(repo.Root, map[string][]byte{p.Name: p.text}, nil); errors.As(one, new(*planrepo.SecretError)) {
			why = errors.New("it holds what looks like a secret")
		}
		p.fail(why)
	}
	return secret
}
