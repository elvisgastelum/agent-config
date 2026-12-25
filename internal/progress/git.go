// Package progress reads a plan's delivery progress from git branches and GitHub pull requests.
package progress

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitsafe"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

// Runner runs a command in dir and returns its stdout. On failure the error includes the
// trimmed stderr.
type Runner interface {
	Run(ctx context.Context, dir, name string, args ...string) ([]byte, error)
}

// ExecRunner is the Runner that starts real processes.
type ExecRunner struct{}

// Run runs name with args for dir, in the folder gitsafe allows: gh runs git too. The environment
// cannot redirect git, messages are in English, and nothing prompts.
func (ExecRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	folder, err := gitsafe.Folder(dir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if name == "git" {
		if cmd, err = gitsafe.Command(ctx, name, folder, args...); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	cmd.Dir = folder
	var env []string
	for _, kv := range paths.FromOS().Environ() {
		switch strings.ToUpper(strings.SplitN(kv, "=", 2)[0]) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE":
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env, "LC_ALL=C", "LANGUAGE=", "GIT_TERMINAL_PROMPT=0",
		"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// Ticket is a plan store ticket.
type Ticket struct {
	ID        string
	TrackerID string
}

// Key is the tracker id when the ticket has one, otherwise the store id.
func (t Ticket) Key() string {
	if k := strings.TrimSpace(t.TrackerID); k != "" {
		return k
	}
	return t.ID
}

// Tracked reports whether the ticket has a tracker id.
func (t Ticket) Tracked() bool {
	return strings.TrimSpace(t.TrackerID) != ""
}

// Branch is a branch on the remote. Name has no refs/heads/ prefix.
type Branch struct {
	Name string
	SHA  string
}

// PR is a pull request as GitHub reports it.
type PR struct {
	Number      int
	Title       string
	URL         string
	State       string // OPEN, CLOSED or MERGED
	HeadRefName string
	Body        string
	Author      string // the author's login
	IsDraft     bool
}

// Remote is what the remote knows: its branches and pull requests.
type Remote struct {
	Branches []Branch
	PRs      []PR
}

type ghPR struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	State       string `json:"state"`
	HeadRefName string `json:"headRefName"`
	Body        string `json:"body"`
	IsDraft     bool   `json:"isDraft"`
	Author      struct {
		Login string `json:"login"`
	} `json:"author"`
}

// Read lists the branches of origin and all pull requests of the repo in dir. A nil r uses
// ExecRunner. It runs one git command and one gh command, which lists at most the newest
// 1000 pull requests.
func Read(ctx context.Context, r Runner, dir string) (Remote, error) {
	if r == nil {
		r = ExecRunner{}
	}
	var remote Remote
	out, err := r.Run(ctx, dir, "git", "ls-remote", "--heads", "origin")
	if err != nil {
		return Remote{}, fmt.Errorf("progress: git ls-remote: %w", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		sha, ref, ok := strings.Cut(strings.TrimSpace(line), "\t")
		name, isHead := strings.CutPrefix(strings.TrimSpace(ref), "refs/heads/")
		if !ok || !isHead || sha == "" || name == "" {
			continue
		}
		remote.Branches = append(remote.Branches, Branch{Name: name, SHA: strings.TrimSpace(sha)})
	}
	sort.Slice(remote.Branches, func(i, j int) bool { return remote.Branches[i].Name < remote.Branches[j].Name })

	out, err = r.Run(ctx, dir, "gh", "pr", "list", "--state", "all", "--limit", "1000",
		"--json", "number,title,url,state,headRefName,body,author,isDraft")
	if err != nil {
		return Remote{}, fmt.Errorf("progress: gh pr list: %w", err)
	}
	var raw []ghPR
	if err := json.Unmarshal(out, &raw); err != nil {
		return Remote{}, fmt.Errorf("progress: parse gh pr list: %w", err)
	}
	for _, p := range raw {
		remote.PRs = append(remote.PRs, PR{
			Number: p.Number, Title: p.Title, URL: p.URL, State: p.State,
			HeadRefName: p.HeadRefName, Body: p.Body, Author: p.Author.Login, IsDraft: p.IsDraft,
		})
	}
	return remote, nil
}

// Match is the branches and pull requests that belong to one ticket.
type Match struct {
	Ticket   Ticket
	Branches []Branch
	PRs      []PR
}

// MatchTickets pairs each ticket with its branches and pull requests, in input order.
// planID is the plan's id, <MM-yyyy>/<slug>.
func MatchTickets(planID string, tickets []Ticket, remote Remote) []Match {
	matches := make([]Match, 0, len(tickets))
	for _, t := range tickets {
		m := Match{Ticket: t}
		key := t.Key()
		for _, b := range remote.Branches {
			if branchMatches(b.Name, key) {
				m.Branches = append(m.Branches, b)
			}
		}
		for _, p := range remote.PRs {
			if t.Tracked() {
				if branchMatches(p.HeadRefName, key) {
					m.PRs = append(m.PRs, p)
				}
				continue
			}
			id, dir, ok := parsePlanLine(p.Body)
			if !ok || !dirNamesPlan(dir, planID) {
				continue
			}
			if id == t.ID || branchMatches(p.HeadRefName, t.ID) {
				m.PRs = append(m.PRs, p)
			}
		}
		matches = append(matches, m)
	}
	return matches
}

// branchMatches reports whether a branch is the key or lives under key/.
func branchMatches(name, key string) bool {
	if key == "" {
		return false
	}
	return name == key || strings.HasPrefix(name, key+"/")
}

// dirNamesPlan reports whether a plan directory from a PR body is the plan's directory.
func dirNamesPlan(dir, planID string) bool {
	if planID == "" || dir == "" {
		return false
	}
	want := content.PlansDir + "/" + planID
	return dir == want || strings.HasSuffix(dir, "/"+want)
}

// parsePlanLine reads the first "Plan:" line of a PR body:
// Plan: <ID> — <title> (.plans/<MM-yyyy>/<slug>/plan.sqlite). It returns the ticket id and
// the plan directory.
func parsePlanLine(body string) (id, dir string, ok bool) {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		rest, found := strings.CutPrefix(line, "Plan:")
		if !found {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return "", "", false
		}
		open := strings.LastIndex(rest, "(")
		if open < 0 {
			return "", "", false
		}
		end := strings.Index(rest[open:], ")")
		if end < 0 {
			return "", "", false
		}
		dir = strings.TrimSpace(rest[open+1 : open+end])
		dir = strings.ReplaceAll(dir, "\\", "/")
		dir = strings.TrimSuffix(dir, "/"+content.PlanDB)
		dir = strings.TrimRight(dir, "/")
		if dir == "" {
			return "", "", false
		}
		return fields[0], dir, true
	}
	return "", "", false
}
