package planrepo

import (
	"context"
	"encoding/json"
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
		versions, err := c.versions(ctx, r.local, part)
		if err != nil {
			return nil, err
		}
		for _, v := range versions {
			if newest[v.name] == "" {
				newest[v.name] = v.by.Content
			}
			if newest[v.name] == v.by.Content {
				by[v.name] = v.by
			}
		}
	}
	return by, nil
}

// brought is a content that a commit gave a file.
type brought struct {
	name string
	by   Author
}

// versions returns every content that the files, at most 200, had in the history of commit, the newest first.
func (c *Clone) versions(ctx context.Context, commit string, files []string) (out []brought, err error) {
	// No order by dates, which are those of many clocks. A merge shows only files that differ from all its parents.
	log, err := c.Git(ctx, append([]string{"--literal-pathspecs", "-c", "core.quotePath=false", "-c", "log.showRoot=true", "-c", "log.follow=false", "log", "--no-show-signature", "--topo-order", "--diff-merges=combined", "--no-renames",
		"--raw", "--no-abbrev", "--format=tformat:commit%x09%an%x09%ae", commit, "--"}, files...)...)
	if err != nil {
		return nil, err
	}
	var at Author
	for _, line := range strings.Split(log, "\n") {
		words := strings.Split(line, "\t")
		switch {
		case strings.HasPrefix(line, "commit\t"):
			// A name may hold a tab, an email address in a commit of git may not.
			at = Author{Name: strings.Join(words[1:len(words)-1], " "), Email: words[len(words)-1]}
		case strings.HasPrefix(line, ":") && len(words) == 2:
			// :<mode> <mode> <old> <new> <status>, with one more mode, old and ":" for each other parent
			info := strings.Fields(words[0])
			if len(info) < 5 || strings.Trim(info[len(info)-2], "0") == "" { // deleted
				continue
			}
			at.Content = info[len(info)-2]
			out = append(out, brought{words[1], at})
		}
	}
	return out, nil
}

// SnapshotText is the text of an event in a snapshot: Content is its git name, and Snapshot a slash path in the plan
// repo.
type SnapshotText struct{ Snapshot, Event, Content string }

// SnapshotAuthors is Authors for the events in snapshots: who made the oldest commit in which the snapshot has the
// event with this text. An edit of another event in the same file makes nobody its author. A text that is missing in
// the result is in no commit yet.
func (c *Clone) SnapshotAuthors(ctx context.Context, snapshots []string) (map[SnapshotText]Author, error) {
	by := map[SnapshotText]Author{}
	r, err := c.refs(ctx)
	if err != nil || r.local == "" {
		return by, err
	}
	for part := range slices.Chunk(snapshots, 200) {
		versions, err := c.versions(ctx, r.local, part)
		if err != nil {
			return nil, err
		}
		ids := make([]string, len(versions))
		for i, v := range versions {
			ids[i] = v.by.Content
		}
		if err := c.blobs(ctx, ids, func(i int, data []byte) error {
			var snap snapshotFile
			// Also of a version that agi does not accept: whoever repairs it is not the author of its texts.
			_ = json.Unmarshal(data, &snap)
			for event, text := range snap.Events {
				content := blobID([]byte(text))
				a := versions[i].by
				a.Content = content
				by[SnapshotText{versions[i].name, event, content}] = a // the oldest one comes last
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return by, nil
}
