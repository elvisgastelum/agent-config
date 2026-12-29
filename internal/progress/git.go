// Package progress reads a plan's delivery progress from git branches and pull requests.
package progress

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/provider"
)

// Runner runs git and the provider's tool.
type Runner = provider.Runner

// PR is a pull request as its git server reports it.
type PR = provider.PR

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

// Remote is what the remote knows: its branches and pull requests.
type Remote struct {
	Branches []Branch
	PRs      []PR
	// PRsMissing says why PRs is unknown. It is empty when the pull requests were read.
	PRsMissing string
}

// Read lists the branches of origin and the pull requests of the repo in dir. hosts chooses the
// provider, see provider.PullRequests. A nil r uses provider.ExecRunner.
func Read(ctx context.Context, r Runner, dir string, hosts map[string]planrepo.Provider) (Remote, error) {
	if r == nil {
		r = provider.ExecRunner{}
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

	remote.PRs, remote.PRsMissing, err = provider.PullRequests(ctx, r, dir, hosts)
	if err != nil {
		return Remote{}, fmt.Errorf("progress: %w", err)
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
