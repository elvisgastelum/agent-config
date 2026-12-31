package planrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"github.com/elvisgastelum/agent-config/internal/gitsafe"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

// This file is the only place that runs git in a managed clone: Make, Fetch and Push reach the remote,
// and Git runs everything that stays on this machine. What they guarantee:
//
//   - The config of the clone holds only what agi wrote (origin in trust.go), each call sets what could
//     start a program or change a file, and no attribute that a commit sets has an effect. So no hook,
//     filter, merge driver, editor, pager or signing program runs. The person's own git config still
//     counts: it holds their credential helper, ssh command and proxy.
//   - git talks https or ssh only, checked after its own URL rewriting, to a remote that a person
//     confirmed on this machine, and follows no redirect.
//   - A fetched commit gets a name (refs/agi/accepted, and refs/remotes/origin/<branch> for people) only after
//     checkTree. Until then nothing of it is in the working tree. agi goes by the first name alone, because a
//     git fetch by hand moves the other one without a check. Commits before it in the history are not checked.

const (
	stagingDir  = "new"               // in Clone.Home: a clone that is not complete yet
	incomingRef = "refs/agi/incoming" // a fetched commit that is not checked yet
	acceptedRef = "refs/agi/accepted" // the newest commit of the remote that Fetch returned or Push sent
	firstBranch = "main"              // the plan branch of a remote without commits
)

// gitWait is how long a git that was asked to stop may take, with the programs it started, until it is killed.
// Tests change it.
var gitWait = 5 * time.Second

// Make makes the managed clone and does nothing when there is one. It asks for the remote first when
// this machine has not confirmed it (see Confirm). A clone that fails half-way leaves nothing behind.
// The remote may be empty: the clone then has a plan branch without a commit. Commands use Create and Open, which
// also look at what the remote holds.
func (c *Clone) Make(ctx context.Context, ask Ask) error { return c.make(ctx, ask, nil) }

// accept looks at a new clone, which is complete but still in the staging folder, and refuses it with an error.
// ctx holds the lock, r is how it may reach the remote, and empty tells that the remote has no branch.
type accept func(ctx context.Context, staged *Clone, r reach, empty bool) error

func (c *Clone) make(ctx context.Context, ask Ask, accept accept) error {
	if there, err := c.exists(); there || err != nil {
		return err
	}
	if err := checkGit(ctx, c); err != nil {
		return err
	}
	if err := c.Confirm(ctx, ask); err != nil {
		return err
	}
	if err := c.Prepare(); err != nil {
		return err
	}
	ctx, unlock, err := c.Lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if there, err := c.exists(); there || err != nil {
		return err
	}
	// Remove takes an empty folder only, so files that somebody left there stay.
	if err := os.Remove(c.Root); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("plan repo %s: %s is not a git clone, and the clone belongs there; move it away: %w", c.Key, c.Root, reason(err))
	}
	s := *c
	s.Root = filepath.Join(c.Home, stagingDir)
	s.Plans = filepath.Join(s.Root, PlansDir)
	if err := os.RemoveAll(s.Root); err != nil {
		return err
	}
	to := remote
	if ask != nil {
		to = remoteAsking
	}
	empty, err := s.fill(ctx, to)
	if err == nil && accept != nil {
		err = accept(ctx, &s, to, empty)
	}
	if err == nil {
		err = c.keepNewer(nil) // of a clone that was here before; the files of this one say what it needs
	}
	if err == nil {
		err = os.Rename(s.Root, c.Root)
	}
	if err != nil {
		_ = os.RemoveAll(s.Root)
	}
	return err
}

// exists reports whether the clone is there; err says why it cannot be used.
func (c *Clone) exists() (bool, error) {
	err := c.Check()
	var none *NoCloneError
	if errors.As(err, &none) {
		return false, nil
	}
	return err == nil, err
}

// fill makes the clone in c.Root, which does not exist yet. empty tells that the remote has no branch.
func (c *Clone) fill(ctx context.Context, to reach) (empty bool, err error) {
	if err := os.Mkdir(c.Root, 0o700); err != nil {
		return false, err
	}
	// No template: it could bring hooks and config.
	if _, err := c.run(ctx, making, "init", "-q", "--template=", "."); err != nil {
		return false, err
	}
	if err := c.addConfig("[remote \"origin\"]\n\turl = " + c.Remote + "\n\tfetch = " + originFetch + "\n"); err != nil {
		return false, err
	}
	if err := c.writeAttributes(); err != nil {
		return false, err
	}
	branch, err := c.remoteBranch(ctx, to)
	if err != nil {
		return false, err
	}
	empty = branch == ""
	if empty {
		branch = firstBranch
	}
	if err := c.addConfig("[branch \"" + branch + "\"]\n\tremote = origin\n\tmerge = refs/heads/" + branch + "\n"); err != nil {
		return false, err
	}
	if _, err := c.run(ctx, local, "symbolic-ref", "HEAD", "refs/heads/"+branch); err != nil {
		return false, err
	}
	if !empty {
		if _, err := c.fetch(ctx, to, branch); err != nil {
			return false, err
		}
		if _, err := c.run(ctx, local, "checkout", "-q", "--no-track", "-B", branch, "refs/remotes/origin/"+branch); err != nil {
			return false, err
		}
	}
	return empty, errors.Join(c.checkGitDir(), c.checkFiles())
}

// remoteBranch is the default branch of the remote, "" when the remote has no branch at all.
func (c *Clone) remoteBranch(ctx context.Context, r reach) (string, error) {
	out, err := c.run(ctx, r, "ls-remote", "--symref", "origin", "HEAD", "refs/heads/*")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(out) == "" {
		return "", nil
	}
	for _, line := range strings.Split(out, "\n") {
		target, name, _ := strings.Cut(line, "\t")
		if branch, ok := strings.CutPrefix(target, "ref: refs/heads/"); ok && name == "HEAD" {
			if !validBranch(branch) {
				return "", fmt.Errorf("plan repo %s: agi does not support the name of its default branch, %q; use letters, digits and . _ - /", c.Key, branch)
			}
			return branch, nil
		}
	}
	return "", fmt.Errorf("plan repo %s has branches, but none of them is its default branch; set one on the git server", c.Key)
}

func (c *Clone) addConfig(text string) error {
	f, err := os.OpenFile(filepath.Join(c.Root, ".git", "config"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

// Fetch gets the plan branch of the remote, checks the commit and makes it refs/agi/accepted and refs/remotes/origin/<branch>.
// It changes neither the plan branch of the clone nor its files. A commit that is refused (*TreeError,
// *RewrittenError) leaves that ref as it was. Fetch and Push hold the network lock (see lockNetwork), and
// not the lock of the clone.
func (c *Clone) Fetch(ctx context.Context) (commit string, err error) {
	ctx, o, leave, err := c.online(ctx)
	if err != nil {
		return "", err
	}
	defer leave()
	return c.fetch(ctx, remote, o.branch)
}

// online takes the network lock and makes sure that git may reach the remote. The lock of the clone is
// free again when it returns, so a slow server holds up no command that works on the files.
func (c *Clone) online(ctx context.Context) (in context.Context, o origin, leave func(), err error) {
	if err := c.Check(); err != nil { // before the lock, whose folder may not exist
		return nil, o, nil, err
	}
	in, leave, err = c.lockNetwork(ctx)
	if err != nil {
		return nil, o, nil, err
	}
	_, o, unlock, err := c.open(in)
	if err == nil {
		unlock()
		err = c.needConfirmed(o.url)
	}
	if err != nil {
		leave()
		return nil, o, nil, err
	}
	return in, o, leave, nil
}

// RewrittenError means that the remote no longer has the commit it had at the last fetch: somebody pushed
// by force.
type RewrittenError struct{ Key, Branch, Had, Has, Root string }

func (e *RewrittenError) Error() string {
	return fmt.Sprintf("the history of the plan repo %s was rewritten: its branch %s no longer contains commit %.12s, and agi does not follow that. "+
		"Nothing on this machine was changed, and nothing is pushed. Whoever did it can push the old history back. If the new history is right, move the folder %s away and "+
		"run `%s`: the folder still holds what was not pushed", e.Key, e.Branch, e.Had, e.Root, ConnectCommand)
}

// NoBranchError means that the remote does not have the plan branch. Gone tells a branch that it had
// before from a remote that never had a commit.
type NoBranchError struct {
	Key, Branch string
	Gone        bool
}

func (e *NoBranchError) Error() string {
	if e.Gone {
		return fmt.Sprintf("the plan repo %s no longer has the branch %s. Nothing on this machine was changed, and nothing is pushed until the branch is back: somebody deleted or renamed it on the server", e.Key, e.Branch)
	}
	return fmt.Sprintf("the plan repo %s has no commit yet", e.Key)
}

// RejectedError means that the remote had commits that this clone did not have when it pushed. After a Fetch
// and a merge the push can work.
type RejectedError struct {
	Key string
	Err error
}

func (e *RejectedError) Error() string {
	return fmt.Sprintf("the plan repo %s has newer commits: %v", e.Key, e.Err)
}
func (e *RejectedError) Unwrap() error { return e.Err }

// wasRejected tells a push that lost a race from one that the server does not allow, such as to a protected
// branch.
var wasRejected = regexp.MustCompile(`\[rejected\].*\((?:fetch first|non-fast-forward|stale info)\)|` +
	`\[remote rejected\].*(?:cannot lock ref|failed to update ref|incorrect old value|reference already exists)`)

func (c *Clone) fetch(ctx context.Context, r reach, branch string) (commit string, err error) {
	// Whatever happens, also when ctx is cancelled: nothing may find a commit that was not checked by a name.
	defer func() {
		if _, dropErr := c.run(context.WithoutCancel(ctx), local, "update-ref", "-d", incomingRef); dropErr != nil {
			commit, err = "", errors.Join(err, dropErr)
		}
	}()
	tracking := "refs/remotes/origin/" + branch
	have, err := c.refAt(ctx, acceptedRef)
	if err != nil {
		return "", err
	}
	// An empty --refmap keeps git from moving refs/remotes/origin/<branch> before the check.
	if _, err := c.run(ctx, r, "fetch", "-q", "--no-tags", "--no-auto-gc", "--refmap=", "--no-write-fetch-head", "--no-recurse-submodules",
		"origin", "+refs/heads/"+branch+":"+incomingRef); err != nil {
		if strings.Contains(err.Error(), "couldn't find remote ref") {
			return "", &NoBranchError{Key: c.Key, Branch: branch, Gone: have != ""}
		}
		return "", err
	}
	if same, err := c.refAt(ctx, incomingRef); err != nil {
		return "", err
	} else if have != "" && same == have {
		return have, nil
	}
	out, err := c.run(ctx, local, "rev-parse", "--verify", incomingRef+"^{commit}")
	if err != nil {
		return "", err
	}
	commit = strings.TrimSpace(out)
	if have == commit {
		return commit, nil
	}
	if err := c.checkTree(ctx, commit); err != nil {
		return "", err
	}
	if have != "" {
		switch follows, err := c.isAncestor(ctx, have, commit); {
		case err != nil:
			return "", err
		case !follows:
			return "", &RewrittenError{Key: c.Key, Branch: branch, Had: have, Has: commit, Root: c.Home}
		}
	}
	if _, err := c.runWith(ctx, local, nil, strings.NewReader("update "+tracking+" "+commit+"\nupdate "+acceptedRef+" "+commit+"\n"), "update-ref", "--stdin"); err != nil {
		return "", err
	}
	return commit, nil
}

// refAt is the commit of a ref, "" when there is no such ref.
func (c *Clone) refAt(ctx context.Context, ref string) (string, error) {
	all, err := c.allRefs(ctx)
	return all[ref], err
}

// Push pushes the plan branch, never by force. It checks the commit as Fetch does, so agi never
// publishes one that it would refuse on another machine. It fails with a *RejectedError when the remote has
// commits that are not fetched yet. It does not run the steps of a sync, so what agi sends by itself goes
// through Sync.
func (c *Clone) Push(ctx context.Context) error {
	ctx, o, leave, err := c.online(ctx)
	if err != nil {
		return err
	}
	defer leave()
	out, err := c.run(ctx, local, "rev-parse", "--verify", "refs/heads/"+o.branch+"^{commit}")
	if err != nil {
		return err
	}
	commit := strings.TrimSpace(out)
	if err := c.checkOwnTree(ctx, commit); err != nil {
		return err
	}
	return c.push(ctx, remote, o.branch, commit)
}

// checkOwnTree is checkTree for a commit made on this machine.
func (c *Clone) checkOwnTree(ctx context.Context, commit string) error {
	err := c.checkTree(ctx, commit)
	var refused *TreeError
	if errors.As(err, &refused) {
		refused.Local = true
	}
	return err
}

// push pushes a commit that checkOwnTree has checked. The lease makes the remote refuse it unless its branch is
// still at the commit agi accepted last. Without it a push would bring back what somebody took out of the
// history since then. As the commit has to descend from the accepted one, the lease never forces anything.
func (c *Clone) push(ctx context.Context, r reach, branch, commit string) error {
	have, err := c.refAt(ctx, acceptedRef)
	if err != nil {
		return err
	}
	if have != "" {
		if ok, err := c.isAncestor(ctx, have, commit); err != nil {
			return err
		} else if !ok {
			return &RejectedError{Key: c.Key, Err: errors.New("this machine has not taken in the newest commit yet")}
		}
	}
	_, err = c.run(ctx, r, "push", "-q", "--no-verify", "--no-follow-tags", "--force-with-lease=refs/heads/"+branch+":"+have,
		"origin", commit+":refs/heads/"+branch)
	if err != nil && wasRejected.MatchString(err.Error()) {
		return &RejectedError{Key: c.Key, Err: err}
	}
	if err != nil {
		return err
	}
	_, err = c.run(context.WithoutCancel(ctx), local, "update-ref", acceptedRef, commit)
	return err
}

// isAncestor reports whether the commit old is new or one before it.
func (c *Clone) isAncestor(ctx context.Context, old, new string) (bool, error) {
	if is, known := c.facts.ancestor(old, new); known {
		return is, nil
	}
	_, err := c.run(ctx, local, "merge-base", "--is-ancestor", old, new)
	if err != nil && exitCode(err) != 1 {
		return false, err
	}
	c.facts.setAncestor(old, new, err == nil)
	return err == nil, nil
}

// exitCode is the exit code of a git command that ended with err, 0 when it has none.
func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return 0
}

// Git runs git in the clone, for work that stays on this machine: git refuses to reach any remote. What it
// checks out, merges or rebases onto must be a commit that Fetch returned or one made on this machine.
// Older commits of the remote are not safe: Fetch checks the one it returns, not those before it.
// Like every method here it takes the lock unless ctx holds it.
func (c *Clone) Git(ctx context.Context, args ...string) (string, error) {
	ctx, _, leave, err := c.open(ctx)
	if err != nil {
		return "", err
	}
	defer leave()
	if len(args) > 0 && args[0] == "diff" { // the diff program of the person writes for people
		args = append([]string{"diff", "--no-ext-diff"}, args[1:]...)
	}
	return c.run(ctx, local, args...)
}

// open takes the lock and makes sure that git may run in the clone as it is now.
func (c *Clone) open(ctx context.Context) (in context.Context, o origin, leave func(), err error) {
	if err := c.Check(); err != nil { // before the lock, whose folder may not exist
		return nil, o, nil, err
	}
	if err := checkGit(ctx, c); err != nil {
		return nil, o, nil, err
	}
	in, leave, err = c.Lock(ctx)
	if err != nil {
		return nil, o, nil, err
	}
	if err = c.Check(); err == nil {
		if o, err = c.origin(); err == nil {
			c.dropStaleLocks(o.branch)
			err = c.writeAttributes()
		}
	}
	if err != nil {
		leave()
		return nil, o, nil, err
	}
	return in, o, leave, nil
}

// staleAfter is the age at which a lock file of git is a leftover. agi runs git only under its own lock,
// so the file is either from a git that was killed or from a person who runs git in the clone right now.
const staleAfter = time.Minute

// dropStaleLocks removes the lock files that a killed git left behind, which would stop every later one.
// The caller holds the lock of the clone.
func (c *Clone) dropStaleLocks(branch string) {
	for _, name := range []string{
		"index", "HEAD", "config", "packed-refs", "ORIG_HEAD", incomingRef, acceptedRef, nextRef, lastRef, "refs/heads/" + branch, "refs/remotes/origin/" + branch,
	} {
		file := filepath.Join(c.Root, ".git", filepath.FromSlash(name)+".lock")
		if st, err := os.Lstat(file); err == nil && st.Mode().IsRegular() && time.Since(st.ModTime()) > staleAfter {
			_ = os.Remove(file) // git names the file when it is still in the way
		}
	}
	for _, file := range c.staleOpenLocks() {
		if st, err := os.Lstat(file); err == nil && st.Mode().IsRegular() && time.Since(st.ModTime()) > staleAfter {
			_ = os.Remove(file)
		}
	}
}

func (c *Clone) needConfirmed(url string) error {
	ok, err := c.confirmed(url)
	if err == nil && !ok {
		err = &UnconfirmedError{Remote: url}
	}
	return err
}

// attributes is .git/info/attributes, which wins over every .gitattributes. A committed attribute can name
// a filter, a diff or a merge driver that the person's own git config defines, such as git-lfs, which
// contacts the server that a committed file names; the others change the bytes of a file or the markers of
// a conflict. No attribute is set to true here: a commit can define a macro of that name ("[attr]merge
// filter=lfs"), and git would then apply what the macro holds.
const attributes = "* -text -eol -filter -ident -working-tree-encoding !diff !merge !conflict-marker-size\n"

func (c *Clone) writeAttributes() error {
	dir := filepath.Join(c.Root, ".git", "info")
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := realDir(dir); err != nil {
		return err
	}
	file := filepath.Join(dir, "attributes")
	if have, err := readSmall(file); err == nil && string(have) == attributes {
		return nil
	}
	return writeWhole(file, []byte(attributes))
}

// reach is what a git call may contact.
type reach int

const (
	local        reach = iota // nothing
	making                    // nothing; the clone does not exist yet
	remote                    // the remote, without asking anything on the terminal or in a window
	remoteAsking              // the remote
)

// run runs git in the clone and returns what it prints.
func (c *Clone) run(ctx context.Context, r reach, args ...string) (string, error) {
	return c.runWith(ctx, r, nil, nil, args...)
}

// runWith is run with something to read and more environment variables.
func (c *Clone) runWith(ctx context.Context, r reach, env []string, stdin io.Reader, args ...string) (string, error) {
	cmd, err := c.command(ctx, r, args...)
	if err != nil {
		return "", err
	}
	var stdout, stderr bytes.Buffer
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = append(cmd.Env, env...), stdin, &stdout, &stderr
	if err := finished(ctx, cmd.Run()); err != nil {
		return "", gitError(args[0], err, stderr.Bytes())
	}
	return stdout.String(), nil
}

// finished is the error of a git command that ran. A program that git started, such as the ssh command of
// the person, may live on and keep the output open: git itself has succeeded then.
func finished(ctx context.Context, err error) error {
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	return err
}

// gitError is the failure of a git command with what it printed, which may come from the server: control
// characters and long texts are cut.
func gitError(name string, err error, stderr []byte) error {
	const most = 2000
	text := strings.Map(func(r rune) rune {
		if r != '\n' && !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(string(stderr), "?"))
	text = strings.TrimSpace(text)
	if len(text) > most {
		text = strings.ToValidUTF8(text[:most], "") + " ..."
	}
	if text != "" {
		text = "\n" + text
	}
	if strings.Contains(text, "returned error: 30") {
		text += "\nThe server answers from another address, and agi does not follow it: the plan repo was moved or renamed, or its URL misses the .git at the end. Name the address that the server uses."
	}
	return fmt.Errorf("git %s in the plan repo: %w%s", name, err, text)
}

// command is git with args for the clone.
func (c *Clone) command(ctx context.Context, r reach, args ...string) (*exec.Cmd, error) {
	all := []string{"--no-pager"}
	for _, kv := range c.fixedConfig() {
		all = append(all, "-c", kv)
	}
	cmd, err := gitsafe.Command(ctx, "git", c.Root, append(all, args...)...)
	if err != nil {
		return nil, err
	}
	cmd.Env = c.gitEnv(paths.FromOS().Environ(), r)
	// Asked to end, git removes its lock files; killed, it leaves them. Windows can only kill. An interrupt
	// would not do: git ignores it when agi was started in the background of a script.
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = gitWait
	if r == remote {
		more, err := c.quietEnv(ctx, cmd.Env)
		if err != nil {
			return nil, err
		}
		cmd.Env = append(cmd.Env, more...)
		detach(cmd)
	}
	return cmd, nil
}

// quietEnv keeps the programs that git starts to reach the remote from asking a person anything: nobody
// started this call by hand, and a screen may be open. What the person set up themselves stays: their ssh
// command, their askpass program and their credential helper. detach takes the terminal from all of them.
func (c *Clone) quietEnv(ctx context.Context, environ []string) ([]string, error) {
	set := map[string]bool{}
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		set[strings.ToUpper(name)] = true
	}
	out, err := c.run(ctx, local, "config", "--name-only", "--get-regexp", `^core\.(sshcommand|askpass)$`)
	if err != nil && exitCode(err) != 1 {
		return nil, err
	}
	keys := strings.Fields(strings.ToLower(out))
	env := []string{"SSH_ASKPASS_REQUIRE=never", "GCM_INTERACTIVE=never"}
	if !set["GIT_SSH"] && !set["GIT_SSH_COMMAND"] && !slices.Contains(keys, "core.sshcommand") {
		env = append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	}
	if !set["GIT_ASKPASS"] && !slices.Contains(keys, "core.askpass") {
		env = append(env, "GIT_ASKPASS=") // else git opens the window of SSH_ASKPASS for a password
	}
	return env, nil
}

// hookEvents are the hooks that git runs on the side of a clone. core.hooksPath does not cover the hooks
// that git 2.54 and newer read from the config. The switch per event came in 2.55, so with 2.54 the hooks
// in the person's own config run; origin refuses any in the config of the clone.
var hookEvents = []string{
	"applypatch-msg", "pre-applypatch", "post-applypatch", "pre-commit", "pre-merge-commit", "prepare-commit-msg",
	"commit-msg", "post-commit", "pre-rebase", "post-checkout", "post-merge", "pre-push", "post-rewrite",
	"reference-transaction", "pre-auto-gc", "post-index-change", "sendemail-validate", "fsmonitor-watchman",
}

// fixedConfig is set on every call, over the config of the person. A git that does not know a key
// ignores it.
func (c *Clone) fixedConfig() []string {
	nowhere := filepath.Join(c.Home, "none") // never made, and only the owner could
	kv := []string{
		"core.hooksPath=" + nowhere,
		"core.attributesFile=" + nowhere,
		"core.excludesFile=" + nowhere, // it could keep a record out of a commit without a word
		"core.fsmonitor=",              // before git 2.36 the value is a program
		"core.symlinks=false", "core.protectHFS=true", "core.protectNTFS=true", "core.sparseCheckout=false",
		"core.autocrlf=false",
		"core.longpaths=true", // Windows limits a path to 260 characters without it
		"submodule.recurse=false", "fetch.recurseSubmodules=false", "push.recurseSubmodules=no",
		"commit.gpgSign=false", "tag.gpgSign=false", "push.gpgSign=false",
		"merge.conflictStyle=merge", "merge.default=text", "merge.verifySignatures=false", "log.showSignature=false",
		"http.followRedirects=false", "transfer.bundleURI=false",
		// git init writes what differs into the config of the clone, where origin accepts the default only.
		"init.defaultObjectFormat=sha1", "init.defaultRefFormat=files", "init.defaultSubmodulePathConfig=false", "core.sharedRepository=false",
		"gc.autoDetach=false", "maintenance.autoDetach=false", // nothing works on after the call
		"color.ui=false", "status.showUntrackedFiles=all",
		"user.useConfigOnly=true", // else git makes an email address out of the names of the user and the machine
	}
	for _, event := range hookEvents {
		kv = append(kv, "hook."+event+".enabled=false")
	}
	return kv
}

// keptGitVars are the GIT_ variables that say how this person reaches a server and who they are. All others
// are dropped: they name another repository, or a program, or come from a git command that runs agi.
var keptGitVars = regexp.MustCompile(`^GIT_(?:SSH(?:_COMMAND|_VARIANT)?|ASKPASS|TERMINAL_PROMPT|PROXY_.*|SSL_.*|HTTP_.*|` +
	`CONFIG_(?:GLOBAL|SYSTEM|NOSYSTEM|COUNT|KEY_[0-9]+|VALUE_[0-9]+)|ATTR_NOSYSTEM|(?:AUTHOR|COMMITTER)_(?:NAME|EMAIL)|` +
	`EXEC_PATH|TRACE.*|CURL_VERBOSE)$`)

func (c *Clone) gitEnv(environ []string, r reach) []string {
	allowed := []string{"https", "ssh"}
	if fileRemotes {
		allowed = []string{"file"}
	}
	if r == local || r == making {
		allowed = nil
	}
	var env []string
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		switch name = strings.ToUpper(name); {
		case name == "GIT_ALLOW_PROTOCOL": // a person may allow less, not more
			theirs := strings.Split(value, ":")
			allowed = slices.DeleteFunc(allowed, func(p string) bool { return !slices.Contains(theirs, p) })
		case strings.HasPrefix(name, "GIT_") && !keptGitVars.MatchString(name), name == "LC_ALL", name == "LANGUAGE":
		case name == "GIT_TERMINAL_PROMPT" && r != remoteAsking:
		default:
			env = append(env, kv)
		}
	}
	env = append(env,
		// This wins over protocol.allow, and git applies it after url.<base>.insteadOf and to redirects.
		"GIT_ALLOW_PROTOCOL="+strings.Join(allowed, ":"),
		"GIT_EDITOR=:", "GIT_SEQUENCE_EDITOR=:", "GIT_MERGE_AUTOEDIT=no",
		"GIT_NO_REPLACE_OBJECTS=1", // else the tree that is checked could differ from the one checked out
		"LC_ALL=C", "LANGUAGE=",    // gitError reads the messages
	)
	if r != remoteAsking {
		env = append(env, "GIT_TERMINAL_PROMPT=0")
	}
	if r != making {
		// With both named, git searches no repository and ignores core.worktree.
		env = append(env, "GIT_DIR="+filepath.Join(c.Root, ".git"), "GIT_WORK_TREE="+c.Root)
	}
	return env
}

// minGit is the oldest git that agi runs in a clone, and the oldest that the tests ran with. Fetch needs
// --no-write-fetch-head of 2.29.
var minGit = [2]int{2, 34}

var gitVersion = regexp.MustCompile(`^git version ([0-9]+)\.([0-9]+)`)

// gitChecked is true once this process has seen a git that is new enough.
var gitChecked atomic.Bool

// checkGit fails when git is missing or too old for the rules above.
func checkGit(ctx context.Context, c *Clone) error {
	if gitChecked.Load() {
		return nil
	}
	cmd, err := gitsafe.Command(ctx, "git", filepath.VolumeName(c.Home)+string(filepath.Separator), "version")
	if err != nil {
		return err
	}
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("the plan repo %s needs git %d.%d or newer, and git is not installed", c.Key, minGit[0], minGit[1])
	}
	if err != nil {
		return fmt.Errorf("git version: %w", err)
	}
	if err := gitTooOld(string(out)); err != nil {
		return fmt.Errorf("the plan repo %s: %w", c.Key, err)
	}
	gitChecked.Store(true)
	return nil
}

func gitTooOld(version string) error {
	version = strings.TrimSpace(version)
	m := gitVersion.FindStringSubmatch(version)
	if m == nil {
		return fmt.Errorf("agi needs git %d.%d or newer and cannot read the version %q", minGit[0], minGit[1], version)
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if major < minGit[0] || major == minGit[0] && minor < minGit[1] {
		return fmt.Errorf("agi needs git %d.%d or newer, and this is %s; update git", minGit[0], minGit[1], version)
	}
	return nil
}
