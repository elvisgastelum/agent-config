package planrepo

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/elvisgastelum/agent-config/internal/version"
)

// The sync keeps the managed clone and the remote together with nobody asking for it. Every agi command
// runs Sync.Before, does its work, and runs Sync.After. No process works on after the command.
//
//   - commit.go commits the known files that changed.
//   - merge.go puts the changes of this machine on top of the newest fetched commit. It does what a rebase
//     does, but outside the working tree: the result is complete, or known to be impossible, before any file
//     changes. So no command can find the clone in the middle of a rebase.
//   - apply.go then changes the files. refs/agi/next names the result until that is done, so the next command
//     finishes what a crash cut off.
//
// The lock of the clone is held for work on this machine only, and the network lock (see lockNetwork) while
// agi waits for the remote.

const (
	notesShown  = 10               // held files that are named one by one; a conflict always is
	pushTries   = 5                // a push that loses the race against another machine this often gives up
	freshFor    = time.Minute      // how long a fetch counts for a push of the same command
	quietFor    = time.Minute      // how long agi leaves a remote alone that did not answer in time
	limitGC     = 10 * time.Second // git tidies its objects for this long at most
	fetchedFile = "fetched"        // in Clone.Home: its time is when the last good fetch began
	notesFile   = "notes"          // in Clone.Home: what a sync has to say and has not said yet, see restore.go
	newerFile   = "newer-settings" // in Clone.Home: the settings of the plan repo while they need a newer agi, see keepNewer
	silentFile  = "no-answer"      // in Clone.Home: its time is when the remote last did not answer in time
)

// DefaultSyncLimit is how long one half of a sync waits for other agi processes and the remote.
const DefaultSyncLimit = 15 * time.Second

// Sync is the sync of one agi command.
type Sync struct {
	c      *Clone
	noPush bool
	limit  time.Duration
	full   time.Duration // the limit without Within
	short  bool          // Within left so little time that running out of it says nothing about the remote

	until   time.Time // when the waiting in this half ends
	fetched time.Time // when the last fetch of this command began that ended well
	failed  time.Time // when this command last failed to sync
	held    map[string]heldFile
	onDisk  map[string][]string // by file, the notes on dropped texts that only their files have, see nameDropped
	typed   map[string]string   // by file, the lines that end its conflict once its new text is committed, see dropOpen
	notes   []string
	folded  map[string]map[string]bool // by commit and plan, the events that its snapshots folded, see foldedAway
	yielded []string                   // notes on copies of a move that this merge takes out, see yieldMoved
	rest    refs                       // the refs after the last commit, see atRest
	before  bool                       // the command has not begun, so what is gone from the files was not removed by it
	tmp     string                     // a folder for files of one hold of the lock
}

// NewSync returns the Sync of one command. With noPush nothing leaves this machine: it commits and fetches,
// and the push waits for a later command. limit bounds the waiting in Before and in After, each.
func (c *Clone) NewSync(noPush bool, limit time.Duration) *Sync {
	own := *c
	own.facts = newFacts()
	s := &Sync{c: &own, noPush: noPush, limit: limit, full: limit}
	own.note = func(text string) error { return s.keep([]string{text}) }
	return s
}

// minFetch is the least time in which Before tries to fetch when Within cut its limit.
const minFetch = 5 * time.Second

// Within lets the next half wait for most at most, for a caller whose own time runs out. A half that then runs out of
// time does not keep the next half, or other commands, from trying the remote.
func (s *Sync) Within(most time.Duration) {
	s.limit = min(s.full, most)
	s.short = most < min(s.full, DefaultSyncLimit)
}

// OfflineError means that the remote could not be used. The clone works without it.
type OfflineError struct {
	Key  string
	Slow time.Duration // how long agi waited for an answer; 0 when the remote or git said no
	Err  error
}

func (e *OfflineError) Error() string {
	const kept = "Your changes are kept on this machine, and a later command sends them"
	if e.Slow > 0 {
		return fmt.Sprintf("the plan repo %s did not answer within %s. %s; agi leaves the remote alone for a minute now", e.Key, e.Slow, kept)
	}
	first, rest, _ := strings.Cut(e.Err.Error(), "\n")
	if said, _, _ := strings.Cut(strings.TrimSpace(rest), "\n"); said != "" {
		first = said // what git printed says more than its exit code
	}
	return fmt.Sprintf("agi could not reach the plan repo %s: %s. %s", e.Key, strings.TrimSuffix(first, "."), kept)
}
func (e *OfflineError) Unwrap() error { return e.Err }

// StopError means that a person has to settle something. Nothing was changed.
type StopError struct{ Key, Path, Problem, Next string }

func (e *StopError) Error() string {
	at := ""
	if e.Path != "" {
		at = e.Path + " "
	}
	return fmt.Sprintf("plan repo %s: %s%s. agi changed nothing, and nothing is pushed or fetched into your plans until it is settled. %s", e.Key, at, e.Problem, e.Next)
}

// Notes are the messages for the user that are no failure of the sync, such as files that it holds back.
func (s *Sync) Notes() []string {
	var out []string
	left := 0
	for _, path := range sortedKeys(s.held) {
		h := s.held[path]
		if h.silent {
			continue
		}
		if len(out) >= notesShown && !h.conflict {
			left++
			continue
		}
		out = append(out, fmt.Sprintf("plan repo %s: %s %s", s.c.Key, plainPath(path), h.why))
	}
	if left > 0 {
		out = append(out, fmt.Sprintf("plan repo %s: %d more %s not shared; git -C %s status names them", s.c.Key, left, plural(left, "file")+map[bool]string{true: " is", false: " are"}[left == 1], s.c.Root))
	}
	s.forget()
	return append(out, s.notes...)
}

// KeepNotes leaves the messages of Notes that no later sync would find again for the next command, for a sync whose
// output nobody reads.
func (s *Sync) KeepNotes() error {
	if len(s.notes) == 0 {
		return nil
	}
	_, unlock, err := s.c.take(context.Background(), lockFile, time.Second)
	if err != nil {
		return err
	}
	defer unlock()
	file := filepath.Join(s.c.Home, notesFile)
	var notes []string
	if kept, err := readSmall(file); err == nil { // another agi may have added some
		for _, note := range strings.Split(string(kept), "\n") {
			notes = appendNew(notes, note)
		}
	}
	for _, note := range s.notes {
		notes = appendNew(notes, note)
	}
	return writeWhole(file, []byte(strings.Join(notes, "\n")))
}

// forget removes the notes that are about to be shown from notesFile. Another agi may have added some, and while
// one works they stay, so that they are rather shown twice than never.
func (s *Sync) forget() {
	file := filepath.Join(s.c.Home, notesFile)
	if _, err := os.Lstat(file); err != nil {
		return
	}
	_, unlock, err := s.c.take(context.Background(), lockFile, time.Second)
	if err != nil {
		return
	}
	defer unlock()
	kept, err := readSmall(file)
	if err != nil {
		return
	}
	var left []string
	for _, note := range strings.Split(string(kept), "\n") {
		if !slices.Contains(s.notes, note) {
			left = append(left, note)
		}
	}
	if len(left) == 0 {
		_ = os.Remove(file)
		return
	}
	_ = writeWhole(file, []byte(strings.Join(left, "\n")))
}

// plainPath is path as it may go to a terminal.
func plainPath(path string) string {
	if strings.ContainsFunc(path, func(r rune) bool { return !unicode.IsPrint(r) }) || !utf8.ValidString(path) {
		return strconv.Quote(path)
	}
	return path
}

// Before runs ahead of the command: it commits what was left, such as a body that an editor wrote, and brings
// in what others pushed. It never pushes.
func (s *Sync) Before(ctx context.Context) error {
	s.until = time.Now().Add(s.limit)
	s.before = true
	defer func() { s.before = false }()
	if err := s.locked(ctx, s.commit); err != nil {
		return s.fail(err)
	}
	if s.short && s.limit < minFetch {
		return fmt.Errorf("too little time was left to fetch from the plan repo %s", s.c.Key)
	}
	return s.fail(s.reach(ctx, func(net context.Context) error { return s.fetch(ctx, net, true) }))
}

// After runs when the command has ended, also when it failed: it commits what the command wrote and pushes it.
func (s *Sync) After(ctx context.Context) error {
	s.until = time.Now().Add(s.limit)
	waiting := false
	err := s.locked(ctx, func(ctx context.Context) error {
		if err := s.commit(ctx); err != nil {
			return err
		}
		r, err := s.c.refs(ctx)
		waiting = r.local != "" && r.local != r.remote
		return err
	})
	if err != nil {
		return s.fail(err)
	}
	if !waiting || s.noPush || !s.failed.IsZero() && time.Since(s.failed) < quietFor {
		return nil // what failed was said then, and the next command tries again
	}
	return s.fail(s.reach(ctx, func(net context.Context) error { return s.push(ctx, net) }))
}

func (s *Sync) fail(err error) error {
	var waited *waitedError
	var busy *BusyError
	if err != nil && !(s.short && (errors.As(err, &waited) || errors.As(err, &busy))) {
		s.failed = time.Now()
	}
	return err
}

// locked runs work with the lock of the clone, after the checks that every use of the clone needs. It first
// finishes what an earlier sync left half done.
func (s *Sync) locked(ctx context.Context, work func(ctx context.Context) error) error {
	c := s.c
	if err := c.Check(); err != nil { // before the lock, whose folder may not exist
		return err
	}
	// A free lock is taken also when the time is up, so that what was fetched gets into the files.
	in, unlock, err := c.take(ctx, lockFile, time.Until(s.until))
	if err != nil {
		return err
	}
	defer unlock()
	if err := errors.Join(c.Check(), c.checkFiles()); err != nil {
		return err
	}
	o, err := c.origin()
	if err != nil {
		return err
	}
	if err := c.byHand(o.branch); err != nil {
		return err
	}
	stale, err := filepath.Glob(filepath.Join(c.Home, "sync-*"))
	if err != nil {
		return err
	}
	for _, dir := range stale {
		_ = os.RemoveAll(dir) // only the holder of the lock has one
	}
	if s.tmp, err = os.MkdirTemp(c.Home, "sync-"); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(s.tmp) }()
	if kept, err := readSmall(filepath.Join(c.Home, notesFile)); err == nil {
		for _, note := range strings.Split(string(kept), "\n") {
			s.notes = appendNew(s.notes, note)
		}
	}
	if err := s.finish(in); err != nil {
		return err
	}
	return work(in)
}

// byHand refuses to work in a clone in which a person is in the middle of a git command.
func (c *Clone) byHand(branch string) error {
	git := filepath.Join(c.Root, ".git")
	for _, name := range []string{"rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD"} {
		if _, err := os.Lstat(filepath.Join(git, name)); err == nil {
			return &StopError{Key: c.Key, Problem: "somebody started a rebase or a merge in " + c.Root + " by hand",
				Next: "Finish it there, or end it with git rebase --abort or git merge --abort"}
		}
	}
	head, err := readSmall(filepath.Join(git, "HEAD"))
	if err != nil {
		return fmt.Errorf("plan repo %s: %w", c.Key, err)
	}
	if strings.TrimSpace(string(head)) != "ref: refs/heads/"+branch {
		return &StopError{Key: c.Key, Problem: "somebody checked out something else in " + c.Root, Next: "Run git switch " + branch + " there"}
	}
	return nil
}

// refs are the commits that a sync works with, "" for one that is not there.
type refs struct {
	branch  string
	local   string            // the plan branch of the clone, whose files are in the working tree
	remote  string            // the last commit of the remote that agi fetched and checked, or pushed
	next    string            // see apply.go
	open    map[string]string // the refs in openRefs, see restore.go
	last    string            // what the plan branch was when agi used it last
	fetched string            // the remote-tracking branch, which a git fetch by hand moves without a check
}

const (
	nextRef = "refs/agi/next"
	lastRef = "refs/agi/last"
)

func (c *Clone) refs(ctx context.Context) (r refs, err error) {
	o, err := c.origin()
	if err != nil {
		return r, err
	}
	r.branch, r.open = o.branch, map[string]string{}
	all, err := c.allRefs(ctx)
	if err != nil {
		return r, err
	}
	for name, commit := range all {
		switch name {
		case "refs/heads/" + r.branch:
			r.local = commit
		case acceptedRef:
			r.remote = commit
		case nextRef:
			r.next = commit
		case lastRef:
			r.last = commit
		case "refs/remotes/origin/" + r.branch:
			r.fetched = commit
		default:
			if strings.HasPrefix(name, openRefs) {
				r.open[name] = commit
			}
		}
	}
	return r, nil
}

// Whole fails while the files of the clone are a mix of old and new ones, because a sync was stopped between two of them.
// The next sync that gets the lock completes them. The caller is between Enter and leave.
func (c *Clone) Whole(ctx context.Context) error {
	r, err := c.refs(ctx)
	if err == nil && r.next != "" {
		err = fmt.Errorf("plan repo %s: a sync was stopped before it had replaced all files, so there is a mix of old and new ones; run the command again, which completes them", c.Key)
	}
	return err
}

// reach runs work with the network lock, within the time limit, and says what a failure of it means.
func (s *Sync) reach(ctx context.Context, work func(net context.Context) error) error {
	c := s.c
	net, cancel := context.WithDeadline(ctx, s.until)
	defer cancel()
	net, done, err := c.lockNetwork(net)
	if err != nil {
		var busy *BusyError
		if ctx.Err() == nil && (errors.As(err, &busy) || errors.Is(err, context.DeadlineExceeded)) {
			return s.busy()
		}
		return err
	}
	defer done()
	silent := filepath.Join(c.Home, silentFile)
	if since := age(silent); since < quietFor {
		return fmt.Errorf("the plan repo %s did not answer a moment ago, so this command did not sync; agi tries again in %s", c.Key, (quietFor - since).Round(time.Second))
	}
	began := time.Now()
	err = work(net)
	if ctx.Err() != nil {
		return ctx.Err() // the person stopped agi
	}
	var busy *BusyError
	if errors.As(err, &busy) {
		return err // it says nothing about the remote
	}
	if errors.Is(err, context.DeadlineExceeded) {
		if s.short || time.Since(began) < s.limit/2 { // the time went into waiting for other agi processes
			return s.busy()
		}
		_ = touch(silent, time.Now()) // without it the next command waits as long again
		return &OfflineError{Key: c.Key, Slow: s.limit, Err: err}
	}
	return err
}

// waitedError is a half whose time ran out without a sign that the remote is the reason.
type waitedError struct{ text string }

func (e *waitedError) Error() string { return e.text }

func (s *Sync) busy() error {
	if s.short {
		return &waitedError{fmt.Sprintf("agi had only %s left for the plan repo %s, so it did not finish its sync; a later command does", s.limit.Round(time.Second), s.c.Key)}
	}
	return &waitedError{fmt.Sprintf("other agi processes kept the plan repo %s busy for %s, so this command did not finish its sync; a later one does", s.c.Key, s.limit)}
}

// age is how long ago file was written, and more than any limit when it was not or lies in the future.
func age(file string) time.Duration {
	if st, err := os.Lstat(file); err == nil {
		if since := time.Since(st.ModTime()); since >= 0 {
			return since
		}
	}
	return 1 << 62
}

func touch(file string, at time.Time) error {
	if err := writeWhole(file, nil); err != nil {
		return err
	}
	return os.Chtimes(file, at, at)
}

// fetch brings the newest commit of the remote into the files of the clone. With share it is content with the
// fetch of another agi that began after this one asked. net has the network lock and the time limit, ctx
// neither: work on the files is never cut off by the limit.
func (s *Sync) fetch(ctx, net context.Context, share bool) error {
	c := s.c
	began, last := time.Now(), filepath.Join(c.Home, fetchedFile)
	asked := s.until.Add(-s.limit)
	st, err := os.Lstat(last)
	if !share || err != nil || st.ModTime().Before(asked) || st.ModTime().After(began) {
		_, err := c.Fetch(net)
		var none *NoBranchError
		switch {
		case err == nil:
			if err := touch(last, began); err != nil {
				return err
			}
		case errors.As(err, &none) && !none.Gone: // the first push makes the branch
		default:
			return s.remoteError(net, err)
		}
	}
	if err := s.locked(ctx, s.settle); err != nil {
		return err
	}
	s.fetched = began
	return nil
}

// remoteError tells a failure to reach the remote from one that has its own message.
func (s *Sync) remoteError(net context.Context, err error) error {
	var busy *BusyError
	if errors.As(err, &busy) {
		return err
	}
	if net.Err() != nil {
		return net.Err()
	}
	var tree *TreeError
	var rewritten *RewrittenError
	var branch *NoBranchError
	var unconfirmed *UnconfirmedError
	if errors.As(err, &tree) || errors.As(err, &rewritten) || errors.As(err, &branch) || errors.As(err, &unconfirmed) || exitCode(err) == 0 {
		return err
	}
	return &OfflineError{Key: s.c.Key, Err: err}
}

// settle makes the files of the clone hold the newest fetched commit and every change of this machine, and
// runs the after-fetch steps on them. It runs with the lock.
func (s *Sync) settle(ctx context.Context) error {
	if err := s.integrate(ctx); err != nil {
		return err
	}
	// Again: what was fetched may need a newer agi, or make a clone usable that was not.
	if ok, err := s.usable(); !ok {
		return err
	}
	r, err := s.c.refs(ctx)
	if err != nil {
		return err
	}
	wrote, err := s.c.runAfterFetch(ctx, r.remote)
	if err != nil {
		return err
	}
	if !wrote {
		if done, err := s.atRest(ctx); err != nil || done {
			return err
		}
	}
	return s.commit(ctx)
}

// integrate commits, then puts the commits of this machine on top of the fetched one. An edit in between
// makes it start again.
func (s *Sync) integrate(ctx context.Context) error {
	done, err := s.atRest(ctx)
	if err != nil {
		return err
	}
	for range 3 {
		if !done {
			if err := s.commit(ctx); err != nil {
				return err
			}
		}
		done = false
		r, err := s.c.refs(ctx)
		if err != nil {
			return err
		}
		if err := s.merge(ctx, r); !errors.Is(err, errMoved) {
			return err
		}
	}
	if ok, err := s.usable(); !ok && err != nil {
		return err // then agi commits nothing, so a changed file stays one
	}
	return s.moving()
}

// errMoved means that a file changed while agi worked with it.
var errMoved = errors.New("a file changed in the meantime")

func (s *Sync) moving() error {
	return fmt.Errorf("the files in %s keep changing while agi works on them, so this command did not sync; a later one does", s.c.Root)
}

// usable reports whether this agi may write the plan repo as it is in the working tree. err says why not; it is
// nil for a remote in which nobody has made a plan repo yet.
func (s *Sync) usable() (bool, error) {
	_, _, err := Load(s.c.Root)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		if _, headErr := os.Lstat(s.c.Plans); errors.Is(headErr, fs.ErrNotExist) {
			return false, nil
		}
	}
	return false, err
}

// checkSettings refuses a commit whose settings file this agi cannot use, before it replaces the one in use. With one that
// holds a mistake the plans on this machine stay usable; one that needs a newer agi closes them too, see keepNewer.
func (s *Sync) checkSettings(data []byte) error {
	_, _, err := parse(data, version.Running(), version.ReleaseLine())
	if err == nil {
		return nil
	}
	then := "This machine keeps the plans it has, and nothing is pushed"
	if errors.Is(err, ErrTooOld) {
		then = "What this machine has not pushed waits here until then"
	}
	return fmt.Errorf("plan repo %s: agi does not use the newest commit, because of its %s: %w. %s", s.c.Key, SettingsFile, err, then)
}

// push sends the commits of this machine. When another machine was faster, it fetches, merges and tries again.
func (s *Sync) push(ctx, net context.Context) error {
	c := s.c
	fresh := !s.fetched.IsZero() && time.Since(s.fetched) < freshFor
	for try := 1; ; try++ {
		if !fresh {
			if err := s.fetch(ctx, net, false); err != nil {
				return err
			}
		}
		var branch, commit string
		err := s.locked(ctx, func(ctx context.Context) (err error) {
			if fresh { // else fetch just did it
				if err := s.settle(ctx); err != nil { // another agi may have fetched since
					return err
				}
			}
			for range 3 {
				if branch, commit, err = s.toPush(ctx); !errors.Is(err, errMoved) {
					return err
				}
			}
			return s.moving()
		})
		if err != nil || commit == "" {
			return err
		}
		err = c.push(net, remote, branch, commit)
		if err == nil {
			tidy, cancel := context.WithTimeout(ctx, limitGC)
			defer cancel()
			_, _ = c.run(tidy, local, "gc", "--auto", "-q") // agi keeps git from doing it during a fetch
			return nil
		}
		var rejected *RejectedError
		if !errors.As(err, &rejected) {
			return s.remoteError(net, err)
		}
		if try == pushTries {
			return fmt.Errorf("others pushed to the plan repo %s first, %d times in a row. Your changes are kept on this machine, and a later command sends them", c.Key, try)
		}
		fresh = false
		select {
		case <-net.Done():
			return net.Err()
		case <-time.After(time.Duration(rand.IntN(100*try)) * time.Millisecond): // so two machines do not race in step
		}
	}
}

// moveBranch makes the plan branch the commit to, which agi made. A person may drop it before the next command, so
// lastRef knows it at once. with are lines of git update-ref that go with it.
func (s *Sync) moveBranch(ctx context.Context, r refs, to, why string, with ...string) error {
	if err := s.keepOnDisk(); err != nil {
		return err
	}
	lines := fmt.Sprintf("update refs/heads/%s %s %s\nupdate %s %s\n", r.branch, to, orZero(r.local), lastRef, to) + strings.Join(with, "")
	_, err := s.c.runWith(ctx, local, nil, strings.NewReader(lines), "update-ref", "-m", "agi: "+why, "--stdin")
	return err
}

// toPush returns the commit to push, "" when there is nothing. What waits becomes one commit, and the
// before-commit steps see all of it: a person may have committed by hand in the clone, also something that a
// later commit removed again. So nothing leaves this machine that the steps did not see. It returns
// errMoved, to run again, when such a commit deleted records, which come back first.
func (s *Sync) toPush(ctx context.Context) (branch, commit string, err error) {
	c := s.c
	if ok, err := s.usable(); !ok {
		return "", "", err
	}
	r, err := c.refs(ctx)
	if err != nil || r.local == "" || r.local == r.remote {
		return "", "", err
	}
	if r.remote != "" {
		// Another agi may have fetched since settle looked, which the push will find out; then settle runs again.
		if follows, err := c.isAncestor(ctx, r.remote, r.local); err != nil || !follows {
			return "", "", err
		}
	}
	if again, err := s.restore(ctx, r); err != nil {
		return "", "", err
	} else if again {
		return "", "", cmp.Or(s.commit(ctx), errMoved)
	}
	if err := c.checkOwnTree(ctx, r.local); err != nil {
		return "", "", err
	}
	changes, err := c.diff(ctx, r.remote, r.local)
	if err != nil {
		return "", "", err
	}
	files := make([]CommitFile, len(changes))
	var ids []string
	var at []int
	for i, ch := range changes {
		files[i] = CommitFile{Path: ch.name, Deleted: ch.to == ""}
		if ch.to != "" {
			ids, at = append(ids, ch.to), append(at, i)
		}
	}
	if err := c.blobs(ctx, ids, func(i int, data []byte) error { files[at[i]].Data = data; return nil }); err != nil {
		return "", "", err
	}
	for i, f := range files {
		why := s.unfit(f.Path, f.Data)
		if why == "" && !f.Deleted && isSnapshot(f.Path) {
			if why, err = s.unfitSnapshot(ctx, changes[i].from, f.Data); err != nil {
				return "", "", err
			}
		}
		if why != "" && !f.Deleted && kindOf(f.Path) != unknownFile {
			return "", "", &StopError{Key: c.Key, Path: f.Path, Problem: why + " in a commit made by hand on this machine", Next: "Repair or delete " + c.file(f.Path) + " and run the command again"}
		}
		if kind := kindOf(f.Path); (kind == bodyText || kind == pageFile) && HasConflictMarkers(string(f.Data)) {
			return "", "", &StopError{Key: c.Key, Path: f.Path, Problem: "holds the markers of a conflict", Next: "Settle it in " + c.file(f.Path)}
		}
	}
	if len(files) == 0 && r.remote != "" { // such as a deletion and its return
		return "", "", s.moveBranch(ctx, r, r.remote, "nothing to push")
	}
	if len(files) > 0 {
		if err := c.runBeforeCommit(ctx, files); err != nil {
			return "", "", err
		}
	}
	one := c.facts.only(r.local, r.remote)
	if !one {
		list := []string{"log", "--no-show-signature", "--no-color", "--format=tformat:%B%x00", r.local}
		if r.remote != "" {
			list = append(list, "^"+r.remote)
		}
		messages, err := c.Git(ctx, list...)
		if err != nil {
			return "", "", err
		}
		// The message of a commit made by hand is shared as well, unless agi makes the commit again.
		one = strings.Count(messages, "\x00") == 1 && !holdsSecret(messages)
	}
	if !one {
		commit, err := c.commitTree(ctx, r.local+"^{tree}", fmt.Sprintf("agi: update %d %s", len(files), plural(len(files), "file")), r.remote)
		if err != nil {
			return "", "", err
		}
		if err := s.moveBranch(ctx, r, commit, "one commit to push"); err != nil {
			return "", "", err
		}
		r.local = commit
	}
	return r.branch, r.local, nil
}
