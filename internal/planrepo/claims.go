package planrepo

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// What the claims of tickets need from the clone: their events, found without reading every event again on every
// command, and what the pushed history says about them. planstore decides with it who owns a ticket.

// claimsReadFile is in Clone.Home: one line per plan with its name and the ids of its events that are no claims. An
// event never changes, so agi reads those once.
const claimsReadFile = "claims-read"

// claimsPushedFile is in Clone.Home: the files of claims that agi saw in the remote, one in a line, see EverPushed.
const claimsPushedFile = "claims-pushed"

// claimWord is in the text of every event about a claim, however it is laid out.
var claimWord = []byte(`"claims"`)

// ClaimEvents returns the text of the events that may be about claims, by plan ("<MM-yyyy>/<slug>") and by the name of
// the event's file without .json. The caller holds the lock.
func (c *Clone) ClaimEvents() (map[string]map[string][]byte, error) {
	other := map[string]map[string]bool{}
	file := filepath.Join(c.Home, claimsReadFile)
	if data, err := os.ReadFile(file); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if words := strings.Fields(line); len(words) > 0 {
				ids := make(map[string]bool, len(words)-1)
				for _, id := range words[1:] {
					ids[id] = true
				}
				other[words[0]] = ids
			}
		}
	}
	dirs, err := filepath.Glob(filepath.Join(globText(c.Plans), "*", "*", "progress", "events"))
	if err != nil {
		return nil, err
	}
	found := map[string]map[string][]byte{}
	learned := false
	var known strings.Builder
	for _, dir := range dirs {
		rel, err := filepath.Rel(c.Plans, filepath.Dir(filepath.Dir(dir)))
		if err != nil {
			return nil, err
		}
		plan := filepath.ToSlash(rel)
		month, _, _ := strings.Cut(plan, "/")
		if !planMonth.MatchString(month) || len(strings.Fields(plan)) != 1 {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		known.WriteString(plan)
		for _, e := range entries {
			id, ok := strings.CutSuffix(e.Name(), ".json")
			if !ok || !e.Type().IsRegular() || strings.HasPrefix(id, ".") || len(strings.Fields(id)) != 1 {
				continue
			}
			if !other[plan][id] {
				data, err := os.ReadFile(filepath.Join(dir, e.Name()))
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err != nil {
					return nil, err
				}
				if bytes.Contains(data, claimWord) {
					if found[plan] == nil {
						found[plan] = map[string][]byte{}
					}
					found[plan][id] = data
					continue
				}
				if len(data) == 0 || data[len(data)-1] != '\n' {
					continue // somebody may still be writing it
				}
				learned = true
			}
			known.WriteString(" " + id)
		}
		known.WriteString("\n")
	}
	if learned {
		// Without the file the next command reads the events again.
		_ = writeWhole(file, []byte(known.String()))
	}
	return found, nil
}

// globText is path with the characters that filepath.Glob would read as a pattern replaced by one that matches any.
func globText(path string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`*?[`, r) || r == '\\' && filepath.Separator != '\\' {
			return '?'
		}
		return r
	}, path)
}

// AllPushed reports whether the plan branch is commit, the newest one of the remote, so that nothing that was
// committed waits for its push. It starts no git.
func (c *Clone) AllPushed(ctx context.Context, commit string) (bool, error) {
	r, err := c.refs(ctx)
	return err == nil && commit != "" && r.local == commit, err
}

// Pushed returns which of the files, slash paths in the plan repo, are in the newest commit of the remote that agi
// knows: one that it fetched, or one that it pushed itself.
func (c *Clone) Pushed(ctx context.Context, files []string) (map[string]bool, error) {
	in := map[string]bool{}
	r, err := c.refs(ctx)
	if err != nil || r.remote == "" {
		return in, err
	}
	for part := range slices.Chunk(files, 200) { // Windows limits the length of a command
		out, err := c.Git(ctx, append([]string{"ls-tree", "-r", "-z", "--name-only", "--full-tree", r.remote, "--"}, part...)...)
		if err != nil {
			return nil, err
		}
		for _, name := range strings.Split(out, "\x00") {
			if name != "" {
				in[name] = true
			}
		}
	}
	return in, nil
}

// EverPushed is Pushed for files of which agi remembers on this machine that they were pushed, so that it asks git
// about each of them only until then.
func (c *Clone) EverPushed(ctx context.Context, files []string) (map[string]bool, error) {
	memo := filepath.Join(c.Home, claimsPushedFile)
	text, _ := readSmall(memo) // without it agi asks git again
	in := map[string]bool{}
	var ask []string
	known := strings.Split(string(text), "\n")
	for _, file := range files {
		if in[file] = slices.Contains(known, file); !in[file] {
			ask = append(ask, file)
		}
	}
	if len(ask) == 0 {
		return in, nil
	}
	pushed, err := c.Pushed(ctx, ask)
	if err != nil || len(pushed) == 0 {
		return in, err
	}
	for _, file := range ask {
		if pushed[file] {
			in[file] = true
			text = append(text, file+"\n"...)
		}
	}
	_ = writeWhole(memo, text)
	return in, nil
}

// PushedOrder returns for each of the files that the history of commit ever added the place of the commit that added
// it first: 0 for the oldest. A file that is missing there was never pushed. Files with the same place came in one
// commit. A merge counts as one commit, at its place on the plan branch.
//
// This is the order in which the remote took the files, since agi pushes only commits that follow the newest one of
// the remote. No clock has a part in it.
func (c *Clone) PushedOrder(ctx context.Context, commit string, files []string) (map[string]int, error) {
	place := map[string]int{}
	if commit == "" || len(files) == 0 {
		return place, nil
	}
	out, err := c.Git(ctx, append([]string{"-c", "core.quotePath=false", "log", "--first-parent", "--diff-merges=first-parent", "--reverse", "--no-renames", "--diff-filter=A",
		"--name-only", "--format=tformat:commit", commit, "--"}, files...)...)
	if err != nil {
		return nil, err
	}
	at := -1
	for _, line := range strings.Split(out, "\n") {
		if line == "commit" {
			at++
		} else if _, seen := place[line]; line != "" && !seen {
			place[line] = at
		}
	}
	return place, nil
}
