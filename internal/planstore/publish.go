package planstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	osexec "os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

// maxProblems is the most problems a PublishRefusedError lists.
const maxProblems = 20

// GitRunner runs git in dir with extra env entries (KEY=VALUE, appended to the environment) and
// optional stdin, and returns stdout. On failure the error carries the trimmed stderr.
type GitRunner interface {
	Git(ctx context.Context, dir string, env []string, stdin []byte, args ...string) ([]byte, error)
}

// ExecGit is the GitRunner that starts real git processes.
type ExecGit struct{}

// Git runs git with args in dir. The environment cannot redirect git, messages are in English
// and nothing prompts; env is appended last.
func (ExecGit) Git(ctx context.Context, dir string, env []string, stdin []byte, args ...string) ([]byte, error) {
	cmd := osexec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var base []string
	for _, kv := range paths.FromOS().Environ() {
		switch strings.ToUpper(strings.SplitN(kv, "=", 2)[0]) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE":
			continue
		}
		base = append(base, kv)
	}
	base = append(base, "LC_ALL=C", "LANGUAGE=", "GIT_TERMINAL_PROMPT=0")
	cmd.Env = append(base, env...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := "git"
		if len(args) > 0 {
			msg += " " + args[0]
		}
		msg += ": " + err.Error()
		if s := strings.TrimSpace(stderr.String()); s != "" {
			msg += ": " + s
		}
		return nil, errors.New(msg)
	}
	return stdout.Bytes(), nil
}

// PublishOptions tunes Publish.
type PublishOptions struct {
	Git     GitRunner                // nil -> ExecGit{}
	Tokens  func() ([]string, error) // stored credential tokens to look for; nil -> none. Never printed.
	Message string                   // commit title; "" -> "plan: publish <plan id>"
}

// PublishReport says what Publish did.
type PublishReport struct {
	Commit           string // the new commit; empty when there was nothing to publish
	Files            int    // paths the commit changed
	Remote, Ref      string // push target, Ref like "refs/heads/main"; Remote is the raw value git gets
	RemoteDisplay    string // Remote with credentials redacted: the one to print
	SetUpstream      bool   // the branch had no upstream, so the push set one
	NothingToPublish bool   // the plan directory matches HEAD: no commit, no push
}

// PublishRefusedError means a check failed before anything was committed.
type PublishRefusedError struct {
	Plan     string
	Check    string   // plan, branch, clean tree, schema, foreign keys, files or secrets
	Problems []string // never holds a secret value
	Fix      string
}

// Error lists the problems (at most 20) and the fix.
func (e *PublishRefusedError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "refusing to publish plan %s: the %s check failed:", e.Plan, e.Check)
	for i, p := range e.Problems {
		if i == maxProblems {
			fmt.Fprintf(&b, "\n  - and %d more", len(e.Problems)-maxProblems)
			break
		}
		b.WriteString("\n  - " + p)
	}
	b.WriteString("\n" + e.Fix)
	return b.String()
}

// PushError means the commit was made and the push failed. Remote is the redacted remote.
// SetUpstream means the branch had no upstream, so the retry sets one.
type PushError struct {
	Plan, Commit, Remote, Ref string
	SetUpstream               bool
	Err                       error
}

// Error says the commit stays and how to push it with plain git.
func (e *PushError) Error() string {
	return fmt.Sprintf("committed plan %s as %s but pushing to %s %s failed: %v; the commit stays in your branch; retry with plain git: %s",
		e.Plan, shortSHA(e.Commit), e.Remote, strings.TrimPrefix(e.Ref, "refs/heads/"), e.Err, pushCommand(e.Remote, e.Ref, e.SetUpstream))
}

// Unwrap returns the redacted git error.
func (e *PushError) Unwrap() error { return e.Err }

// IndexSyncError means the commit was made (and pushed unless Pushed is false) but git reset could
// not sync the plan directory's index entries to it. Remote is the redacted remote. SetUpstream
// means the branch had no upstream, so the retry sets one.
type IndexSyncError struct {
	Plan, Commit, Rel, Remote, Ref string
	Pushed, SetUpstream            bool
	PushErr                        error // the redacted push error when Pushed is false
	Err                            error // the redacted git reset error
}

// Error says what was committed and pushed, and the git reset that makes the index match the commit.
func (e *IndexSyncError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "committed plan %s as %s", e.Plan, shortSHA(e.Commit))
	if e.Pushed {
		fmt.Fprintf(&b, " and pushed it to %s %s", e.Remote, strings.TrimPrefix(e.Ref, "refs/heads/"))
	} else {
		fmt.Fprintf(&b, " but it was not pushed (%v)", e.PushErr)
	}
	fmt.Fprintf(&b, ", but syncing the index failed: %v; run \"git reset -q -- %s\" so the index matches the commit, otherwise your next git commit would undo the publish",
		e.Err, e.Rel)
	if !e.Pushed {
		fmt.Fprintf(&b, "; then retry the push with plain git: %s", pushCommand(e.Remote, e.Ref, e.SetUpstream))
	}
	return b.String()
}

// Unwrap returns the redacted git reset error.
func (e *IndexSyncError) Unwrap() error { return e.Err }

// pushCommand is the plain git push that retries a push Publish could not finish.
func pushCommand(remote, ref string, setUpstream bool) string {
	if setUpstream {
		return fmt.Sprintf("git push --set-upstream %s HEAD:%s", remote, ref)
	}
	return fmt.Sprintf("git push %s HEAD:%s", remote, ref)
}

func shortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

// remoteIsURLOrPath reports whether a branch's remote is a URL or a path rather than a remote name:
// ".", a "scheme://" URL, an absolute, "./", "../" or "~" path, a Windows drive path, or an scp form
// "host:path" where the ':' comes before any '/'.
func remoteIsURLOrPath(s string) bool {
	if s == "." || strings.Contains(s, "://") || filepath.VolumeName(s) != "" {
		return true
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") || strings.HasPrefix(s, "~") {
		return true
	}
	colon := strings.Index(s, ":")
	return colon >= 0 && !strings.Contains(s[:colon], "/")
}

// SecretPattern is one kind of secret Publish refuses to push.
type SecretPattern struct {
	Kind  string
	Re    *regexp.Regexp
	Valid func(match string) bool // nil: every match counts
}

func hasDigit(s string) bool { return strings.ContainsAny(s, "0123456789") }

// SecretPatterns is the one list of secret shapes ScanSecrets and redact know:
//   - GitHub token: ghp_, gho_, ghu_, ghs_, ghr_ and github_pat_ values
//   - AWS access key id: AKIA or ASIA and 16 more capitals or digits
//   - Slack token: xoxa-, xoxb-, xoxp-, xoxr-, xoxs- values
//   - sk- API key (OpenAI, Anthropic): sk- or sk-ant- and 20 or more characters, with a digit
//   - private key block: a "BEGIN ... PRIVATE KEY" line
//   - Bearer token: "bearer" and a 16+ character value with a digit
//   - Authorization header value: authorization, a colon or equals and a 16+ character value with a digit
var SecretPatterns = []SecretPattern{
	{Kind: "GitHub token", Re: regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{22,})`)},
	{Kind: "AWS access key id", Re: regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)},
	{Kind: "Slack token", Re: regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`)},
	{Kind: "sk- API key (OpenAI, Anthropic)", Re: regexp.MustCompile(`\bsk-(?:ant-)?[A-Za-z0-9_-]{20,}`), Valid: hasDigit},
	{Kind: "private key block", Re: regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)},
	{Kind: "Bearer token", Re: regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/-]{16,}=*`), Valid: hasDigit},
	{Kind: "Authorization header value", Re: regexp.MustCompile(`(?i)\bauthorization["']?\s*[:=]\s*["']?(?:(?:basic|token|bearer)\s+)?[A-Za-z0-9._~+/-]{16,}=*`), Valid: hasDigit},
}

// tokenKind is the Kind of a match of a stored credential.
const tokenKind = "a stored agi credential"

// SecretMatch is where ScanSecrets found a secret. It never holds the secret.
type SecretMatch struct {
	File string
	Line int
	Kind string
}

// ScanSecrets looks for secrets in data, the content of file: every SecretPatterns match and every
// stored token (raw or JSON-escaped). The JSON escapes \n, \r, \t and \/ read as separators, so a
// value after one is still found. Matches are sorted by line and kind, once per line and kind.
func ScanSecrets(file string, data []byte, tokens []string) []SecretMatch {
	norm := unescapeSeparators(data)
	seen := map[SecretMatch]bool{}
	var out []SecretMatch
	add := func(off int, kind string) {
		m := SecretMatch{File: file, Line: 1 + bytes.Count(data[:off], []byte{'\n'}), Kind: kind}
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	for _, sp := range SecretPatterns {
		for _, loc := range sp.Re.FindAllIndex(norm, -1) {
			if sp.Valid != nil && !sp.Valid(string(norm[loc[0]:loc[1]])) {
				continue
			}
			add(loc[0], sp.Kind)
		}
	}
	for _, tok := range tokens {
		if tok == "" {
			continue
		}
		forms := [][]byte{[]byte(tok)}
		if esc, err := json.Marshal(tok); err == nil && len(esc) >= 2 {
			forms = append(forms, esc[1:len(esc)-1])
		}
		for _, hay := range [][]byte{data, norm} {
			for _, f := range forms {
				for from := 0; from < len(hay); {
					i := bytes.Index(hay[from:], f)
					if i < 0 {
						break
					}
					add(from+i, tokenKind)
					from += i + 1
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

// unescapeSeparators returns a copy of data of the same length where the JSON escapes \n, \r and
// \t are two spaces and \/ is a space and a slash, so offsets hold and \b works after an escape.
func unescapeSeparators(data []byte) []byte {
	out := append([]byte(nil), data...)
	for i := 0; i+1 < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		switch data[i+1] {
		case 'n', 'r', 't':
			out[i], out[i+1] = ' ', ' '
		case '/':
			out[i] = ' '
		}
		i++ // the escape's second byte is not a start
	}
	return out
}

var userinfoRe = regexp.MustCompile(`://[^/@\s]+@`)

// redact removes every stored token, every SecretPatterns match and URL userinfo from s.
func redact(s string, tokens []string) string {
	for _, t := range tokens {
		if t != "" {
			s = strings.ReplaceAll(s, t, "[redacted]")
		}
	}
	for _, sp := range SecretPatterns {
		s = sp.Re.ReplaceAllStringFunc(s, func(m string) string {
			if sp.Valid != nil && !sp.Valid(m) {
				return m
			}
			return "[redacted]"
		})
	}
	return userinfoRe.ReplaceAllString(s, "://[redacted]@")
}

// Publish checks the JSON plan p and commits and pushes only its directory. Nothing is committed
// unless every check passes: the plan is JSON, HEAD is on a branch with no merge or rebase in
// progress and a push target, nothing outside the plan directory is changed, the records pass the
// import checks, the SQLite working copy has no dangling references, no .sqlite or
// settings.local.json file is tracked in the plan directory and no staged file holds a secret
// (SecretPatterns or a stored credential). The commit is built in a temporary index, so HEAD, the
// index and the working tree stay as they were until it is made; then the plan directory's index
// entries are synced to it. A failed push returns a *PushError and keeps the commit; a failed index
// sync returns an *IndexSyncError after the push was tried. A git hook that changes the files after
// the checks ran makes Publish undo its commit and refuse on "hooks".
func Publish(ctx context.Context, root string, p Plan, opt PublishOptions) (PublishReport, error) {
	rep := PublishReport{}
	var tokens []string
	if opt.Tokens != nil {
		var err error
		tokens, err = opt.Tokens()
		if err != nil {
			return rep, fmt.Errorf("cannot read the stored agi credentials to check for them: %w", err)
		}
	}
	runner := opt.Git
	if runner == nil {
		runner = ExecGit{}
	}
	git := func(env []string, stdin []byte, args ...string) ([]byte, error) {
		out, err := runner.Git(ctx, root, env, stdin, args...)
		if err != nil {
			return nil, errors.New(redact(err.Error(), tokens))
		}
		return out, nil
	}
	refuse := func(check, fix string, problems ...string) error {
		return &PublishRefusedError{Plan: p.ID, Check: check, Problems: problems, Fix: fix}
	}

	// 1. plan
	if p.Format != FormatText {
		return rep, refuse("plan", fmt.Sprintf("run \"agi plan import --plan %s\" to make it a JSON plan first", p.ID),
			"the plan is stored only as SQLite")
	}
	rel, ok := relInside(root, p.Dir)
	if !ok {
		return rep, refuse("plan", "run agi from the checkout that holds the plan, or pass --project <dir>",
			"the plan directory is outside the project")
	}

	// 2. branch
	ref, err := git(nil, nil, "symbolic-ref", "-q", "HEAD")
	if err != nil || !strings.HasPrefix(strings.TrimSpace(string(ref)), "refs/heads/") {
		return rep, refuse("branch", "switch to a branch with git, then publish again", "HEAD is not on a branch")
	}
	branch := strings.TrimPrefix(strings.TrimSpace(string(ref)), "refs/heads/")
	var busy []string
	for _, name := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply"} {
		out, err := git(nil, nil, "rev-parse", "--git-path", name)
		if err != nil {
			return rep, err
		}
		path := strings.TrimSpace(string(out))
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		if _, err := os.Lstat(path); err == nil {
			busy = append(busy, name+" exists: a merge, cherry-pick, revert or rebase is in progress")
		}
	}
	if len(busy) > 0 {
		return rep, refuse("branch", "finish or abort it with git, then publish again", busy...)
	}
	rep.Remote, rep.Ref = "origin", "refs/heads/"+branch
	rep.SetUpstream = true
	remote, _ := git(nil, nil, "config", "--get", "branch."+branch+".remote")
	merge, _ := git(nil, nil, "config", "--get", "branch."+branch+".merge")
	if r, m := strings.TrimSpace(string(remote)), strings.TrimSpace(string(merge)); r != "" && m != "" {
		rep.Remote, rep.Ref, rep.SetUpstream = r, m, false
	}
	rep.RemoteDisplay = redact(rep.Remote, tokens)
	// A remote that is a URL or a path (or ".") is not a name `git remote` knows.
	if !remoteIsURLOrPath(rep.Remote) {
		if _, err := git(nil, nil, "remote", "get-url", rep.Remote); err != nil {
			return rep, refuse("branch", "add the remote with \"git remote add origin <url>\", or choose one with \"git branch --set-upstream-to\"",
				fmt.Sprintf("there is no remote named %s to push to", rep.RemoteDisplay))
		}
	}

	// 3. clean tree
	st, err := git(nil, nil, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return rep, err
	}
	inPlan := func(path string) bool { return path == rel || strings.HasPrefix(path, rel+"/") }
	var outside []string
	seenOutside := map[string]bool{}
	entries := strings.Split(string(st), "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 4 {
			continue
		}
		names := []string{e[3:]}
		if strings.ContainsAny(e[:2], "RC") && i+1 < len(entries) {
			i++
			names = append(names, entries[i])
		}
		for _, path := range names {
			if !inPlan(path) && !seenOutside[path] {
				seenOutside[path] = true
				outside = append(outside, path)
			}
		}
	}
	if len(outside) > 0 {
		fix := "commit or stash those changes with git first (plain git always works)"
		gi := ".plans/.gitignore"
		if first, _, ok := strings.Cut(rel, "/"); ok {
			gi = first + "/.gitignore"
		}
		if seenOutside[gi] {
			fix += fmt.Sprintf("\n%s keeps plan.sqlite out of git; commit it once with \"git add %s\" and \"git commit\", then publish again", gi, gi)
		}
		return rep, refuse("clean tree", fix, outside...)
	}

	// 4. schema
	files, err := recordFiles(p.Dir)
	var recs []record
	var evs []Event
	if err == nil {
		recs, err = parseRecords(files)
	}
	if err == nil {
		var fe map[string][]byte
		if fe, err = eventFiles(p.Dir); err == nil {
			evs, err = mergedEvents(nil, fe)
		}
	}
	if err == nil {
		err = checkExport(ctx, p.ID, recs, evs)
	}
	if err != nil {
		return rep, refuse("schema", "fix the record file the problem names, or run \"agi plan import\" if the engine holds the right data",
			redact(err.Error(), tokens))
	}

	// 5. foreign keys
	if fi, err := os.Lstat(p.DB); err == nil && fi.Mode().IsRegular() {
		if err := checkWorkingCopy(ctx, p.DB); err != nil {
			return rep, refuse("foreign keys",
				fmt.Sprintf("the SQLite working copy %s has dangling references; repair it with agi query, or delete it (it is gitignored; agi query rebuilds it from the JSON)", p.DB),
				redact(err.Error(), tokens))
		}
	}

	// 6. stage into a temporary index
	tmp, err := os.MkdirTemp("", "agi-publish-index-")
	if err != nil {
		return rep, fmt.Errorf("planstore: publish: %w", err)
	}
	defer os.RemoveAll(tmp)
	idx := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	head := ""
	if out, err := git(nil, nil, "rev-parse", "-q", "--verify", "HEAD"); err == nil {
		head = strings.TrimSpace(string(out))
		if _, err := git(idx, nil, "read-tree", "HEAD"); err != nil {
			return rep, err
		}
	}
	if _, err := git(idx, nil, "add", "-A", "--", rel,
		":(exclude,glob)"+rel+"/**/*.sqlite*", ":(exclude,glob)"+rel+"/**/settings.local.json"); err != nil {
		return rep, err
	}
	staged, err := git(idx, nil, "ls-files", "-z", "-s", "--", rel)
	if err != nil {
		return rep, err
	}
	type entry struct{ mode, sha, path string }
	var tree []entry
	var bad []string
	for _, rec := range strings.Split(string(staged), "\x00") {
		meta, path, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) < 3 {
			continue
		}
		tree = append(tree, entry{f[0], f[1], path})
		if base := filepath.Base(path); strings.Contains(base, ".sqlite") || base == "settings.local.json" {
			bad = append(bad, path+" is tracked by git")
		}
	}
	if len(bad) > 0 {
		return rep, refuse("files", "remove it from git with \"git rm --cached <path>\" and commit, then publish again", bad...)
	}
	var diffArgs []string
	if head != "" {
		diffArgs = []string{"diff", "--cached", "--name-only", "-z", "--no-renames", "HEAD"}
	} else {
		diffArgs = []string{"ls-files", "-z"}
	}
	out, err := git(idx, nil, diffArgs...)
	if err != nil {
		return rep, err
	}
	changed := map[string]bool{}
	for _, path := range strings.Split(string(out), "\x00") {
		if path != "" {
			changed[path] = true
		}
	}
	if len(changed) == 0 {
		rep.NothingToPublish = true
		return rep, nil
	}

	// 7. secrets: the staged blobs of the changed paths that still exist
	var scan []entry
	var shas bytes.Buffer
	for _, e := range tree {
		if changed[e.path] && e.mode != "160000" {
			scan = append(scan, e)
			shas.WriteString(e.sha + "\n")
		}
	}
	var found []string
	if len(scan) > 0 {
		blobs, err := git(nil, shas.Bytes(), "cat-file", "--batch")
		if err != nil {
			return rep, err
		}
		for _, e := range scan {
			data, rest, err := nextBlob(blobs)
			if err != nil {
				return rep, err
			}
			blobs = rest
			for _, m := range ScanSecrets(e.path, data, tokens) {
				found = append(found, fmt.Sprintf("%s:%d: %s", m.File, m.Line, m.Kind))
			}
		}
	}
	if len(found) > 0 {
		return rep, refuse("secrets", "remove the value (rotate it if it was ever pushed), then publish again", found...)
	}

	// 8. commit
	if head != "" {
		now, err := git(nil, nil, "rev-parse", "-q", "--verify", "HEAD")
		if err != nil || strings.TrimSpace(string(now)) != head {
			return rep, errors.New("HEAD moved while publishing; run it again")
		}
	}
	title := opt.Message
	if title == "" {
		title = "plan: publish " + p.ID
	}
	wt, err := git(idx, nil, "write-tree")
	if err != nil {
		return rep, err
	}
	scanned := strings.TrimSpace(string(wt))
	if _, err := git(idx, nil, "commit", "-q", "-m", title); err != nil {
		return rep, err
	}
	sha, err := git(nil, nil, "rev-parse", "HEAD")
	if err != nil {
		return rep, err
	}
	rep.Commit = strings.TrimSpace(string(sha))
	rep.Files = len(changed)
	// A hook may have changed what was committed after the checks ran: undo the commit.
	if got, err := git(nil, nil, "rev-parse", "HEAD^{tree}"); err != nil || strings.TrimSpace(string(got)) != scanned {
		var undo error
		if head != "" {
			_, undo = git(nil, nil, "reset", "-q", "--soft", head)
		} else {
			_, undo = git(nil, nil, "update-ref", "-d", "HEAD")
		}
		if undo != nil {
			return rep, fmt.Errorf("a git hook changed the files after the checks ran, and the commit %s could not be undone: %w", shortSHA(rep.Commit), undo)
		}
		rep.Commit, rep.Files = "", 0
		return rep, refuse("hooks", "commit the plan with plain git, or let the hook's changes land first and publish again",
			"a git hook changed the files after the checks ran")
	}
	_, syncErr := git(nil, nil, "reset", "-q", "--", rel)

	// 9. push (also after a failed index sync: the commit is good)
	args := []string{"push", rep.Remote, "HEAD:" + rep.Ref}
	if rep.SetUpstream {
		args = []string{"push", "--set-upstream", rep.Remote, "HEAD:" + rep.Ref}
	}
	_, pushErr := git(nil, nil, args...)
	if syncErr != nil {
		return rep, &IndexSyncError{Plan: p.ID, Commit: rep.Commit, Rel: rel, Remote: rep.RemoteDisplay, Ref: rep.Ref,
			Pushed: pushErr == nil, SetUpstream: rep.SetUpstream, PushErr: pushErr, Err: syncErr}
	}
	if pushErr != nil {
		return rep, &PushError{Plan: p.ID, Commit: rep.Commit, Remote: rep.RemoteDisplay, Ref: rep.Ref, SetUpstream: rep.SetUpstream, Err: pushErr}
	}
	return rep, nil
}

// relInside returns dir relative to root, with forward slashes, and whether it is inside root.
func relInside(root, dir string) (string, bool) {
	abs := func(s string) string {
		if a, err := filepath.Abs(s); err == nil {
			s = a
		}
		if r, err := filepath.EvalSymlinks(s); err == nil {
			s = r
		}
		return s
	}
	rel, err := filepath.Rel(abs(root), abs(dir))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// checkExport builds the records and events into a throwaway export, which runs the import and
// export validation, including the foreign key check.
func checkExport(ctx context.Context, id string, recs []record, evs []Event) error {
	dir, err := os.MkdirTemp("", "agi-publish-*")
	if err != nil {
		return fmt.Errorf("planstore: publish: %w", err)
	}
	defer os.RemoveAll(dir)
	_, err = buildExport(ctx, filepath.Join(dir, "check.sqlite"), id, recs, evs, "")
	return err
}

// checkWorkingCopy runs the foreign key check on the SQLite file at path.
func checkWorkingCopy(ctx context.Context, path string) error {
	db, err := Open(path)
	if err != nil {
		return err
	}
	defer db.Close()
	var q querier = db
	return checkForeignKeys(ctx, q)
}

// nextBlob reads one "<sha> blob <size>\n<bytes>\n" answer of git cat-file --batch.
func nextBlob(b []byte) (data, rest []byte, err error) {
	nl := bytes.IndexByte(b, '\n')
	if nl < 0 {
		return nil, nil, errors.New("planstore: publish: unexpected git cat-file output")
	}
	f := strings.Fields(string(b[:nl]))
	if len(f) != 3 || f[1] != "blob" {
		return nil, nil, errors.New("planstore: publish: git cat-file did not find a staged file")
	}
	n, err := strconv.Atoi(f[2])
	if err != nil || n < 0 || nl+1+n > len(b) {
		return nil, nil, errors.New("planstore: publish: unexpected git cat-file output")
	}
	rest = b[nl+1+n:]
	if len(rest) > 0 && rest[0] == '\n' {
		rest = rest[1:]
	}
	return b[nl+1 : nl+1+n], rest, nil
}
