package planrepo

import (
	"context"
	"slices"
	"strings"
)

// Author is who made a commit, as git recorded it. Like every name in a repository it is what its writer said.
type Author struct {
	Name, Email string
	Content     string // the git name of the content that they brought, see BlobID
}

// Authors returns who brought the content that each of the files, slash paths in the plan repo, has in the newest
// commit of the plan branch or had when it was deleted: the author of the oldest commit with that content. A file
// that is missing in the result is in no commit yet, so it was made on this machine.
//
// Restoring a deleted file, or bringing it in with a merge, makes nobody its author, and changing its text does.
func (c *Clone) Authors(ctx context.Context, files []string) (map[string]Author, error) {
	by := map[string]Author{}
	r, err := c.refs(ctx)
	if err != nil || r.local == "" {
		return by, err
	}
	newest := map[string]string{}                // the content of each file
	for part := range slices.Chunk(files, 200) { // Windows limits the length of a command
		// The log cannot say what a file holds now: it is silent about a merge that takes one of two versions.
		tree, err := c.Git(ctx, append([]string{"--literal-pathspecs", "ls-tree", "-r", "-z", "--full-tree", r.local, "--"}, part...)...)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(tree, "\x00") {
			if info, name, ok := strings.Cut(line, "\t"); ok {
				newest[name] = info[strings.LastIndexByte(info, ' ')+1:]
				by[name] = Author{} // it is in a commit, whoever made it
			}
		}
		// No order by dates, which are those of many clocks. A merge shows only files that differ from all its parents.
		out, err := c.Git(ctx, append([]string{"--literal-pathspecs", "-c", "core.quotePath=false", "-c", "log.showRoot=true", "-c", "log.follow=false", "log", "--no-show-signature", "--topo-order", "--diff-merges=combined", "--no-renames",
			"--raw", "--no-abbrev", "--format=tformat:commit%x09%an%x09%ae", r.local, "--"}, part...)...)
		if err != nil {
			return nil, err
		}
		var at Author
		for _, line := range strings.Split(out, "\n") {
			words := strings.Split(line, "\t")
			switch {
			case strings.HasPrefix(line, "commit\t"):
				// A name may hold a tab, an email address in a commit of git may not.
				at = Author{Name: strings.Join(words[1:len(words)-1], " "), Email: words[len(words)-1]}
			case strings.HasPrefix(line, ":") && len(words) == 2:
				// :<mode> <mode> <old> <new> <status>, with one more mode, old and ":" for each other parent
				info := strings.Fields(words[0])
				if len(info) < 5 {
					continue
				}
				content, name := info[len(info)-2], words[1]
				if strings.Trim(content, "0") == "" {
					continue // deleted
				}
				if newest[name] == "" {
					newest[name] = content
				}
				if newest[name] == content {
					at.Content = content
					by[name] = at
				}
			}
		}
	}
	return by, nil
}
