package planrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// PRDsDir is the folder with the PRDs of the plan repo, in one folder per product.
const PRDsDir = "prds"

// SprintsDir is the folder with the sprint pages and the roadmap of the plan repo.
const SprintsDir = "sprints"

// The sync shares only pages that git knows, so agi makes and removes them here. Each function takes the slash path
// of a page in the plan repo and is called between Enter and leave; the sync after the command commits the change.

// PageExistsError means that there is a page of that name already, perhaps in other letter case.
type PageExistsError struct{ Name string }

func (e *PageExistsError) Error() string {
	return fmt.Sprintf("the plan repo has %s already; choose another name", e.Name)
}

// AddPage makes a new page and tells git about it.
func (c *Clone) AddPage(ctx context.Context, name string, text []byte) error {
	if kindOf(name) != pageFile {
		return fmt.Errorf("%q cannot be the name of a page", name)
	}
	if err := c.CheckWrite(c.Root, map[string][]byte{name: text}, nil); err != nil {
		return err
	}
	// Windows and macOS keep only one of two names that differ in case, so agi pushes no such pair.
	parts, in := strings.Split(name, "/"), ""
	for i, part := range parts {
		there, err := os.ReadDir(c.file(in))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for _, e := range there {
			switch other := path.Join(in, e.Name()); {
			case !strings.EqualFold(e.Name(), part):
			case i == len(parts)-1:
				return &PageExistsError{other}
			case e.Name() != part:
				return fmt.Errorf("the plan repo has the folder %s, which differs from %s only in case. Somebody must rename it in a clone of their own first", other, path.Join(in, part))
			}
		}
		in = path.Join(in, part)
	}
	file := c.file(name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := writeWhole(file, text); err != nil {
		return err
	}
	if _, err := c.Git(ctx, "add", "--force", "--", name); err != nil { // an ignore file of the person has no say here
		return errors.Join(err, c.removeFile(name))
	}
	return nil
}

// RemovePage deletes a page for everyone. It returns the commit that still has the text, and fails when none has it
// as it is now.
func (c *Clone) RemovePage(ctx context.Context, name string) (commit string, err error) {
	if kindOf(name) != pageFile {
		return "", fmt.Errorf("%q is not a page of the plan repo", name)
	}
	data, there, err := c.readFile(name)
	if err != nil {
		return "", err
	}
	if !there {
		return "", fmt.Errorf("the plan repo has no page %s", name)
	}
	head, err := c.Git(ctx, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	head = strings.TrimSpace(head)
	ids, err := c.blobIDs(ctx, head, []string{name})
	if err != nil {
		return "", err
	}
	if ids[name] != blobID(data) {
		return "", fmt.Errorf("%s has text that agi could not commit yet, and removing the page would lose it. Settle what the warnings of agi say about it, then run this again", c.file(name))
	}
	return head, c.removeFile(name)
}

// ErrPageChanged means that somebody saved a page while agi worked on it.
var ErrPageChanged = errors.New("the page changed in the meantime")

// ReplacePage gives a page whose text is was another text in one step. It fails with ErrPageChanged, and changes
// nothing, when the page has another text by now.
func (c *Clone) ReplacePage(name string, was, text []byte) error {
	if kindOf(name) != pageFile {
		return fmt.Errorf("%q is not a page of the plan repo", name)
	}
	file := c.file(name)
	tmp, err := os.CreateTemp(filepath.Dir(file), "."+filepath.Base(file)+"-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(text)
	err = errors.Join(err, tmp.Close())
	if err == nil {
		err = at("replace page", name)
	}
	if err == nil { // as late as possible, for an editor
		var now []byte
		if now, _, err = c.readFile(name); err == nil && !bytes.Equal(now, was) {
			err = ErrPageChanged
		}
	}
	if err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// PRDsAt returns the text of every file in prds/ of a commit by its name.
func (c *Clone) PRDsAt(ctx context.Context, commit string) (map[string][]byte, error) {
	texts := map[string][]byte{}
	if commit == "" {
		return texts, nil
	}
	out, err := c.Git(ctx, "ls-tree", "-r", "-z", commit, "--", PRDsDir+"/")
	if err != nil {
		return nil, err
	}
	var names, ids []string
	for _, line := range strings.Split(out, "\x00") {
		meta, name, ok := strings.Cut(line, "\t") // "<mode> blob <id>"
		if fields := strings.Fields(meta); ok && len(fields) == 3 {
			names, ids = append(names, name), append(ids, fields[2])
		}
	}
	err = c.blobs(ctx, ids, func(i int, data []byte) error {
		texts[names[i]] = bytes.Clone(data)
		return nil
	})
	return texts, err
}

// FilesNaming returns the files of the plan repo that hold word, in any letter case, as slash paths.
func (c *Clone) FilesNaming(ctx context.Context, word string) ([]string, error) {
	out, err := c.Git(ctx, "grep", "-l", "-z", "-i", "-w", "-F", "-e", word, "--", PlansDir, PRDsDir, SprintsDir)
	if exitCode(err) == 1 {
		return nil, nil // none
	}
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 }), nil
}
