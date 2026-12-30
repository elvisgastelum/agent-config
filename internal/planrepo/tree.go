package planrepo

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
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
	maxFileSize = 10 << 20
	maxPathLen  = 400
	maxPartLen  = 255
)

// Variables only for tests.
var (
	maxTreeSize  int64 = 1 << 30
	maxTreeNames       = 100_000
)

// TreeError refuses a commit of a plan repo because of one path in it.
type TreeError struct {
	Key, Commit, Path, Problem string
	Local                      bool // the commit was made on this machine and is not pushed
}

func (e *TreeError) Error() string {
	if e.Local {
		return fmt.Sprintf("plan repo %s: agi does not push commit %.12s, because %q %s. Remove or rename that path in the clone on this machine, commit that, and run the command again",
			e.Key, e.Commit, e.Path, e.Problem)
	}
	return fmt.Sprintf("plan repo %s: agi does not use commit %.12s, because %q %s. Nothing on this machine was changed. Somebody who can push to the plan repo must remove or rename that path there; then run the command again",
		e.Key, e.Commit, e.Path, e.Problem)
}

// checkTree refuses commit unless every path in it can be checked out safely, and as the same files, on
// Linux, macOS and Windows. It reads git's list of the commit and writes no file.
func (c *Clone) checkTree(ctx context.Context, commit string) error {
	if c.facts.passed(commit) {
		return nil
	}
	caller := ctx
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
	stop := func(err error) error {
		cancel()
		_ = cmd.Wait()
		return err
	}
	refuse := func(path, problem string) error {
		if len(path) > maxPartLen {
			path = strings.ToValidUTF8(path[:maxPartLen], "") + "..."
		}
		return &TreeError{Key: c.Key, Commit: commit, Path: path, Problem: problem}
	}
	tree := newTreeCheck()
	entries := bufio.NewReaderSize(out, 64<<10)
	for {
		entry, err := entries.ReadSlice(0)
		if err == io.EOF && len(entry) == 0 {
			break
		}
		if caller.Err() != nil {
			return stop(caller.Err())
		}
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			return stop(fmt.Errorf("git ls-tree in the plan repo: %w", err))
		}
		meta, path, _ := strings.Cut(strings.TrimSuffix(string(entry), "\x00"), "\t")
		if problem := tree.add(strings.Fields(meta), path); problem != "" {
			return stop(refuse(path, problem)) // so is a path that does not fit into the buffer
		}
	}
	if err := finished(ctx, cmd.Wait()); err != nil {
		return gitError("ls-tree", err, stderr.Bytes())
	}
	if path, problem, err := c.checkTypes(ctx, tree.files); err != nil {
		return err
	} else if problem != "" {
		return refuse(path, problem)
	}
	c.facts.setPassed(commit)
	return nil
}

// checkTypes returns the first path whose object is no file. git ls-tree takes the type from the mode of the
// entry, but a commit can name a folder as a file, and git finds out in the middle of a checkout.
func (c *Clone) checkTypes(ctx context.Context, files []treeFile) (path, problem string, err error) {
	if len(files) == 0 {
		return "", "", nil
	}
	cmd, err := c.command(ctx, local, "cat-file", "--batch-check=%(objecttype)", "--buffer")
	if err != nil {
		return "", "", err
	}
	var ids, stdout, stderr bytes.Buffer
	for _, f := range files {
		ids.WriteString(f.id + "\n")
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = &ids, &stdout, &stderr
	if err := finished(ctx, cmd.Run()); err != nil {
		return "", "", gitError("cat-file", err, stderr.Bytes())
	}
	types := strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n")
	if len(types) != len(files) {
		return "", "", errors.New("git cat-file in the plan repo: an answer is missing")
	}
	for i, f := range files {
		if types[i] != "blob" {
			return f.path, "is listed as a file and is none", nil
		}
	}
	return "", "", nil
}

// treeCheck checks the entries of one commit, in the order of git ls-tree -r -t: a folder comes before
// what is in it.
type treeCheck struct {
	seen  map[string]string // folded path to path
	last  map[string]string // folder to the last name in it, as git sorts it
	files []treeFile
	size  int64
	fold  cases.Caser
}

type treeFile struct{ id, path string }

func newTreeCheck() *treeCheck {
	return &treeCheck{seen: map[string]string{}, last: map[string]string{}, fold: cases.Fold()}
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
	cut := strings.LastIndexByte(path, '/') + 1
	folder, name := path[:cut], path[cut:]
	if problem := nameProblem(name); problem != "" {
		return problem
	}
	// A disk may ignore case and the form in which an accent is written.
	key := foldPath(t.fold, path)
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
	// git searches a folder by its order, so it would not find every name of an unsorted one.
	if meta[0] == "040000" {
		name += "/"
	}
	if name <= t.last[folder] {
		return "is not in its place in the order of the folder"
	}
	t.seen[key], t.last[folder] = path, name
	if meta[0] != "040000" {
		t.files = append(t.files, treeFile{meta[2], path})
	}
	return ""
}

// foldPath is the same for two paths that can be one file.
func foldPath(fold cases.Caser, path string) string {
	return norm.NFD.String(fold.String(norm.NFD.String(path)))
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
	// git would leave the plans it matches out of a commit, and overwrite them, without a word.
	case strings.EqualFold(name, ".gitignore"):
		return "can hide plans from git, and a plan repo needs no ignored files"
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
