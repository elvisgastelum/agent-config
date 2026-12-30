package planrepo

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/term"

	"github.com/elvisgastelum/agent-config/internal/products"
)

// Everybody who can push to a plan repo, or to a code repo that names one, writes data that agi and git
// read on this machine. The rules of the managed clone are in this file (which remote, which git
// config), in tree.go (which files) and in clone.go (how git runs).

// remoteFile is the file in Clone.Home with the remotes that a person confirmed on this machine.
const remoteFile = "confirmed.json"

// maxSmallFile bounds the files of agi and git that are read whole.
const maxSmallFile = 1 << 20

// Ask shows a person a question and reports whether they agreed.
type Ask func(question string) (bool, error)

// UnconfirmedError means that nobody has agreed yet to use a remote on this machine.
type UnconfirmedError struct {
	Remote   string
	Declined bool   // a person was asked and said no
	Command  string // what asks the person, ConnectCommand when it is ""
}

func (e *UnconfirmedError) Error() string {
	if e.Declined {
		return fmt.Sprintf("the plan repo %s was not confirmed, so agi does not use it", e.Remote)
	}
	return fmt.Sprintf("nobody has confirmed the plan repo %s on this machine yet, and agi contacts no other. Only a person can do it: open a terminal yourself, outside any agent session, and run `%s` there", e.Remote, cmp.Or(e.Command, ConnectCommand))
}

// agentVars are set in the shells of agent runtimes.
var agentVars = []string{"T3CODE_THREAD_ID", "CLAUDECODE", "CLAUDE_CODE_SESSION_ID", "CODEX_THREAD_ID", "OPENCODE", "PI_CODING_AGENT"}

// AskInTerminal returns the Ask for a person at a terminal. It is nil, so that Confirm fails with the
// next step, when in or out is no terminal or environ is that of an agent's shell: some runtimes give
// their commands a terminal, and an agent must not answer.
func AskInTerminal(in, out *os.File, environ []string) Ask {
	if inAgentShell(environ) || !term.IsTerminal(int(in.Fd())) || !term.IsTerminal(int(out.Fd())) {
		return nil
	}
	return askOn(in, out)
}

func inAgentShell(environ []string) bool {
	return slices.ContainsFunc(environ, func(kv string) bool {
		name, value, _ := strings.Cut(kv, "=")
		return value != "" && slices.Contains(agentVars, name)
	})
}

func askOn(in io.Reader, out io.Writer) Ask {
	return func(question string) (bool, error) {
		if _, err := fmt.Fprintf(out, "%s [y/N] ", question); err != nil {
			return false, err
		}
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return false, err
		}
		answer := strings.ToLower(strings.TrimSpace(line))
		return answer == "y" || answer == "yes", nil
	}
}

// Confirm makes sure that a person agreed, once on this machine, to use the remote of the plan repo:
// the one the clone has, or the one the code repo names when there is no clone. Without a record it
// asks; a nil ask fails with an *UnconfirmedError that says what to do.
func (c *Clone) Confirm(ctx context.Context, ask Ask) error {
	remote := c.Remote
	var none *NoCloneError
	if err := c.Check(); err == nil {
		origin, err := c.origin()
		if err != nil {
			return err
		}
		remote = origin.url
	} else if !errors.As(err, &none) {
		return err
	}
	if err := c.checkRemote(remote); err != nil {
		return err
	}
	if ok, err := c.confirmed(remote); err != nil || ok {
		return err
	}
	if ask == nil {
		return &UnconfirmedError{Remote: remote}
	}
	yes, err := ask(fmt.Sprintf("This machine has not used the plan repo %s yet.\n"+
		"agi will fetch from it and push to it with your git credentials, and everyone who can push there\n"+
		"writes plans that you and your agents read. Use it on this machine?", remote))
	if err != nil {
		return err
	}
	if !yes {
		return &UnconfirmedError{Remote: remote, Declined: true}
	}
	if err := c.Prepare(); err != nil {
		return err
	}
	// The lock is not held while a person thinks.
	_, unlock, err := c.Lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return c.record(remote)
}

type confirmations struct {
	Remotes []string `json:"remotes"`
}

// endpoint is what a person confirms: products.RemoteKey, and the port when it is not the usual one,
// since another service may listen there. The https and the ssh URL of one repo are one endpoint: they
// name one host, and git and ssh check that it is that host.
func endpoint(remote string) string {
	key, _ := products.RemoteKey(remote)
	scheme, rest, ok := strings.Cut(remote, "://")
	if !ok {
		return key
	}
	authority, _, _ := strings.Cut(rest, "/")
	_, port, ok := strings.Cut(authority[strings.LastIndexByte(authority, '@')+1:], ":")
	if !ok || scheme == "https" && port == "443" || scheme == "ssh" && port == "22" {
		return key
	}
	host, path, _ := strings.Cut(key, "/")
	return host + ":" + port + "/" + path
}

func (c *Clone) confirmations() (confirmations, error) {
	var list confirmations
	file := filepath.Join(c.Home, remoteFile)
	data, err := readSmall(file)
	if errors.Is(err, fs.ErrNotExist) {
		return list, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &list)
	}
	if err != nil {
		return confirmations{}, fmt.Errorf("the remotes confirmed on this machine cannot be read; delete %s to confirm again: %w", file, reason(err))
	}
	return list, nil
}

func (c *Clone) confirmed(remote string) (bool, error) {
	if err := realDir(c.Home); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	list, err := c.confirmations()
	return slices.Contains(list.Remotes, endpoint(remote)), err
}

// record adds remote to the confirmed ones. The caller holds the lock.
func (c *Clone) record(remote string) error {
	list, err := c.confirmations()
	if err != nil {
		return err
	}
	if slices.Contains(list.Remotes, endpoint(remote)) {
		return nil
	}
	list.Remotes = append(list.Remotes, endpoint(remote))
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	file := filepath.Join(c.Home, remoteFile)
	return writeWhole(file, append(data, '\n'))
}

// writeWhole replaces file in one step.
func writeWhole(file string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(file), "."+filepath.Base(file)+"-*") // mode 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// readSmall reads a plain file of a sane size.
func readSmall(file string) ([]byte, error) {
	st, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > maxSmallFile {
		return nil, errors.New("must be a regular file of a sane size")
	}
	return os.ReadFile(file)
}

// checkRemote refuses a remote that is not an https or ssh URL of this plan repo.
func (c *Clone) checkRemote(remote string) error {
	if err := products.ValidatePlanRemote(remote); err != nil {
		return fmt.Errorf("plan repo %s: the remote %w", c.Key, err)
	}
	if key, _ := products.RemoteKey(remote); key != c.Key {
		return fmt.Errorf("plan repo %s: the clone has the remote of another repository, %s", c.Key, key)
	}
	if strings.ContainsAny(remote, `";`) {
		return fmt.Errorf(`plan repo %s: agi does not support a remote with the characters " or ;`, c.Key)
	}
	return nil
}

// origin is what the config of the clone says about the plan repo.
type origin struct {
	url    string
	branch string // the plan branch
}

// The shape of the lines that git itself writes: one header or one key a line, no quoting, no comment.
var (
	configSection = regexp.MustCompile(`^\[(core|user|remote "origin"|branch "([^"\\]+)")\]$`)
	configKey     = regexp.MustCompile(`^\s+([A-Za-z]+) = ([^"\\;#]*)$`)
	branchName    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./-]*$`)
	switchValue   = regexp.MustCompile(`^(?:true|false)$`)
)

const originFetch = "+refs/heads/*:refs/remotes/origin/*"

// validBranch reports whether a name that the remote chose may name the plan branch: a plain name that
// git accepts for a branch.
func validBranch(name string) bool {
	return len(name) <= maxPartLen && branchName.MatchString(name) && !strings.Contains(name, "..") && !strings.Contains(name, "//") &&
		!strings.Contains(name, "/.") && !strings.HasSuffix(name, "/") && !strings.HasSuffix(name, ".") &&
		!slices.ContainsFunc(strings.Split(name, "/"), func(p string) bool { return strings.HasSuffix(p, ".lock") })
}

// origin reads .git/config of the clone. A repository's own config can start programs (sshCommand,
// fsmonitor, filters, credential helpers, ...), include other files and send git to another host, so
// it may hold only the keys below, in the plain form in which git writes them. Reading it here
// instead of asking git needs no process and leaves nothing for two parsers to read differently.
func (c *Clone) origin() (origin, error) {
	file := filepath.Join(c.Root, ".git", "config")
	data, err := readSmall(file)
	if err != nil {
		return origin{}, fmt.Errorf("plan repo %s: %s: %w", c.Key, file, reason(err))
	}
	var o origin
	var section, branch string
	seen := map[string]bool{}
	for i, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		// The line is not repeated: it may hold a token.
		bad := fmt.Errorf("plan repo %s: line %d of %s is not one that agi writes, and git could run a program or leave the plan repo because of it; remove it", c.Key, i+1, file)
		if m := configSection.FindStringSubmatch(line); m != nil {
			section, branch = m[1], m[2]
			if branch != "" && !validBranch(branch) {
				return origin{}, bad
			}
			continue
		}
		m := configKey.FindStringSubmatch(line)
		if m == nil {
			return origin{}, bad
		}
		key, value := strings.ToLower(m[1]), m[2]
		id := section + "." + key
		if seen[id] {
			return origin{}, bad
		}
		seen[id] = true
		ok := false
		switch {
		case section == "core":
			switch key {
			case "repositoryformatversion":
				ok = value == "0"
			case "bare":
				ok = value == "false"
			case "filemode", "logallrefupdates", "ignorecase", "precomposeunicode", "symlinks", "longpaths":
				ok = switchValue.MatchString(value)
			}
		case section == "user":
			ok = key == "name" || key == "email"
		case section == `remote "origin"` && key == "url":
			if err := c.checkRemote(value); err != nil {
				return origin{}, err
			}
			o.url, ok = value, true
		case section == `remote "origin"`:
			ok = key == "fetch" && value == originFetch
		case branch != "" && key == "remote":
			ok = value == "origin"
		case branch != "" && key == "merge":
			if o.branch != "" {
				return origin{}, fmt.Errorf("plan repo %s: %s has a remote branch for %s and for %s; agi uses one plan branch, so remove the other", c.Key, file, o.branch, branch)
			}
			o.branch, ok = branch, value == "refs/heads/"+branch
		}
		if !ok {
			return origin{}, bad
		}
	}
	if o.url == "" || o.branch == "" {
		return origin{}, fmt.Errorf("plan repo %s: %s names no remote or no plan branch", c.Key, file)
	}
	return o, nil
}

// elsewhere are the files with which a git folder takes its config or its objects from another folder.
var elsewhere = []string{"commondir", "objects/info/alternates", "objects/info/http-alternates"}

// checkGitDir refuses a git folder that points out of the clone or whose config agi did not write.
func (c *Clone) checkGitDir() error {
	for _, name := range elsewhere {
		file := filepath.Join(c.Root, ".git", filepath.FromSlash(name))
		if _, err := os.Lstat(file); err == nil {
			return fmt.Errorf("plan repo %s: %s takes git out of the clone; remove it", c.Key, file)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	_, err := c.origin()
	return err
}
