package planrepo

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// The limits of a commit of a plan repo. A few small git objects can stand for any number of files, so
// what a checkout would write is bounded before it starts.
const (
	maxFileSize  = 10 << 20
	maxTreeSize  = 1 << 30
	maxTreeNames = 100_000
	maxPathLen   = 400
	maxPartLen   = 255
)

// TreeError refuses a commit of a plan repo because of one path in it.
type TreeError struct{ Key, Commit, Path, Problem string }

func (e *TreeError) Error() string {
	return fmt.Sprintf("plan repo %s: agi does not use commit %.12s, because %q %s. Nothing on this machine was changed. Somebody who can push to the plan repo must remove or rename that path there; then run the command again",
		e.Key, e.Commit, e.Path, e.Problem)
}

// checkTree refuses commit unless every path in it can be checked out safely, and as the same files, on
// Linux, macOS and Windows. It reads git's list of the commit and writes no file. commit is an object id
// or a full ref name.
func (c *Clone) checkTree(ctx context.Context, commit string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // ends git when a problem stops the reading
	cmd, err := c.command(ctx, local, "ls-tree", "-r", "-t", "-l", "-z", "--full-tree", commit)
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	refuse := func(path, problem string) error {
		cancel()
		_ = cmd.Wait()
		return &TreeError{Key: c.Key, Commit: commit, Path: path, Problem: problem}
	}
	tree := newTreeCheck()
	lines := bufio.NewScanner(out)
	lines.Buffer(nil, 64<<10)
	lines.Split(splitNUL)
	for lines.Scan() {
		meta, path, _ := strings.Cut(lines.Text(), "\t")
		if problem := tree.add(strings.Fields(meta), path); problem != "" {
			return refuse(path, problem)
		}
	}
	if err := lines.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return refuse(tree.last, "is followed by a path that is too long")
		}
		cancel()
		_ = cmd.Wait()
		return err
	}
	if err := cmd.Wait(); err != nil {
		return gitError("ls-tree", err, stderr.Bytes())
	}
	return nil
}

func splitNUL(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if i := bytes.IndexByte(data, 0); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return 0, nil, errors.New("git ended in the middle of a path")
	}
	return 0, nil, nil
}

// treeCheck checks the entries of one commit, in the order of git ls-tree -r -t: a folder comes before
// what is in it.
type treeCheck struct {
	seen map[string]string // folded path to path
	size int64
	last string
	fold cases.Caser
}

func newTreeCheck() *treeCheck {
	return &treeCheck{seen: map[string]string{}, fold: cases.Fold()}
}

// add returns what is wrong with the entry, "" when nothing is. meta is mode, type, object and size.
func (t *treeCheck) add(meta []string, path string) string {
	if len(meta) != 4 {
		return "is an entry that agi cannot read"
	}
	switch meta[0] {
	case "040000", "100644", "100755":
	case "120000":
		return "is a symbolic link"
	case "160000":
		return "is a submodule"
	default:
		return "has the unknown file mode " + meta[0]
	}
	if meta[0] != "040000" {
		size, err := strconv.ParseInt(meta[3], 10, 64)
		if err != nil || size < 0 {
			return "has no size"
		}
		if size > maxFileSize {
			return fmt.Sprintf("is larger than %d MiB", maxFileSize>>20)
		}
		if t.size += size; t.size > maxTreeSize {
			return fmt.Sprintf("takes all files together over %d MiB", maxTreeSize>>20)
		}
	}
	if len(path) > maxPathLen {
		return fmt.Sprintf("is longer than %d bytes", maxPathLen)
	}
	if problem := nameProblem(path[strings.LastIndexByte(path, '/')+1:]); problem != "" {
		return problem
	}
	// A disk may ignore case and the form in which an accent is written.
	key := norm.NFD.String(t.fold.String(norm.NFD.String(path)))
	// Each folder above was an entry, and checked, before. Else one name holds a slash, such as "../x".
	if i := strings.LastIndexByte(key, '/'); i >= 0 {
		if _, listed := t.seen[key[:i]]; !listed {
			return "is in a folder that the commit does not have"
		}
	}
	if other, taken := t.seen[key]; taken {
		return fmt.Sprintf("has the same name as %q on a disk that ignores case", other)
	}
	if len(t.seen) >= maxTreeNames {
		return fmt.Sprintf("takes the number of files and folders over %d", maxTreeNames)
	}
	t.seen[key], t.last = path, path
	return ""
}

var (
	// deviceName matches what Windows opens as a device, whatever the extension.
	deviceName = regexp.MustCompile(`(?i)^(?:con|prn|aux|nul|conin\$|conout\$|clock\$|com[0-9¹²³]|lpt[0-9¹²³]) *(?:\.|$)`)
	// shortGitName matches the short name that Windows can give a folder called .git.
	shortGitName = regexp.MustCompile(`(?i)^git~[0-9]+$`)
)

// nameProblem returns why no file or folder of a plan repo may have this name, "" when it may.
func nameProblem(name string) string {
	switch {
	case name == "":
		return "has an empty name"
	case name == "." || name == "..":
		return "leaves its folder"
	case !utf8.ValidString(name):
		return "is not UTF-8 text"
	case len(name) > maxPartLen:
		return fmt.Sprintf("has a name longer than %d bytes", maxPartLen)
	// macOS leaves some invisible characters out when it compares names, so they could hide a .git.
	case strings.ContainsFunc(name, func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }):
		return "has an invisible character in its name"
	case strings.ContainsAny(name, `<>:"\|?*`):
		return `has one of the characters < > : " \ | ? * in its name, which Windows does not allow`
	case strings.HasSuffix(name, ".") || strings.HasSuffix(name, " "):
		return "ends with a dot or a space, which Windows drops"
	case strings.EqualFold(name, ".git") || shortGitName.MatchString(name):
		return "can name the .git folder"
	case deviceName.MatchString(name):
		return "is the name of a device on Windows"
	}
	return ""
}

// checkFiles refuses a clone that holds anything but plain files and folders. checkTree already did
// that for what came from the remote; this covers what was put there on this machine since. It looks
// at names and types only, so it is quick enough for every Enter.
func (c *Clone) checkFiles() error {
	return filepath.WalkDir(c.Root, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // an editor's temporary file
		}
		if err != nil {
			return err
		}
		if strings.EqualFold(d.Name(), ".git") {
			if filepath.Dir(path) == c.Root {
				return skipDir(d)
			}
			return fmt.Errorf("plan repo %s: %s is a git repository inside the clone; move it away", c.Key, filepath.Dir(path))
		}
		if d.IsDir() || d.Type().IsRegular() {
			return nil
		}
		return fmt.Errorf("plan repo %s: %s is a link or another special file, which a plan repo may not hold; remove it", c.Key, path)
	})
}

func skipDir(d fs.DirEntry) error {
	if d.IsDir() {
		return fs.SkipDir
	}
	return nil // Check refuses a .git that is no folder
}
