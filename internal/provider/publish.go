package provider

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// The lines around the part of a pull request body that agi writes. The rest belongs to its readers.
const (
	blockStart = "<!-- agi:plan:start -->"
	blockEnd   = "<!-- agi:plan:end -->"
)

var commitID = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

// Forge opens and updates the pull requests of one repository. Connect makes it.
type Forge struct {
	Kind planrepo.Provider
	Tool string // the program
	Repo Repo

	runner InputRunner
	dir    string
	tool   Tool
}

// Find returns the newest pull request of the branch head, or nil when there is none.
func (f *Forge) Find(ctx context.Context, head string) (*PR, error) {
	pr, err := f.tool.Publisher.Find(f.run(ctx), f.Repo, head)
	if err != nil {
		return nil, f.fail(err)
	}
	if pr != nil {
		safePR(pr)
	}
	return pr, nil
}

// Open opens a pull request with n.Body in the block that UpdateBody replaces.
func (f *Forge) Open(ctx context.Context, n NewPR) (PR, error) {
	switch {
	case n.Head == "" || n.Base == "" || n.Title == "":
		return PR{}, cleaned(errors.New("a pull request needs a head, a base and a title"))
	case hasMarker(n.Body):
		return PR{}, cleaned(errors.New("the body of the pull request holds a block marker of agi"))
	}
	n.Body = blockStart + "\n" + n.Body + "\n" + blockEnd
	pr, err := f.tool.Publisher.Open(f.run(ctx), f.Repo, n)
	if err != nil {
		return PR{}, f.fail(err)
	}
	safePR(&pr)
	if pr.Number <= 0 || pr.URL == "" {
		return PR{}, cleaned(fmt.Errorf("%s reported no pull request", f.Tool))
	}
	return pr, nil
}

// UpdateBody puts text in the block of the body of pr and leaves the rest of the pull request, the
// title included, as it is. updated is false, and nothing is written, when the body as it is now has
// no single block.
func (f *Forge) UpdateBody(ctx context.Context, pr PR, text string) (updated bool, err error) {
	if hasMarker(text) {
		return false, cleaned(errors.New("the text holds a block marker of agi"))
	}
	run := f.run(ctx)
	now, err := f.tool.Publisher.Find(run, f.Repo, pr.HeadRefName)
	if err != nil {
		return false, f.fail(err)
	}
	if now == nil || now.Number != pr.Number {
		return false, cleaned(fmt.Errorf("pull request %d is no longer the one of its branch", pr.Number))
	}
	body, ok := replaceBlock(now.Body, text)
	if !ok {
		return false, nil
	}
	if body == now.Body {
		return true, nil
	}
	if err := f.tool.Publisher.SetBody(run, f.Repo, now.Number, body); err != nil {
		return false, f.fail(err)
	}
	return true, nil
}

func hasMarker(s string) bool {
	return strings.Contains(s, blockStart) || strings.Contains(s, blockEnd)
}

// replaceBlock is body with text between the markers, and body itself when the block already holds
// text. ok is false when body does not have exactly one start followed by exactly one end. GitHub's
// web editor writes CRLF line ends, which the new block keeps.
func replaceBlock(body, text string) (string, bool) {
	from := strings.Index(body, blockStart)
	to := strings.Index(body, blockEnd)
	if strings.Count(body, blockStart) != 1 || strings.Count(body, blockEnd) != 1 || to < from {
		return "", false
	}
	from += len(blockStart)
	lf := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	old, inner := body[from:to], "\n"+lf(text)+"\n"
	if lf(old) == inner {
		return body, true
	}
	if strings.HasPrefix(old, "\r\n") {
		inner = strings.ReplaceAll(inner, "\n", "\r\n")
	}
	return body[:from] + inner + body[to:], true
}

func bind(ctx context.Context, r InputRunner, dir, name string) RunInput {
	return func(stdin string, args ...string) ([]byte, error) {
		return r.RunInput(ctx, dir, stdin, name, args...)
	}
}

func (f *Forge) run(ctx context.Context) RunInput { return bind(ctx, f.runner, f.dir, f.Tool) }

// fail is the error of the tool as a Forge method returns it.
func (f *Forge) fail(err error) error {
	var u Unavailable
	switch {
	case errors.Is(err, exec.ErrNotFound):
		err = unavailable("%s is not installed, so agi cannot reach %s; install it and sign in with `%s`: %w",
			f.Tool, f.Repo.Host, f.tool.SignIn, err)
	case errors.As(err, &u):
		err = unavailable("%s cannot use %s (%w); sign in with `%s`", f.Tool, f.Repo.Host, u.Err, f.tool.SignIn)
	}
	return cleaned(err)
}

// cleanError is an error whose text is one printable line without credentials. It is not cut, because
// what the user can do comes last.
type cleanError struct{ err error }

func (e cleanError) Error() string { return oneLine(e.err.Error()) }
func (e cleanError) Unwrap() error { return e.err }

// cleaned makes the text of err safe to show. An Unavailable stays one, with the clean text.
func cleaned(err error) error {
	var u Unavailable
	if errors.As(err, &u) {
		return Unavailable{cleanError{err}}
	}
	return cleanError{err}
}

// safePR makes what the server said about pr safe to print and to use.
func safePR(pr *PR) {
	printablePR(pr)
	pr.URL = webURL(pr.URL)
	if pr.State != StateMerged || !commitID.MatchString(pr.MergeCommit) {
		pr.MergeCommit = ""
	}
}

// webURL is s as the address of a web page, without credentials, query and fragment, or "" when it
// is none.
func webURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return ""
	}
	u.User, u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = nil, "", false, "", ""
	return u.String()
}

// webPort is the port of an http or https URL, or "" for the default one and for any other URL.
func webPort(s string) string {
	scheme, rest, _ := strings.Cut(s, "://")
	usual, web := map[string]string{"http": "80", "https": "443"}[strings.ToLower(scheme)]
	if !web {
		return ""
	}
	authority, _, _ := strings.Cut(rest, "/")
	_, port, _ := strings.Cut(authority[strings.LastIndexByte(authority, '@')+1:], ":")
	if port == usual {
		return ""
	}
	return port
}
