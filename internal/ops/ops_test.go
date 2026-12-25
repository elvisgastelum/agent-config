package ops

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/textedit"
)

// newEngine builds an Engine whose state lives under a temp home.
func newEngine(t *testing.T) (*Engine, string) {
	t.Helper()
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	n := 0
	return &Engine{
		Paths:   p,
		Version: "9.9.9",
		Now: func() time.Time {
			n++
			return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).Add(time.Duration(n) * time.Second)
		},
	}, home
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func fileOp(path, content string) manifest.Op {
	return manifest.Op{Kind: manifest.KindFile, Runtime: "codex", Component: "skill", Path: path, Label: "skill", Content: content}
}

func blockOp(path, content string) manifest.Op {
	return manifest.Op{Kind: manifest.KindBlock, Runtime: "claude", Component: "instructions", Path: path, Label: "block", Content: content}
}

func fmOp(path, key, value string) manifest.Op {
	return manifest.Op{Kind: manifest.KindFrontmatter, Runtime: "claude", Component: "agents", Path: path, Label: "fm", Key: key, FrontmatterValue: value}
}

func mustPlan(t *testing.T, e *Engine, op manifest.Op, rec *manifest.Record) Planned {
	t.Helper()
	p, err := e.PlanOp(op, rec)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func apply(t *testing.T, e *Engine, ops ...manifest.Op) ApplyResult {
	t.Helper()
	m, err := manifest.Load(e.Paths.StatePaths().Manifest)
	if err != nil {
		t.Fatal(err)
	}
	set := newRecordSet(m.Records)
	var plan []Planned
	for _, op := range ops {
		plan = append(plan, mustPlan(t, e, op, set.get(manifest.OpKey(op))))
	}
	res, err := e.ApplyPlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) > 0 {
		t.Fatalf("errors: %+v", res.Errors)
	}
	return res
}

func records(t *testing.T, e *Engine) []*manifest.Record {
	t.Helper()
	m, err := manifest.Load(e.Paths.StatePaths().Manifest)
	if err != nil {
		t.Fatal(err)
	}
	return m.Records
}

func TestPlanFile(t *testing.T) {
	e, home := newEngine(t)
	path := filepath.Join(home, "a", "f.md")
	op := fileOp(path, "new\n")

	if p := mustPlan(t, e, op, nil); p.Action != ActionCreate || p.Reason != "" {
		t.Errorf("missing file: %+v", p)
	}
	put(t, path, "new\n")
	if p := mustPlan(t, e, op, nil); p.Action != ActionUnchanged {
		t.Errorf("same content: %+v", p)
	}
	put(t, path, "old\n")
	if p := mustPlan(t, e, op, nil); p.Action != ActionUpdate || p.Reason != "" {
		t.Errorf("different, unrecorded: %+v", p)
	}
	rec := &manifest.Record{Sha: strPtr(Sha256("written\n"))}
	want := "edited since install; your copy will be backed up"
	if p := mustPlan(t, e, op, rec); p.Action != ActionUpdate || p.Reason != want {
		t.Errorf("edited since install: %+v", p)
	}
	rec = &manifest.Record{Sha: strPtr(Sha256("old\n"))}
	if p := mustPlan(t, e, op, rec); p.Action != ActionUpdate || p.Reason != "" {
		t.Errorf("untouched since install: %+v", p)
	}
}

func TestPlanBlock(t *testing.T) {
	e, home := newEngine(t)
	path := filepath.Join(home, "AGENTS.md")
	op := blockOp(path, "hello")

	if p := mustPlan(t, e, op, nil); p.Action != ActionCreate {
		t.Errorf("missing: %+v", p)
	}
	put(t, path, "mine\n")
	if p := mustPlan(t, e, op, nil); p.Action != ActionUpdate {
		t.Errorf("no block: %+v", p)
	}
	put(t, path, textedit.WithBlock("mine\n", "hello", nil))
	if p := mustPlan(t, e, op, nil); p.Action != ActionUnchanged {
		t.Errorf("same block: %+v", p)
	}
	op.Content = "changed"
	if p := mustPlan(t, e, op, nil); p.Action != ActionUpdate {
		t.Errorf("changed block: %+v", p)
	}

	put(t, path, "[tool]\nx = 1\n")
	op = blockOp(path, "[tool]\ny = 2")
	op.Conflict = "[tool]"
	p := mustPlan(t, e, op, nil)
	if p.Action != ActionSkip || p.Reason != "already configured ([tool])" {
		t.Errorf("conflict: %+v", p)
	}
	// An existing block wins over the conflict line.
	put(t, path, "[tool]\n"+textedit.WithBlock("", "[tool]\ny = 2", nil))
	if p := mustPlan(t, e, op, nil); p.Action != ActionUnchanged {
		t.Errorf("conflict with block: %+v", p)
	}
}

func TestPlanFrontmatter(t *testing.T) {
	e, home := newEngine(t)
	path := filepath.Join(home, "agent.md")
	op := fmOp(path, "model", "haiku")
	op.RequireFile = true

	if p := mustPlan(t, e, op, nil); p.Action != ActionSkip || p.Reason != "not installed" {
		t.Errorf("missing: %+v", p)
	}
	put(t, path, "no fences\n")
	if p := mustPlan(t, e, op, nil); p.Action != ActionSkip || p.Reason != "no frontmatter" {
		t.Errorf("no frontmatter: %+v", p)
	}
	put(t, path, "---\nname: x\n---\nbody\n")
	if p := mustPlan(t, e, op, nil); p.Action != ActionUpdate {
		t.Errorf("key absent: %+v", p)
	}
	put(t, path, "---\nmodel: \"haiku\"\n---\nbody\n")
	if p := mustPlan(t, e, op, nil); p.Action != ActionUnchanged {
		t.Errorf("same value: %+v", p)
	}
	put(t, path, "---\nmodel: sonnet\n---\n")
	if p := mustPlan(t, e, op, nil); p.Action != ActionUpdate {
		t.Errorf("other value: %+v", p)
	}
}

func TestPlanUnsupportedKind(t *testing.T) {
	e, home := newEngine(t)
	_, err := e.PlanOp(manifest.Op{Kind: "nope", Path: filepath.Join(home, "x.json")}, nil)
	if err == nil || err.Error() != `unsupported op kind "nope"` {
		t.Errorf("err = %v", err)
	}
}

func TestPlanRemoval(t *testing.T) {
	r := &manifest.Record{Kind: manifest.KindFile, Runtime: "codex", Component: "skill", Path: "/p", Label: "l", Item: strPtr("kaneo@user")}
	p := PlanRemoval(r)
	if p.Action != ActionRemove || p.Reason != "no longer part of the configuration" || p.Record != r ||
		p.Op.Item != "kaneo@user" || p.Op.Path != "/p" || p.Op.Kind != manifest.KindFile {
		t.Errorf("planned = %+v", p)
	}
}

func TestAtomicWriteKeepsModeAndExecBit(t *testing.T) {
	e, home := newEngine(t)
	priv := filepath.Join(home, "private.txt")
	put(t, priv, "old")
	if err := os.Chmod(priv, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.writeAtomic(priv, "new", false); err != nil {
		t.Fatal(err)
	}
	// Windows has no POSIX permission bits, so the mode assertions are skipped there.
	posixModes := runtime.GOOS != "windows"
	if st, _ := os.Stat(priv); posixModes && st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", st.Mode().Perm())
	}

	run := filepath.Join(home, "bin", "run.sh")
	if err := e.writeAtomic(run, "#!/bin/sh\n", true); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(run); posixModes && st.Mode().Perm()&0o111 != 0o111 {
		t.Errorf("new exec mode = %v", st.Mode().Perm())
	}
	// A rewrite without the flag keeps the bit; a private executable keeps its other bits.
	if err := os.Chmod(run, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := e.writeAtomic(run, "again\n", false); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(run); posixModes && st.Mode().Perm() != 0o750 {
		t.Errorf("kept mode = %v", st.Mode().Perm())
	}
	if _, err := os.Stat(run + ".agent-config-tmp"); err == nil {
		t.Error("temp file left behind")
	}
}

func TestApplyFileExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits")
	}
	e, home := newEngine(t)
	path := filepath.Join(home, "hook.sh")
	op := fileOp(path, "#!/bin/sh\n")
	op.Executable = true
	apply(t, e, op)
	if st, _ := os.Stat(path); st.Mode().Perm()&0o111 != 0o111 {
		t.Errorf("mode = %v", st.Mode().Perm())
	}
	// Unchanged content still fixes a lost exec bit.
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	apply(t, e, op)
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o755 {
		t.Errorf("mode after unchanged = %v", st.Mode().Perm())
	}
}

func TestWriteThroughSymlinkedDotfile(t *testing.T) {
	e, home := newEngine(t)
	real := filepath.Join(home, "dotfiles", "AGENTS.md")
	put(t, real, "mine\n")
	link := filepath.Join(home, ".codex", "AGENTS.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	apply(t, e, blockOp(link, "hello"))
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link replaced: %v %v", st, err)
	}
	if got := read(t, real); !strings.Contains(got, "hello") || !strings.HasPrefix(got, "mine\n") {
		t.Errorf("real = %q", got)
	}
}

func TestBackupBeforeFirstChangeAndSecondBackupNote(t *testing.T) {
	e, home := newEngine(t)
	path := filepath.Join(home, "skill", "SKILL.md")
	put(t, path, "theirs\n")

	res := apply(t, e, fileOp(path, "ours\n"))
	recs := records(t, e)
	if len(recs) != 1 || !truthy(recs[0].Backup) {
		t.Fatalf("records = %+v", recs)
	}
	if got := read(t, *recs[0].Backup); got != "theirs\n" {
		t.Errorf("backup = %q", got)
	}
	if len(res.Notes) != 0 {
		t.Errorf("notes = %v", res.Notes)
	}
	if recs[0].Version == nil || *recs[0].Version != "9.9.9" {
		t.Errorf("version = %v", recs[0].Version)
	}

	put(t, path, "edited\n")
	op := fileOp(path, "ours v2\n")
	p := mustPlan(t, e, op, recs[0])
	if p.Reason != "edited since install; your copy will be backed up" {
		t.Errorf("reason = %q", p.Reason)
	}
	res = apply(t, e, op)
	if len(res.Notes) != 1 || !strings.HasPrefix(res.Notes[0], path+" was edited since install; your copy was saved to ") {
		t.Fatalf("notes = %v", res.Notes)
	}
	saved := strings.TrimPrefix(res.Notes[0], path+" was edited since install; your copy was saved to ")
	if got := read(t, saved); got != "edited\n" {
		t.Errorf("second backup = %q", got)
	}
	if got := read(t, path); got != "ours v2\n" {
		t.Errorf("file = %q", got)
	}
	// The first backup stays the one recorded.
	if r := records(t, e)[0]; *r.Backup != *recs[0].Backup {
		t.Errorf("backup changed to %s", *r.Backup)
	}
}

func TestFrontmatterPrevRecordedAndRestored(t *testing.T) {
	e, home := newEngine(t)
	path := filepath.Join(home, "agent.md")
	put(t, path, "---\nname: x\nmodel: 'sonnet'\n---\nbody\n")
	apply(t, e, fmOp(path, "model", "haiku"))
	if got := read(t, path); got != "---\nname: x\nmodel: haiku\n---\nbody\n" {
		t.Fatalf("file = %q", got)
	}
	rec := records(t, e)[0]
	if rec.Prev == nil || !rec.Prev.Present || rec.Prev.Value == nil || rec.Prev.Value.Str != "'sonnet'" {
		t.Fatalf("prev = %+v", rec.Prev)
	}
	if state, _ := e.RecordState(rec); state != StateOK {
		t.Errorf("state = %v", state)
	}

	res, err := e.Uninstall(func(*manifest.Record) bool { return true }, false)
	if err != nil || len(res) != 1 || res[0].Outcome != UndoRestored {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if got := read(t, path); got != "---\nname: x\nmodel: 'sonnet'\n---\nbody\n" {
		t.Errorf("restored = %q", got)
	}

	// A key that was absent is removed again; prev.value stays absent.
	put(t, path, "---\nname: x\n---\nbody\n")
	apply(t, e, fmOp(path, "model", "haiku"))
	rec = records(t, e)[0]
	if rec.Prev == nil || rec.Prev.Present || rec.Prev.Value != nil {
		t.Fatalf("prev = %+v", rec.Prev)
	}
	res, err = e.Uninstall(func(*manifest.Record) bool { return true }, false)
	if err != nil || res[0].Outcome != UndoRemoved {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if got := read(t, path); got != "---\nname: x\n---\nbody\n" {
		t.Errorf("restored = %q", got)
	}
}

func TestFrontmatterChangedIsKept(t *testing.T) {
	e, home := newEngine(t)
	path := filepath.Join(home, "agent.md")
	put(t, path, "---\nmodel: sonnet\n---\n")
	apply(t, e, fmOp(path, "model", "haiku"))
	put(t, path, "---\nmodel: opus\n---\n")
	rec := records(t, e)[0]
	if state, _ := e.RecordState(rec); state != StateDrifted {
		t.Errorf("state = %v", state)
	}
	res, err := e.Uninstall(func(*manifest.Record) bool { return true }, false)
	if err != nil || res[0].Outcome != UndoKeptModified ||
		res[0].Note != "value changed since install (gentle-ai sync?); left as is" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if len(records(t, e)) != 1 {
		t.Error("kept record dropped")
	}
	res, err = e.Uninstall(func(*manifest.Record) bool { return true }, true)
	if err != nil || res[0].Outcome != UndoRestored {
		t.Fatalf("forced res = %+v err = %v", res, err)
	}
}

func TestUninstallRestoresRemovesAndKeepsModified(t *testing.T) {
	e, home := newEngine(t)
	restored := filepath.Join(home, ".c", "restored.md")
	removed := filepath.Join(home, ".c", "deep", "removed.md")
	modified := filepath.Join(home, ".c", "modified.md")
	block := filepath.Join(home, ".c", "AGENTS.md")
	put(t, restored, "theirs\n")
	put(t, block, "mine")
	apply(t, e,
		fileOp(restored, "ours\n"),
		fileOp(removed, "ours\n"),
		fileOp(modified, "ours\n"),
		blockOp(block, "hello"),
	)
	put(t, modified, "user edit\n")

	if s, _ := e.RecordState(records(t, e)[0]); s != StateOK {
		t.Errorf("state = %v", s)
	}
	if s, _ := e.RecordState(records(t, e)[2]); s != StateDrifted {
		t.Errorf("state = %v", s)
	}

	res, err := e.Uninstall(func(*manifest.Record) bool { return true }, false)
	if err != nil {
		t.Fatal(err)
	}
	outcomes := map[string]UndoResult{}
	for _, r := range res {
		outcomes[r.Record.Path] = r
	}
	if r := outcomes[restored]; r.Outcome != UndoRestored || !strings.HasPrefix(r.Note, "restored from ") {
		t.Errorf("restored = %+v", r)
	}
	if got := read(t, restored); got != "theirs\n" {
		t.Errorf("restored content = %q", got)
	}
	if r := outcomes[removed]; r.Outcome != UndoRemoved {
		t.Errorf("removed = %+v", r)
	}
	if _, err := os.Stat(removed); err == nil {
		t.Error("removed file still there")
	}
	if _, err := os.Stat(filepath.Dir(removed)); err == nil {
		t.Error("created folder not pruned")
	}
	if r := outcomes[modified]; r.Outcome != UndoKeptModified || r.Note != "changed since install; re-run with --force to remove" {
		t.Errorf("modified = %+v", r)
	}
	if got := read(t, modified); got != "user edit\n" {
		t.Errorf("modified content = %q", got)
	}
	if r := outcomes[block]; r.Outcome != UndoRemoved {
		t.Errorf("block = %+v", r)
	}
	if got := read(t, block); got != "mine" {
		t.Errorf("block file = %q", got)
	}
	if recs := records(t, e); len(recs) != 1 || recs[0].Path != modified {
		t.Errorf("remaining = %+v", recs)
	}

	// Gone targets are reported as such.
	if err := os.Remove(modified); err != nil {
		t.Fatal(err)
	}
	res, err = e.Uninstall(func(*manifest.Record) bool { return true }, false)
	if err != nil || len(res) != 1 || res[0].Outcome != UndoAlreadyGone {
		t.Errorf("gone = %+v err = %v", res, err)
	}
}

func TestUninstallUnsupportedKindChangesNothing(t *testing.T) {
	e, home := newEngine(t)
	future := filepath.Join(home, ".c", "future.md")
	file := filepath.Join(home, ".c", "file.md")
	apply(t, e, fileOp(future, "ours\n"), fileOp(file, "ours\n"))
	state := e.Paths.StatePaths().Manifest
	m, err := manifest.Load(state)
	if err != nil {
		t.Fatal(err)
	}
	// The newest record is undone first, so the unsupported one is the older.
	m.Records[0].Kind = "future-kind"
	if err := manifest.Save(state, m); err != nil {
		t.Fatal(err)
	}
	before := read(t, state)

	want := "cannot uninstall skill (" + future + `): this version does not support its kind "future-kind"; update agent-config and try again`
	for _, force := range []bool{false, true} {
		res, err := e.Uninstall(func(*manifest.Record) bool { return true }, force)
		if err == nil || err.Error() != want || len(res) != 0 {
			t.Errorf("force %v: res = %+v err = %v", force, res, err)
		}
		if read(t, file) != "ours\n" || read(t, state) != before {
			t.Errorf("force %v: state changed", force)
		}
	}
}

func TestBlockCreatedFileRemovedOnUninstall(t *testing.T) {
	e, home := newEngine(t)
	path := filepath.Join(home, "new", "AGENTS.md")
	apply(t, e, blockOp(path, "hello"))
	rec := records(t, e)[0]
	if rec.CreatedFile == nil || !*rec.CreatedFile || rec.TrailingNewline == nil || !*rec.TrailingNewline {
		t.Fatalf("record = %+v", rec)
	}
	if s, _ := e.RecordState(rec); s != StateOK {
		t.Errorf("state = %v", s)
	}
	if _, err := e.Uninstall(func(*manifest.Record) bool { return true }, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("created file kept")
	}
	if _, err := os.Stat(filepath.Dir(path)); err == nil {
		t.Error("created folder kept")
	}
}

func TestDanglingLinkReplacedAndRestored(t *testing.T) {
	e, home := newEngine(t)
	skills := filepath.Join(home, ".codex", "skills")
	put(t, filepath.Join(skills, "keep.txt"), "x")
	link := filepath.Join(skills, "kaneo")
	gone := filepath.Join(home, "gone")
	if err := os.Symlink(gone, link); err != nil {
		t.Fatal(err)
	}
	op := fileOp(filepath.Join(link, "SKILL.md"), "x\n")
	p := mustPlan(t, e, op, nil)
	if p.Action != ActionCreate || p.Reason != "replaces a broken symlink at "+link {
		t.Fatalf("planned = %+v", p)
	}
	apply(t, e, op)
	if st, err := os.Lstat(link); err != nil || !st.IsDir() {
		t.Fatalf("link not replaced by a folder: %v %v", st, err)
	}
	rec := records(t, e)[0]
	if len(rec.ReplacedLinks) != 1 || rec.ReplacedLinks[0].Path != link || rec.ReplacedLinks[0].Target != gone {
		t.Fatalf("replacedLinks = %+v", rec.ReplacedLinks)
	}
	if _, err := e.Uninstall(func(*manifest.Record) bool { return true }, false); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(link); err != nil || got != gone {
		t.Errorf("link not restored: %q %v", got, err)
	}
}

func TestDanglingLinkHandedToSibling(t *testing.T) {
	e, home := newEngine(t)
	link := filepath.Join(home, ".codex", "skills", "kaneo")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(home, "gone")
	if err := os.Symlink(gone, link); err != nil {
		t.Fatal(err)
	}
	a := fileOp(filepath.Join(link, "a.md"), "a\n")
	b := fileOp(filepath.Join(link, "b.md"), "b\n")
	apply(t, e, a, b)
	first := a.Path
	// Undo only the first: the folder still holds the second, so the link moves to it.
	res, err := e.Uninstall(func(r *manifest.Record) bool { return r.Path == first }, false)
	if err != nil || len(res) != 1 || res[0].Note != "" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	recs := records(t, e)
	if len(recs) != 1 || len(recs[0].ReplacedLinks) != 1 || recs[0].ReplacedLinks[0].Path != link {
		t.Fatalf("remaining = %+v", recs)
	}
	if _, err := e.Uninstall(func(*manifest.Record) bool { return true }, false); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(link); err != nil || got != gone {
		t.Errorf("link not restored: %q %v", got, err)
	}
}

func TestRemovalPlanNotes(t *testing.T) {
	e, home := newEngine(t)
	path := filepath.Join(home, "f.md")
	put(t, path, "theirs\n")
	apply(t, e, fileOp(path, "ours\n"))
	rec := records(t, e)[0]
	put(t, path, "edited\n")
	res, err := e.ApplyPlan([]Planned{PlanRemoval(rec)})
	if err != nil || len(res.Errors) != 0 || len(res.Applied) != 1 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	want := path + " was left as you changed it and is no longer managed; your original is saved at " + *rec.Backup
	if len(res.Notes) != 1 || res.Notes[0] != want {
		t.Errorf("notes = %v", res.Notes)
	}
	if len(records(t, e)) != 0 {
		t.Error("record kept")
	}
}

func TestSkipKeepsRecordAndVersion(t *testing.T) {
	e, home := newEngine(t)
	path := filepath.Join(home, "agent.md")
	put(t, path, "---\nmodel: sonnet\n---\n")
	apply(t, e, fmOp(path, "model", "haiku"))
	e.Version = "10.0.0"
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// The file is gone, so the op is skipped and the record keeps the older version.
	res := apply(t, e, fmOp(path, "model", "haiku"))
	if res.Applied[0].Action != ActionSkip {
		t.Fatalf("applied = %+v", res.Applied)
	}
	if v := records(t, e)[0].Version; v == nil || *v != "9.9.9" {
		t.Errorf("version = %v", v)
	}
}

// A re-apply with nothing to change stamps the version on the records it confirms, and only those.
func TestConfirmPlan(t *testing.T) {
	e, home := newEngine(t)
	same := filepath.Join(home, "same.md")
	skipped := filepath.Join(home, "agent.md")
	absent := filepath.Join(home, "absent.md")
	users := filepath.Join(home, "users.md")
	put(t, skipped, "---\nmodel: sonnet\n---\n")
	apply(t, e, fileOp(same, "ours\n"), fmOp(skipped, "model", "haiku"), fileOp(absent, "ours\n"))
	before := records(t, e)
	if err := os.Remove(skipped); err != nil {
		t.Fatal(err)
	}
	// Identical to what would be written, but the user's own file.
	put(t, users, "ours\n")
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(same, old, old); err != nil {
		t.Fatal(err)
	}

	e.Version = "10.0.0"
	plan := []Planned{
		mustPlan(t, e, fileOp(same, "ours\n"), before[0]),
		mustPlan(t, e, fmOp(skipped, "model", "haiku"), before[1]),
		mustPlan(t, e, fileOp(users, "ours\n"), nil),
	}
	if plan[0].Action != ActionUnchanged || plan[1].Action != ActionSkip || plan[2].Action != ActionUnchanged {
		t.Fatalf("plan = %+v", plan)
	}
	if err := e.ConfirmPlan(plan); err != nil {
		t.Fatal(err)
	}
	after := records(t, e)
	if len(after) != 3 {
		t.Fatalf("records = %+v", after)
	}
	want := *before[0]
	want.Version = strPtr("10.0.0")
	if !reflect.DeepEqual(*after[0], want) {
		t.Errorf("unchanged record = %+v, want %+v", *after[0], want)
	}
	if !reflect.DeepEqual(after[1:], before[1:]) {
		t.Errorf("skipped and unplanned records changed: %+v", after[1:])
	}
	if st, err := os.Stat(same); err != nil || !st.ModTime().Equal(old) || read(t, same) != "ours\n" {
		t.Errorf("target rewritten: %v %v", st, err)
	}

	// Nothing left to stamp: the manifest is not rewritten.
	file := e.Paths.StatePaths().Manifest
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	if err := e.ConfirmPlan(plan); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(file); err != nil || !st.ModTime().Equal(old) {
		t.Errorf("manifest rewritten: %v %v", st, err)
	}

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := e.ConfirmPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("manifest created: %v", err)
	}
}

// teammate applies ops as version 10.0.0 with its own home: what a git pull then brings in.
func teammate(t *testing.T, ops ...manifest.Op) {
	t.Helper()
	other, _ := newEngine(t)
	other.Version = "10.0.0"
	apply(t, other, ops...)
}

// itemOps gives ops the same item, as one catalog entry installs them.
func itemOps(ops ...manifest.Op) []manifest.Op {
	for i := range ops {
		ops[i].Item = "item@project"
	}
	return ops
}

// A teammate's newer version wrote the project files that a pull brought in. The records take over
// what is there now, the same with and without another change in the plan, and an uninstall still
// gives back what was there before the install.
func TestConfirmPlanPulledContent(t *testing.T) {
	e, _ := newEngine(t)
	project := t.TempDir()
	in := func(name string) string { return filepath.Join(project, name) }
	put(t, in("replaced.md"), "user's own\n")
	put(t, in("agent.md"), "---\nmodel: sonnet\n---\n")
	put(t, in("CLAUDE.md"), "notes\n")
	put(t, in("settings.json"), "{\n  \"model\": \"mine\"\n}\n")
	item := func(v string) []manifest.Op {
		return itemOps(
			fileOp(in("skills/new.md"), "body "+v+"\n"),
			fileOp(in("replaced.md"), "body "+v+"\n"),
			fmOp(in("agent.md"), "model", "model-"+v),
			blockOp(in("CLAUDE.md"), "block "+v+"\n"),
			setOp(t, in("settings.json"), []string{"model"}, `"`+v+`"`),
			setOp(t, in("settings.json"), []string{"env", "A"}, `"`+v+`"`),
			hookOp(in("settings.json"), "Read", "guard"),
			setOp(t, in("created/settings.json"), []string{"env", "A"}, `"`+v+`"`),
		)
	}
	apply(t, e, item("old")...)
	before := records(t, e)
	teammate(t, item("new")...)
	pulled := map[string]string{}
	for _, r := range before {
		pulled[r.Path] = read(t, r.Path)
	}

	e.Version = "10.0.0"
	var plan []Planned
	drifted := 0
	for i, op := range item("new") {
		if state, err := e.RecordState(before[i]); err != nil {
			t.Fatal(err)
		} else if state == StateDrifted {
			drifted++
		}
		plan = append(plan, mustPlan(t, e, op, before[i]))
		if plan[i].Action != ActionUnchanged {
			t.Fatalf("plan = %+v", plan[i])
		}
	}
	if drifted != 6 {
		t.Fatalf("drifted before = %d", drifted)
	}

	file := e.Paths.StatePaths().Manifest
	old := read(t, file)
	if err := e.ConfirmPlan(plan); err != nil {
		t.Fatal(err)
	}
	confirmed := read(t, file)
	put(t, file, old)
	if _, err := e.ApplyPlan(plan); err != nil {
		t.Fatal(err)
	}
	if applied := read(t, file); applied != confirmed {
		t.Errorf("ConfirmPlan saved\n%s\nApplyPlan saved\n%s", confirmed, applied)
	}
	put(t, file, confirmed)

	for _, r := range records(t, e) {
		if state, err := e.RecordState(r); err != nil || state != StateOK {
			t.Errorf("%s %s = %s, %v", r.Kind, r.Path, state, err)
		}
	}
	for path, text := range pulled {
		if read(t, path) != text {
			t.Errorf("%s was written", path)
		}
	}

	for _, r := range uninstallAll(t, e, false) {
		if r.Outcome == UndoKeptModified {
			t.Errorf("kept %s %s", r.Record.Kind, r.Record.Path)
		}
	}
	for name, want := range map[string]string{
		"replaced.md": "user's own\n",
		"agent.md":    "---\nmodel: sonnet\n---\n",
		"CLAUDE.md":   "notes\n",
		// A value someone else wrote does not prove that agent-config created the file or object
		// around it here, so those stay, empty.
		"settings.json":         "{\n  \"model\": \"mine\",\n  \"env\": {\n  }\n}\n",
		"created/settings.json": "{\n  \"env\": {\n  }\n}\n",
	} {
		if got := read(t, in(name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if _, err := os.Stat(in("skills")); !os.IsNotExist(err) {
		t.Errorf("skills stayed: %v", err)
	}
}

// Taking over pulled content must not hide or remove what the user edited, before or after.
func TestConfirmPlanKeepsEditsVisible(t *testing.T) {
	e, _ := newEngine(t)
	project := t.TempDir()
	pulled, edited, settings := filepath.Join(project, "pulled.md"), filepath.Join(project, "edited.md"), filepath.Join(project, "settings.json")
	put(t, settings, "{}\n")
	set := func(key, v string) manifest.Op { return setOp(t, settings, []string{key}, `"`+v+`"`) }
	apply(t, e, fileOp(pulled, "old\n"), fileOp(edited, "old\n"), set("a", "old"), set("b", "old"))
	before := records(t, e)
	teammate(t, fileOp(pulled, "new\n"), set("a", "new"), set("b", "user's"))
	put(t, edited, "user's\n")

	plan := []Planned{
		mustPlan(t, e, fileOp(pulled, "new\n"), before[0]),
		mustPlan(t, e, fileOp(edited, "new\n"), before[1]),
		mustPlan(t, e, set("a", "new"), before[2]),
		mustPlan(t, e, set("b", "new"), before[3]),
	}
	if plan[1].Action != ActionUpdate || !strings.HasPrefix(plan[1].Reason, "edited since install") || plan[3].Action != ActionUpdate {
		t.Fatalf("plan = %+v", plan)
	}
	if err := e.ConfirmPlan(plan); err != nil {
		t.Fatal(err)
	}
	after := records(t, e)
	if !reflect.DeepEqual(after[1], before[1]) || !reflect.DeepEqual(after[3], before[3]) {
		t.Errorf("edited records changed: %+v %+v", after[1], after[3])
	}
	states := func() (out []RecordState) {
		for _, r := range records(t, e) {
			state, err := e.RecordState(r)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, state)
		}
		return out
	}
	if got := states(); !reflect.DeepEqual(got, []RecordState{StateOK, StateDrifted, StateOK, StateDrifted}) {
		t.Errorf("states = %v", got)
	}

	// An edit made after the take-over counts as one too.
	put(t, pulled, "user's\n")
	if got := states(); got[0] != StateDrifted {
		t.Errorf("edited after = %v", got)
	}
	uninstallAll(t, e, false)
	if read(t, pulled) != "user's\n" || read(t, edited) != "user's\n" || !strings.Contains(read(t, settings), "user's") {
		t.Error("an uninstall removed an edit")
	}
}

func TestIsDangling(t *testing.T) {
	_, home := newEngine(t)
	loop := filepath.Join(home, "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(home, "gone")
	if err := os.Symlink(filepath.Join(home, "nope"), gone); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, "file")
	put(t, file, "x")
	viaFile := filepath.Join(home, "via")
	if err := os.Symlink(filepath.Join(file, "child"), viaFile); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		loop: false, gone: true, viaFile: true, file: false, filepath.Join(home, "missing"): false,
	} {
		if got := isDangling(path); got != want {
			t.Errorf("isDangling(%s) = %v, want %v", path, got, want)
		}
	}
}

// failingEngine makes any write to a path containing "FAIL" fail as on a full disk.
func failingEngine(t *testing.T) (*Engine, string) {
	e, home := newEngine(t)
	e.writeFile = func(name string, data []byte, perm os.FileMode) error {
		if strings.Contains(name, "FAIL") {
			return errors.New("ENOSPC: no space left on device")
		}
		return os.WriteFile(name, data, perm)
	}
	return e, home
}

func TestFailedWritePutsBrokenSymlinkBack(t *testing.T) {
	e, home := failingEngine(t)
	skills := filepath.Join(home, ".codex", "skills")
	put(t, filepath.Join(skills, "keep.txt"), "x")
	link := filepath.Join(skills, "kaneo")
	if err := os.Symlink(filepath.Join(home, "gone"), link); err != nil {
		t.Fatal(err)
	}
	op := fileOp(filepath.Join(link, "FAIL.md"), "x\n")
	res, err := e.ApplyPlan([]Planned{{Op: op, Action: ActionCreate}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 1 || res.Errors[0].Err != "ENOSPC: no space left on device" || len(res.Applied) != 0 {
		t.Fatalf("res = %+v", res)
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("link not put back: %v %v", st, err)
	}
	if recs := records(t, e); len(recs) != 0 {
		t.Errorf("manifest = %+v", recs)
	}
}

func TestFailedWriteClearsFoldersBelowLink(t *testing.T) {
	e, home := failingEngine(t)
	skills := filepath.Join(home, ".codex", "skills")
	put(t, filepath.Join(skills, "keep.txt"), "x")
	link := filepath.Join(skills, "kaneo")
	if err := os.Symlink(filepath.Join(home, "gone"), link); err != nil {
		t.Fatal(err)
	}
	op := fileOp(filepath.Join(link, "deep", "er", "FAIL.md"), "x\n")
	res, err := e.ApplyPlan([]Planned{{Op: op, Action: ActionCreate}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 1 {
		t.Fatalf("res = %+v", res)
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("link not put back: %v %v", st, err)
	}
	if recs := records(t, e); len(recs) != 0 {
		t.Errorf("manifest = %+v", recs)
	}
}

func TestSha256(t *testing.T) {
	if got := Sha256("abc"); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("sha = %s", got)
	}
}

func TestUninstallStopsAtAnIOError(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder this user cannot write to")
	}
	e, home := newEngine(t)
	var paths []string
	var ops []manifest.Op
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		path := filepath.Join(home, name, "f.md")
		paths = append(paths, path)
		ops = append(ops, fileOp(path, "ours\n"))
	}
	apply(t, e, ops...)
	dir := filepath.Dir(paths[2])
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	filter := func(r *manifest.Record) bool { return r.Path != paths[0] && r.Path != paths[3] }

	res, err := e.Uninstall(filter, false)
	if err == nil {
		t.Fatal("no error")
	}
	if len(res) != 2 || res[0].Record.Path != paths[5] || res[1].Record.Path != paths[4] {
		t.Errorf("results = %+v", res)
	}
	var left []string
	for _, r := range records(t, e) {
		left = append(left, r.Path)
	}
	if !slices.Equal(left, paths[:4]) {
		t.Errorf("manifest = %v, want %v", left, paths[:4])
	}

	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Uninstall(func(*manifest.Record) bool { return true }, false); err != nil {
		t.Fatal(err)
	}
	if left := records(t, e); len(left) != 0 {
		t.Errorf("manifest = %+v", left)
	}
}
