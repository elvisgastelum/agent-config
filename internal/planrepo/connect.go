package planrepo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/products"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// The commands that start the use of a plan repo, as messages name them.
const (
	CreateCommand  = "agi run plan repo create"
	ConnectCommand = "agi run plan repo connect"
)

// sinceAgi is the first release that can read all that this one writes into a plan repo: 0.37 could use one, but it
// cannot read a plan with readable ids.
const sinceAgi = "0.38.0"

// createTries is how often Create starts again because somebody else pushed first.
const createTries = 3

// How often, and how far apart, Create looks whether the remote took the plan branch as its default branch.
const (
	defaultTries = 3
	defaultWait  = 500 * time.Millisecond
)

// NotConnectedError means that a repository names no plan repo, for commands that work only with one.
type NotConnectedError struct{ Root string }

func (e *NotConnectedError) Error() string {
	return fmt.Sprintf("the repository %s is not connected to a plan repo; connect it with `%s <remote> --product <id>`", e.Root, ConnectCommand)
}

// NotEmptyError means that a remote holds something else than a plan repo, so agi does not make one there.
type NotEmptyError struct {
	Key string
	Err error // why agi could not even look at its files, or nil
}

func (e *NotEmptyError) Error() string {
	why := ""
	var tree *TreeError
	if errors.As(e.Err, &tree) {
		why = fmt.Sprintf(" that agi can use (%q %s)", tree.Path, tree.Problem)
	}
	return fmt.Sprintf("%s is not empty and holds no %s%s. agi makes a plan repo only in an empty repository, and changed nothing: make a new one on the git server, without a README, a license or a .gitignore, and name that one",
		e.Key, SettingsFile, why)
}
func (e *NotEmptyError) Unwrap() error { return e.Err }

// NoPlanRepoError means that the remote that a repository is to be connected to holds no plan repo.
type NoPlanRepoError struct {
	Key, Remote string
	Empty       bool
}

func (e *NoPlanRepoError) Error() string {
	if e.Empty {
		return fmt.Sprintf("%s is empty, so there is no plan repo to connect to yet; make it with `%s %s --product <id>`", e.Key, CreateCommand, e.Remote)
	}
	return fmt.Sprintf("%s is no plan repo: it holds no %s. Name the repository in which your team keeps its plans, or make one in an empty repository with `%s`", e.Key, SettingsFile, CreateCommand)
}

// ProductError means that the plan repo does not list a product, or that none was chosen.
type ProductError struct {
	Key, Product string // Product is "" when none was chosen
	Have         []Product
}

func (e *ProductError) Error() string {
	var ids []string
	for _, p := range e.Have {
		ids = append(ids, p.ID)
	}
	add := fmt.Sprintf("Products are listed in its %s: add one in your own clone of the plan repo and push that, since agi does not commit this file", SettingsFile)
	switch {
	case len(ids) == 0:
		return fmt.Sprintf("the plan repo %s has no products yet. %s", e.Key, add)
	case e.Product == "":
		return fmt.Sprintf("choose the product of this repository with --product <id>; the plan repo %s has %s", e.Key, strings.Join(ids, ", "))
	}
	return fmt.Sprintf("the plan repo %s has no product %q; it has %s. %s", e.Key, e.Product, strings.Join(ids, ", "), add)
}

// At returns the managed clone of the plan repo at remote, for a code repo that does not name it yet. It does not
// touch the disk. Everything else gets the clone from Find.
func At(dataDir, remote string) (*Clone, error) {
	if err := products.ValidatePlanRemote(remote); err != nil {
		return nil, fmt.Errorf("the remote of the plan repo %w", err)
	}
	return locate(dataDir, remote, "")
}

// NewSettings returns the content of the settings file of a new plan repo. Its minimum is the oldest agi that
// can read all its plans, or this one while no release can.
func NewSettings(list []Product, hosts map[string]Provider) ([]byte, error) {
	type product struct {
		ID          string `json:"id"`
		Name        string `json:"name,omitempty"`
		URLTemplate string `json:"urlTemplate,omitempty"`
	}
	file := struct {
		Format        int                 `json:"format"`
		MinAgiVersion string              `json:"minAgiVersion"`
		Products      []product           `json:"products"`
		Hosts         map[string]Provider `json:"hosts,omitempty"`
	}{Format: Format, MinAgiVersion: firstMinimum(version.Running()), Products: []product{}, Hosts: hosts}
	for _, p := range list {
		file.Products = append(file.Products, product(p))
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(file); err != nil {
		return nil, err
	}
	_, _, err := parse(buf.Bytes(), version.Running(), version.ReleaseLine())
	return buf.Bytes(), err
}

func firstMinimum(running string) string {
	if met, known := version.MeetsMinimum(running, sinceAgi); known && !met {
		base, _, _ := strings.Cut(running, "+")
		return base
	}
	return sinceAgi
}

// Opened is a plan repo that is ready for use on this machine.
type Opened struct {
	Clone    *Clone
	Settings Settings
	Created  bool     // Create made the plan repo
	Notes    []string // what the user should know, such as a remote that did not answer
}

// PickProduct returns the id of the product that a code repo works on: id when the plan repo lists it, or the only
// one there is when id is "".
func (o Opened) PickProduct(id string) (string, error) {
	have := o.Settings.Products
	if id == "" && len(have) == 1 {
		return have[0].ID, nil
	}
	for _, p := range have {
		if p.ID == id {
			return id, nil
		}
	}
	return "", &ProductError{Key: o.Clone.Key, Product: id, Have: have}
}

// Create makes a plan repo with settings (see NewSettings) in the empty remote of c, and the managed clone. When
// the remote holds a plan repo already it changes nothing there and returns that one. Two people can do it at
// once: the remote takes one first commit, and the other one gets that.
//
// The first commit is made in the staging folder of the clone, so what fails or is cut off leaves no clone that
// holds something else than the remote.
func (c *Clone) Create(ctx context.Context, settings []byte, ask Ask, limit time.Duration) (Opened, error) {
	for try := 1; ; try++ {
		pushed, note := false, ""
		o, err := c.use(ctx, ask, limit, func(ctx context.Context, staged *Clone, r reach, empty bool) error {
			if !empty {
				return staged.loads(&NotEmptyError{Key: c.Key})
			}
			err := staged.first(ctx, r, settings)
			if pushed = err == nil; pushed {
				note = staged.defaultBranchNote(ctx, r)
			}
			return err
		})
		var rejected *RejectedError
		var tree *TreeError
		switch {
		case err == nil:
			if o.Created = pushed; note != "" {
				o.Notes = append(o.Notes, note)
			}
		case pushed:
			err = fmt.Errorf("the plan repo %s is made, but agi could not finish its clone on this machine, which `%s` makes too: %w", c.Key, ConnectCommand, err)
		case errors.As(err, &rejected) && try < createTries:
			continue
		case errors.As(err, &tree) && !tree.Local:
			err = &NotEmptyError{Key: c.Key, Err: err}
		}
		return o, err
	}
}

// Open makes the managed clone of a plan repo that somebody made, or brings the one that is there up to date. A
// remote that is no plan repo leaves no clone behind.
func (c *Clone) Open(ctx context.Context, ask Ask, limit time.Duration) (Opened, error) {
	return c.use(ctx, ask, limit, func(_ context.Context, staged *Clone, _ reach, empty bool) error {
		return staged.loads(&NoPlanRepoError{Key: c.Key, Remote: c.Remote, Empty: empty})
	})
}

// use makes sure that a person confirmed the remote and that the clone is there, and loads the settings. A new
// clone has to pass accept.
func (c *Clone) use(ctx context.Context, ask Ask, limit time.Duration, accept accept) (Opened, error) {
	o := Opened{Clone: c}
	there, err := c.exists()
	if err != nil {
		return o, err
	}
	if there {
		if err := c.Confirm(ctx, ask); err != nil {
			return o, err
		}
		// As before any command. The clone also works when this fails.
		s := c.NewSync(true, limit)
		err := s.Before(ctx)
		o.Notes = s.Notes()
		if ctx.Err() != nil {
			return o, ctx.Err()
		}
		if err != nil {
			o.Notes = append(o.Notes, err.Error())
		}
	} else if err := c.make(ctx, ask, accept); err != nil {
		return o, err
	}
	_, leave, err := c.Enter(ctx)
	if errors.Is(err, fs.ErrNotExist) {
		return o, fmt.Errorf("agi's clone of %s holds no %s. When the remote is a plan repo, move the folder %s away and run the command again: the folder still holds what was not pushed",
			c.Key, SettingsFile, c.Home)
	}
	if err != nil {
		return o, err
	}
	defer leave()
	var notice string
	if o.Settings, notice, err = Load(c.Root); notice != "" {
		o.Notes = append(o.Notes, notice)
	}
	return o, err
}

// loads fails with none when the clone holds no settings file, and otherwise when this agi may not use it. It is
// for a clone in the making, whose folder no message should name.
func (c *Clone) loads(none error) error {
	data, err := readSettings(filepath.Join(c.Root, SettingsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return none
	}
	if err == nil {
		_, _, err = parse(data, version.Running(), version.ReleaseLine())
	}
	if err != nil {
		return fmt.Errorf("the %s of the plan repo %s: %w", SettingsFile, c.Key, err)
	}
	return nil
}

// defaultBranchNote says what to do when the plan branch, which was just pushed, is not the default branch of the
// remote, in which other machines look for it. The big git servers take the first branch that is pushed, some a
// moment later. A plain bare repository keeps the name it was made with, often master.
func (c *Clone) defaultBranchNote(ctx context.Context, r reach) string {
	for try := 1; ; try++ {
		branch, err := c.remoteBranch(ctx, r)
		if branch == firstBranch || exitCode(err) != 0 || ctx.Err() != nil {
			return "" // or the server does not answer now, and then nobody can tell
		}
		if try == defaultTries {
			return fmt.Sprintf("the default branch of %s is not %s, the branch that agi pushed, so nobody else can connect to it yet: set it on the git server (in a plain bare repository there: git symbolic-ref HEAD refs/heads/%s)",
				c.Key, firstBranch, firstBranch)
		}
		select {
		case <-ctx.Done():
		case <-time.After(defaultWait):
		}
	}
}

// first makes the first commit of the plan repo, with the settings file alone, and pushes it. It fails with a
// *RejectedError when somebody else was faster. c is a clone in the making, so no other agi sees it, and the
// push may run under its lock.
func (c *Clone) first(ctx context.Context, r reach, settings []byte) error {
	// Before anything is made: tags and other refs are content too.
	refs, err := c.run(ctx, r, "ls-remote", "origin")
	switch {
	case err != nil:
		return err
	case strings.Contains(refs, "\trefs/heads/"):
		return &RejectedError{Key: c.Key, Err: errors.New("somebody pushed to it in the meantime")}
	case strings.TrimSpace(refs) != "":
		return &NotEmptyError{Key: c.Key}
	}
	if err := c.runBeforeCommit(ctx, []CommitFile{{Path: SettingsFile, Data: settings}}); err != nil {
		return err
	}
	if err := writeWhole(filepath.Join(c.Root, SettingsFile), settings); err != nil {
		return err
	}
	if _, err := c.run(ctx, local, "add", "--", SettingsFile); err != nil {
		return err
	}
	tree, err := c.run(ctx, local, "write-tree")
	if err != nil {
		return err
	}
	commit, err := c.commitTree(ctx, strings.TrimSpace(tree), "agi: create the plan repo")
	if err != nil {
		return err
	}
	if err := c.checkOwnTree(ctx, commit); err != nil {
		return err
	}
	if _, err := c.run(ctx, local, "update-ref", "refs/heads/"+firstBranch, commit); err != nil {
		return err
	}
	return c.push(ctx, r, firstBranch, commit)
}
