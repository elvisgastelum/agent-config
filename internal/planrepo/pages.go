package planrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// PRDsDir is the folder with the PRDs of the plan repo, in one folder per product.
const PRDsDir = "prds"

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
	file := c.file(name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	there, err := os.ReadDir(filepath.Dir(file))
	if err != nil {
		return err
	}
	for _, e := range there {
		if strings.EqualFold(e.Name(), path.Base(name)) { // Windows and macOS keep only one of the two
			return &PageExistsError{path.Join(path.Dir(name), e.Name())}
		}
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

// ReplacePage gives a page another text in one step.
func (c *Clone) ReplacePage(name string, text []byte) error {
	if kindOf(name) != pageFile {
		return fmt.Errorf("%q is not a page of the plan repo", name)
	}
	return writeWhole(c.file(name), text)
}

// FilesNaming returns the files of the plan repo that hold word, in any letter case, as slash paths.
func (c *Clone) FilesNaming(ctx context.Context, word string) ([]string, error) {
	out, err := c.Git(ctx, "grep", "-l", "-z", "-i", "-w", "-F", "-e", word, "--", PlansDir, PRDsDir, "sprints")
	if exitCode(err) == 1 {
		return nil, nil // none
	}
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 }), nil
}
