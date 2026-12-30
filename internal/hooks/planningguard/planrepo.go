package planningguard

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// PlanRepoWriteDetail is the detail a file write in the clone of the plan repo is denied with.
const PlanRepoWriteDetail = "in the clone of the plan repo, file writes are allowed only on the Markdown body beside an existing record, such as plans/<MM-yyyy>/<slug>/tickets/<id>.md; change records with agi run query."

// PlanRepoSettingsDetail is the detail a call is denied with when the plan repo it would work on is not
// the committed one.
const PlanRepoSettingsDetail = ".plans/settings.json names the plan repo: planning may not change it on a machine that has a plan repo, and works only on the plan repo that the last commit names, in a file that is not a link."

// connected is the managed clone of the repository of cwd, nil when it names no plan repo or its
// settings cannot be used, which agi itself then reports. detail refuses a plan repo that the commit
// checked out does not name: else a session could connect the repository to any plan repo with a clone
// on this machine. agi reads the file after the guard did, so planningAllowed also refuses every write
// of it, and a link, whose target planning could write, is refused here.
func (g *Guard) connected(cwd string) (clone *planrepo.Clone, detail string) {
	if !g.hasClones() {
		return nil, ""
	}
	root := g.RepoRoot(cwd)
	if st, err := os.Lstat(filepath.Join(root, PlansDir, "settings.json")); err == nil && !st.Mode().IsRegular() && !st.IsDir() {
		return nil, PlanRepoSettingsDetail
	}
	clone, err := planrepo.Find(g.host.DataDir(), root)
	if err != nil || clone == nil {
		return nil, ""
	}
	text, err := g.Git(root, "cat-file", "blob", "HEAD:.plans/settings.json")
	if err != nil {
		return nil, PlanRepoSettingsDetail
	}
	if committed, err := planrepo.FindIn(g.host.DataDir(), []byte(text)); err != nil || committed == nil || committed.Home != clone.Home {
		return nil, PlanRepoSettingsDetail
	}
	return clone, ""
}

// hasClones reports whether agi keeps the clone of any plan repo on this machine.
func (g *Guard) hasClones() bool {
	if g.host.DataDir == nil {
		return false
	}
	_, err := os.Lstat(planrepo.ReposDir(g.host.DataDir()))
	return err == nil
}

// inManagedClone reports whether path lies in the folder of agi's clones of plan repos, whose own
// .plans, unlike that of a code repo, is nothing planning may write.
func (g *Guard) inManagedClone(path string) bool {
	if g.host.DataDir == nil {
		return false
	}
	_, inside := g.Rel(planrepo.ReposDir(g.host.DataDir()), path, path)
	return inside
}

// CloneOf returns the clone of the plan repo that the repository of cwd is connected to when path lies in it. Else
// detail says why path may not be written.
func (g *Guard) CloneOf(path, cwd string) (clone *planrepo.Clone, detail string) {
	if g.host.DataDir == nil {
		return nil, FileWriteDetail
	}
	here, ok := windowsPath(cwd)
	if !ok {
		return nil, FileWriteDetail
	}
	if rel, ok := g.Rel(filepath.Join(g.RepoRoot(here), PlansDir), path, cwd); ok && strings.EqualFold(rel, "settings.json") {
		return nil, PlanRepoSettingsDetail
	}
	clone, detail = g.connected(here)
	if detail != "" && g.inManagedClone(g.resolve(here, path)) {
		return nil, detail
	}
	if detail != "" || clone == nil || clone.Check() != nil {
		return nil, FileWriteDetail
	}
	if _, inside := g.Rel(clone.Root, path, cwd); !inside {
		return nil, FileWriteDetail
	}
	return clone, ""
}

// PageOf returns the name of the Markdown file directly in dir, a folder of the clone, that path names, or "" when it
// names none. there is whether that file exists: a file tool may change a page, and only a command of agi makes one, which
// tells git about it.
func (g *Guard) PageOf(dir, path, cwd string) (name string, there bool) {
	rel, ok := g.Rel(dir, path, cwd)
	if !ok || filepath.Base(rel) != rel || strings.HasPrefix(rel, ".") || !markdown(rel) || !markdown(path) {
		return "", false
	}
	st, err := os.Lstat(filepath.Join(dir, rel))
	return rel, err == nil && st.Mode().IsRegular()
}

// markdown reports whether path names a .md file, in any letter case.
func markdown(path string) bool { return strings.HasSuffix(strings.ToLower(path), ".md") }

// OwnPlanRepo reports whether agi, run in the folder dir, works on the plan repo that the repository in which the Bash
// call starts names in its last commit, and not on the one of a repository that a cd leads to.
func (g *Guard) OwnPlanRepo(dir string) bool {
	in := func(dir string) (*planrepo.Clone, bool) {
		here, ok := windowsPath(dir)
		if !ok || here == "" {
			return nil, false
		}
		clone, detail := g.connected(here)
		return clone, detail == ""
	}
	start, known := in(g.start)
	clone, ok := in(dir)
	return ok && known && (clone == nil && start == nil || clone != nil && start != nil && clone.Home == start.Home)
}

// planRepoBody is Policy.File: a repository connected to a plan repo keeps its plans in agi's clone of
// it, where a file tool may write the Markdown body of a record that exists, and nothing else. Commands
// need no exception: agi run query and agi run plan find the clone by themselves, with the same
// planrepo.Find, and no other command may write there.
func planRepoBody(g *Guard, path, cwd string) string {
	clone, detail := g.CloneOf(path, cwd)
	if detail != "" {
		return detail
	}
	// Rel follows links, so rel is where the write really lands.
	rel, inside := g.Rel(clone.Plans, path, cwd)
	if !inside || hasGitPart(path) || hasGitPart(rel) {
		return PlanRepoWriteDetail
	}
	record, ok := planrepo.BodyRecord(filepath.ToSlash(rel))
	if !ok {
		return PlanRepoWriteDetail
	}
	plans, ok := g.realOf(clone.Plans)
	if !ok {
		return PlanRepoWriteDetail
	}
	if st, err := os.Lstat(filepath.Join(plans, filepath.FromSlash(record))); err != nil || !st.Mode().IsRegular() {
		return PlanRepoWriteDetail
	}
	return ""
}
