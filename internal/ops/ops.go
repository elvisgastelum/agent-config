package ops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// Engine plans and applies ops against the state in Paths.
type Engine struct {
	// Paths locates the manifest, the backups and the legacy state folder.
	Paths paths.Paths
	// Now stamps backups; nil means time.Now.
	Now func() time.Time
	// Version is stamped on applied records; "" means version.Version.
	Version string

	// writeFile writes the temp file of an atomic write; nil means os.WriteFile. Tests use it
	// to simulate a full disk.
	writeFile func(name string, data []byte, perm os.FileMode) error
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Engine) version() string {
	if e.Version != "" {
		return e.Version
	}
	return version.Version
}

// Action says what applying a planned op does.
type Action string

// Planned actions.
const (
	ActionCreate    Action = "create"
	ActionUpdate    Action = "update"
	ActionUnchanged Action = "unchanged"
	ActionSkip      Action = "skip"
	ActionRemove    Action = "remove"
)

// Planned is an op with what applying it would do.
type Planned struct {
	Op     manifest.Op
	Action Action
	// Reason is empty when there is nothing to tell.
	Reason string
	// Record is, for a remove, the installed item to undo because the configuration no
	// longer produces it.
	Record *manifest.Record
}

// OpError is an op that failed to apply.
type OpError struct {
	Op  manifest.Op
	Err string
}

// ApplyResult is what ApplyPlan did.
type ApplyResult struct {
	Applied []Planned
	// Notes are things the user should know, such as where an edited file was backed up.
	Notes  []string
	Errors []OpError
}

// UndoOutcome is what undoing a record did.
type UndoOutcome string

// Undo outcomes.
const (
	UndoRemoved      UndoOutcome = "removed"
	UndoRestored     UndoOutcome = "restored"
	UndoKeptModified UndoOutcome = "kept-modified"
	UndoAlreadyGone  UndoOutcome = "already-gone"
)

// UndoResult is the outcome of undoing one record.
type UndoResult struct {
	Record  *manifest.Record
	Outcome UndoOutcome
	// Note is empty when there is nothing to tell.
	Note string
}

// RecordState compares a record with what is on disk.
type RecordState string

// Record states.
const (
	StateOK      RecordState = "ok"
	StateDrifted RecordState = "drifted"
	StateMissing RecordState = "missing"
	// StateUnknown is a record of a kind this version does not support, so it cannot be compared.
	// RecordState never returns it: it fails with ErrUnsupportedKind.
	StateUnknown RecordState = "unknown"
)

// writeCtx carries what a kind handler needs to write one op.
type writeCtx struct {
	planned  Planned
	existing *manifest.Record
	notes    *[]string
	// base holds the fields every record shares; the handler completes and returns it.
	base *manifest.Record
	// current is the target's text, nil when absent.
	current *string
	// createdFile is true when the file did not exist before agent-config.
	createdFile bool
}

func (w *writeCtx) note(s string) { *w.notes = append(*w.notes, s) }

// kindHandler holds the behaviour that differs per op kind.
type kindHandler interface {
	// plan decides the action for op; current is the target's text, nil when absent.
	plan(e *Engine, op manifest.Op, current *string, recorded *manifest.Record) (Planned, error)
	// write applies a non-skip op and returns its record.
	write(e *Engine, w *writeCtx) (*manifest.Record, error)
	// undo reverts a record whose target exists, with current its text.
	undo(e *Engine, r *manifest.Record, current string, force bool) (UndoResult, error)
	// state compares a record with its existing target, with current its text.
	state(e *Engine, r *manifest.Record, current string) (RecordState, error)
}

// handlers maps each op kind to its handler; each kind's file registers itself.
var handlers = map[manifest.Kind]kindHandler{}

// ErrUnsupportedKind is wrapped by the error for a record or op of a kind this version does not
// have, such as one a newer version wrote.
var ErrUnsupportedKind = errors.New("unsupported op kind")

func handlerFor(kind manifest.Kind) (kindHandler, error) {
	h, ok := handlers[kind]
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrUnsupportedKind, string(kind))
	}
	return h, nil
}

// PlanRemoval plans undoing an installed item that the current configuration no longer
// produces.
func PlanRemoval(r *manifest.Record) Planned {
	op := manifest.Op{
		Kind:      r.Kind,
		Runtime:   r.Runtime,
		Component: r.Component,
		Path:      r.Path,
		Label:     r.Label,
	}
	if truthy(r.Item) {
		op.Item = *r.Item
	}
	return Planned{Op: op, Action: ActionRemove, Reason: "no longer part of the configuration", Record: r}
}

// ---------------------------------------------------------------- plan

// PlanOp decides what applying op does, given the record already kept for it (nil if none).
func (e *Engine) PlanOp(op manifest.Op, recorded *manifest.Record) (Planned, error) {
	planned, err := e.planTarget(op, recorded)
	if err != nil {
		return Planned{}, err
	}
	if broken := danglingLinks(op.Path); len(broken) > 0 &&
		(planned.Action == ActionCreate || planned.Action == ActionUpdate) && planned.Reason == "" {
		planned.Reason = "replaces a broken symlink at " + broken[0]
	}
	return planned, nil
}

func (e *Engine) planTarget(op manifest.Op, recorded *manifest.Record) (Planned, error) {
	h, err := handlerFor(op.Kind)
	if err != nil {
		return Planned{}, err
	}
	return h.plan(e, op, readPtr(op.Path), recorded)
}

// ---------------------------------------------------------------- apply

// backupFile copies path into the backups folder and returns where.
func (e *Engine) backupFile(path string) (string, error) {
	return manifest.BackupFile(e.Paths.StatePaths().Backups, path, e.now())
}

// ApplyOp applies one planned op and returns the manifest record to keep for it. Notes
// collects what the user should know; it may be nil.
func (e *Engine) ApplyOp(p Planned, existing *manifest.Record, notes *[]string) (*manifest.Record, error) {
	if p.Action == ActionSkip {
		return existing, nil
	}
	if notes == nil {
		notes = &[]string{}
	}
	// Replaced before anything else, so the missing directories below are real ones to create.
	fresh, err := replaceDanglingLinks(p.Op.Path)
	if err != nil {
		return nil, err
	}
	var links []manifest.ReplacedLink
	if existing != nil {
		links = append(links, existing.ReplacedLinks...)
	}
	links = append(links, fresh...)
	rec, err := e.writeTarget(p, existing, notes, links)
	if err != nil {
		// Nothing was recorded, so put the links back now or they would be lost: first clear
		// what this write left in their place (a temp file, folders up to the link), deepest
		// first.
		_ = os.Remove(p.Op.Path + ".agent-config-tmp")
		for _, link := range fresh {
			for d := filepath.Dir(p.Op.Path); underLink(d, link.Path); d = filepath.Dir(d) {
				if syscall.Rmdir(d) != nil {
					break // Not created by this write, or holds something else.
				}
			}
			// Occupied: the error returned below still reports the failed write. A link above
			// the target held a directory. On Windows a link that cannot be made (no symlink
			// privilege) is reported with the write, so it is not lost silently.
			if lerr := restoreLink(link.Target, link.Path, link.Path != p.Op.Path); lerr != nil && retryFailedLinks {
				err = errors.Join(err, fmt.Errorf("could not restore the symlink %s -> %s: %w", link.Path, link.Target, lerr))
			}
		}
		return nil, err
	}
	return rec, nil
}

// orderWith is the member order of a record in src/ops.ts writeTarget: the shared fields that
// were set, a kind's own members, then version. A field set later (replacedLinks handed to an
// heir) is not listed, so it saves after version as in TypeScript.
func (w *writeCtx) orderWith(own ...string) []string {
	out := []string{"kind", "runtime", "component", "path", "label"}
	if w.base.Item != nil {
		out = append(out, "item")
	}
	if len(w.base.ReplacedLinks) > 0 {
		out = append(out, "replacedLinks")
	}
	out = append(out, "createdDirs")
	out = append(out, own...)
	return append(out, "version")
}

func (e *Engine) writeTarget(p Planned, existing *manifest.Record, notes *[]string, links []manifest.ReplacedLink) (*manifest.Record, error) {
	h, err := handlerFor(p.Op.Kind)
	if err != nil {
		return nil, err
	}
	op := p.Op
	base := &manifest.Record{
		Kind:      op.Kind,
		Runtime:   op.Runtime,
		Component: op.Component,
		Path:      op.Path,
		Label:     op.Label,
	}
	if op.Item != "" {
		base.Item = strPtr(op.Item)
	}
	if len(links) > 0 {
		base.ReplacedLinks = links
	}
	current := readPtr(op.Path)
	if existing != nil && existing.CreatedDirs != nil {
		base.CreatedDirs = existing.CreatedDirs
	} else {
		base.CreatedDirs = missingDirs(filepath.Dir(op.Path))
	}
	createdFile := current == nil
	if existing != nil && existing.CreatedFile != nil {
		createdFile = *existing.CreatedFile
	}
	return h.write(e, &writeCtx{
		planned:     p,
		existing:    existing,
		notes:       notes,
		base:        base,
		current:     current,
		createdFile: createdFile,
	})
}

// recordSet is the manifest's records keyed by what they edit. Like a JavaScript Map it
// keeps insertion order, and setting a key again keeps its position.
type recordSet struct {
	keys  []string
	byKey map[string]*manifest.Record
}

func newRecordSet(records []*manifest.Record) *recordSet {
	s := &recordSet{byKey: map[string]*manifest.Record{}}
	for _, r := range records {
		s.set(manifest.RecordKey(r), r)
	}
	return s
}

func (s *recordSet) get(key string) *manifest.Record { return s.byKey[key] }

func (s *recordSet) set(key string, r *manifest.Record) {
	if _, ok := s.byKey[key]; !ok {
		s.keys = append(s.keys, key)
	}
	s.byKey[key] = r
}

func (s *recordSet) delete(key string) {
	if _, ok := s.byKey[key]; !ok {
		return
	}
	delete(s.byKey, key)
	for i, k := range s.keys {
		if k == key {
			s.keys = append(s.keys[:i], s.keys[i+1:]...)
			break
		}
	}
}

func (s *recordSet) values() []*manifest.Record {
	out := make([]*manifest.Record, 0, len(s.keys))
	for _, k := range s.keys {
		out = append(out, s.byKey[k])
	}
	return out
}

func (e *Engine) save(records []*manifest.Record) error {
	return manifest.Save(e.Paths.StatePaths().Manifest, &manifest.Manifest{Records: records})
}

// ApplyPlan applies each planned op in order and saves the manifest after every one, so a
// crash midway still leaves an accurate manifest. An op that fails is reported in the result;
// the error is only for a manifest that cannot be loaded or saved.
func (e *Engine) ApplyPlan(plan []Planned) (ApplyResult, error) {
	file := e.Paths.StatePaths().Manifest
	m, err := manifest.Load(file)
	if err != nil {
		return ApplyResult{}, err
	}
	set := newRecordSet(m.Records)
	result := ApplyResult{}
	proof := readProofs(m.Records)
	proof.settlePlan(plan, set)
	swaps := hookSwaps(plan, set)
	deferred := map[int]bool{}
	for _, r := range swaps {
		deferred[r] = true
	}
	for i, planned := range plan {
		switch r, swap := swaps[i]; {
		case deferred[i]:
			continue // Applied together with the op that replaces it.
		case swap:
			e.applyHookSwap(plan[r], planned, set, proof, &result)
		case planned.Action == ActionRemove && planned.Record != nil:
			e.applyRemoval(planned, set, proof, &result)
		default:
			e.applyPlanned(planned, set, proof, &result)
		}
		if err := e.save(set.values()); err != nil {
			return result, err
		}
	}
	return result, nil
}

// ConfirmPlan brings the installed records that plan leaves unchanged up to date, for a plan with
// nothing to apply: this version would write what is already there. They get this version and, when
// someone else wrote the new content (a teammate whose re-apply came in with a git pull), its
// checksum or value, as ApplyPlan records them. It writes only the manifest, and only when a record
// differs. As in ApplyPlan, a skipped op keeps the version that wrote it. An unchanged op without a
// record gets none: the file is not agent-config's.
func (e *Engine) ConfirmPlan(plan []Planned) error {
	file := e.Paths.StatePaths().Manifest
	m, err := manifest.Load(file)
	if err != nil {
		return err
	}
	unchanged := map[string]manifest.Op{}
	for _, p := range plan {
		if p.Action == ActionUnchanged {
			unchanged[manifest.OpKey(p.Op)] = p.Op
		}
	}
	changed := false
	var stale []int // the records of m that name other content than the file has
	for i, r := range m.Records {
		op, ok := unchanged[manifest.RecordKey(r)]
		if !ok {
			continue
		}
		if r.Version == nil || *r.Version != e.version() {
			r.Version = strPtr(e.version())
			changed = true
		}
		// A record keeps the id that its item had when it was written until a plan confirms it.
		if old, scope, ok := strings.Cut(itemOf(r), "@"); ok && op.Item == config.RenamedItems[old]+"@"+scope {
			r.Item = strPtr(op.Item)
			changed = true
		}
		if otherContent(r, op) {
			stale = append(stale, i)
		}
	}
	if len(stale) > 0 {
		changed = true
		confirmContent(m.Records, stale, unchanged)
	}
	if !changed {
		return nil
	}
	return e.save(m.Records)
}

// otherContent reports whether r says agent-config wrote something else than op does. A block and a
// hook record only name what they wrote, so they have nothing to compare.
func otherContent(r *manifest.Record, op manifest.Op) bool {
	switch r.Kind {
	case manifest.KindFile:
		return r.Sha == nil || *r.Sha != Sha256(op.Content)
	case manifest.KindFrontmatter:
		return !isString(r.Value, op.FrontmatterValue)
	case manifest.KindJSONSet:
		return r.Value == nil || !jsonc.DeepEqual(r.Value, op.Value)
	}
	return false
}

// confirmContent records the content of the unchanged ops in the stale records. What the records
// say about before the install (backup, previous value) stays, so an uninstall still gives it back.
func confirmContent(records []*manifest.Record, stale []int, unchanged map[string]manifest.Op) {
	proof := readProofs(records)
	for _, i := range stale {
		r := records[i]
		op := unchanged[manifest.RecordKey(r)]
		switch r.Kind {
		case manifest.KindFile:
			r.Sha = strPtr(Sha256(op.Content))
		case manifest.KindFrontmatter:
			r.Value = jsonc.NewString(op.FrontmatterValue)
		case manifest.KindJSONSet:
			// As in settlePlan: another value may be in a file the user made again, so the record no
			// longer proves that agent-config created that file or its folder.
			proof.gone[r] = true
			r = proof.settle(r)
			r.CreatedFile = boolPtr(false)
			r.Value = op.Value
			records[i] = r
		}
	}
}

func (e *Engine) applyPlanned(planned Planned, set *recordSet, proof *proofs, result *ApplyResult) {
	key := manifest.OpKey(planned.Op)
	existing := set.get(key)
	if existing != nil && proof.gone[existing] && planned.Action != ActionSkip {
		again := *existing
		existing = &again
		existing.ExistingDepth = nil // found out again when writing
		addMissingDirs(existing)
	}
	before, had := readText(planned.Op.Path)
	record, err := e.ApplyOp(planned, existing, &result.Notes)
	if err != nil {
		result.Errors = append(result.Errors, OpError{Op: planned.Op, Err: err.Error()})
		return
	}
	after, ok := readText(planned.Op.Path)
	if existing != nil && existing.Kind == manifest.KindJSONHook && had && ok && before != after && !sameHookGroup(before, existing, after, record) {
		// The hook left its group, which may hold hooks of other records.
		handOver(existing, before, after, slices.DeleteFunc(slices.Clone(set.values()), func(o *manifest.Record) bool {
			return manifest.RecordKey(o) == key
		}))
	}
	// A skipped op wrote nothing, so its record keeps the version that did.
	if record != nil {
		if planned.Action != ActionSkip {
			record.Version = strPtr(e.version())
		}
		set.set(key, record)
	}
	if ok && had {
		dropErasedProof(planned.Op.Path, before, after, set.values())
	}
	result.Applied = append(result.Applied, planned)
}

// hookSwaps pairs a stale json-hook record with the op in the same plan that adds a new
// command for the same hook (same file, event, item, runtime and component), keyed by the
// op's index with the removal's index as value. Each removal and op pairs at most once.
//
// TypeScript removes the old hook in one write and adds the new one in a second, so a crash
// between them loses the hook. Applying a pair as one write that adds the new entry before
// removing the old one is an intentional difference (decision 2026-12-03, ticket RIG-21).
func hookSwaps(plan []Planned, set *recordSet) map[int]int {
	swaps := map[int]int{}
	used := map[int]bool{}
	for ri, rem := range plan {
		old := rem.Record
		if rem.Action != ActionRemove || old == nil || old.Kind != manifest.KindJSONHook ||
			old.Event == nil || old.Command == nil {
			continue
		}
		item := ""
		if old.Item != nil {
			item = *old.Item
		}
		for oi, p := range plan {
			op := p.Op
			if used[oi] || op.Kind != manifest.KindJSONHook ||
				(p.Action != ActionCreate && p.Action != ActionUpdate) ||
				op.Path != old.Path || op.Runtime != old.Runtime || op.Component != old.Component ||
				op.Item != item || op.Event != *old.Event || manifest.HookIdentity(op.Command, op.Args) == manifest.HookIdentity(*old.Command, old.Args) ||
				set.get(manifest.OpKey(op)) != nil {
				continue
			}
			swaps[oi] = ri
			used[oi] = true
			break
		}
	}
	return swaps
}

// applyHookSwap applies a pair from hookSwaps: the new hook is written in place of the old
// one in a single write, and its record carries what the old one recorded (hookCreated,
// createdFile, createdDirs, replacedLinks, prev). On failure nothing was written and the old
// record stays, so the hook is never lost. A file that is gone has nothing to keep, so the
// pair is then applied as TypeScript does: the removal, then the op.
func (e *Engine) applyHookSwap(removal, planned Planned, set *recordSet, proof *proofs, result *ApplyResult) {
	old := removal.Record
	if own := set.get(manifest.RecordKey(old)); own != nil {
		old = own
	}
	if !exists(planned.Op.Path) {
		e.applyRemoval(removal, set, proof, result)
		e.applyPlanned(planned, set, proof, result)
		return
	}
	before, _ := readText(old.Path)
	record, err := e.ApplyOp(planned, old, &result.Notes)
	if err != nil {
		result.Errors = append(result.Errors, OpError{Op: planned.Op, Err: err.Error()})
		return
	}
	record.Version = strPtr(e.version())
	set.delete(manifest.RecordKey(old))
	// The new hook inherits what the old one created, but may be in another group.
	after, ok := readText(old.Path)
	if ok && !sameHookGroup(before, old, after, record) {
		handOver(old, before, after, set.values())
	}
	set.set(manifest.OpKey(planned.Op), record)
	if ok {
		dropErasedProof(old.Path, before, after, set.values())
	}
	result.Applied = append(result.Applied, removal, planned)
}

func (e *Engine) applyRemoval(planned Planned, set *recordSet, proof *proofs, result *ApplyResult) {
	record := planned.Record
	// The set's copy also has what records undone earlier in this plan handed over to it.
	if own := set.get(manifest.RecordKey(record)); own != nil {
		record = own
	}
	res, err := e.undoAmong(record, set.values(), false)
	if err != nil {
		result.Errors = append(result.Errors, OpError{Op: planned.Op, Err: err.Error()})
		return
	}
	// Either way the configuration no longer produces it, so stop managing it; an item the
	// user changed is left as they have it instead of being offered again each run.
	set.delete(manifest.RecordKey(record))
	if res.Outcome == UndoKeptModified {
		// Its backup is no longer referenced, so say where the original is.
		note := record.Path + " was left as you changed it and is no longer managed"
		if truthy(record.Backup) {
			if original := manifest.ResolveBackup(e.Paths, *record.Backup); exists(original) {
				note += "; your original is saved at " + original
			}
		}
		result.Notes = append(result.Notes, note)
	} else {
		pruneCreatedDirs([]*manifest.Record{record})
		handOverDirs([]*manifest.Record{record}, set.values())
		failed := restoreLinks([]*manifest.Record{record}, set.values())
		for _, r := range failed.order {
			result.Notes = append(result.Notes, failed.notes[r])
		}
	}
	result.Applied = append(result.Applied, planned)
}

// ---------------------------------------------------------------- status

// RecordState compares a record with its target.
func (e *Engine) RecordState(r *manifest.Record) (RecordState, error) {
	current, ok := readText(r.Path)
	if !ok {
		return StateMissing, nil
	}
	h, err := handlerFor(r.Kind)
	if err != nil {
		return "", err
	}
	return h.state(e, r, current)
}

// ---------------------------------------------------------------- uninstall

// UndoRecord reverts one record, leaving the target alone when it no longer holds what
// agent-config wrote unless force is set.
func (e *Engine) UndoRecord(r *manifest.Record, force bool) (UndoResult, error) {
	current, ok := readText(r.Path)
	if !ok {
		return UndoResult{Record: r, Outcome: UndoAlreadyGone}, nil
	}
	h, err := handlerFor(r.Kind)
	if err != nil {
		return UndoResult{}, err
	}
	return h.undo(e, r, current, force)
}

// undoAmong is UndoRecord for a record that shares its file with others, those not undone yet: when
// the file stays, they take over what the record proves agent-config created in it.
func (e *Engine) undoAmong(r *manifest.Record, others []*manifest.Record, force bool) (UndoResult, error) {
	before, _ := readText(r.Path)
	own := r.CreatedFile
	if r.Kind == manifest.KindBlock && slices.ContainsFunc(others, func(o *manifest.Record) bool { return e.provesFile(o, r.Path) }) {
		// Only for this undo, to keep the user's blank lines: the record that proves it stays.
		r.CreatedFile = boolPtr(true)
	}
	res, err := e.UndoRecord(r, force)
	r.CreatedFile = own
	// Without agent-config's own change in it, the file may be another one than it created.
	if err == nil && (res.Outcome == UndoRemoved || res.Outcome == UndoRestored) {
		if after, ok := readText(r.Path); ok {
			handOver(r, before, after, others)
			dropErasedProof(r.Path, before, after, others)
		}
	}
	return res, err
}

// pruneCreatedDirs removes directories agent-config created for these records, deepest first,
// once empty.
func pruneCreatedDirs(records []*manifest.Record) {
	seen := map[string]bool{}
	var dirs []string
	for _, r := range records {
		for _, d := range r.CreatedDirs {
			if !seen[d] {
				seen[d] = true
				dirs = append(dirs, d)
			}
		}
	}
	sort.SliceStable(dirs, func(i, j int) bool { return jsLen(dirs[i]) > jsLen(dirs[j]) })
	for _, dir := range dirs {
		// Already gone, not removable or now the user's link: leave it.
		if !isRealDir(dir) {
			continue
		}
		if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
			_ = syscall.Rmdir(dir)
		}
	}
}

// linkFailures says why each link that could not be put back was not, by record in the order
// they failed.
type linkFailures struct {
	order []*manifest.Record
	notes map[*manifest.Record]string
	// retry holds, by record, the links that could not be made (not those whose place was
	// taken).
	retry map[*manifest.Record][]manifest.ReplacedLink
}

func (f *linkFailures) add(r *manifest.Record, note string) {
	if prev, ok := f.notes[r]; ok {
		f.notes[r] = prev + "; " + note
		return
	}
	f.order = append(f.order, r)
	f.notes[r] = note
}

// restoreLinks puts back the broken symlinks these undone records replaced. A link whose
// folder still holds other managed files moves to one of those records (remaining), to come
// back when the last one goes.
func restoreLinks(records, remaining []*manifest.Record) *linkFailures {
	failed := &linkFailures{notes: map[*manifest.Record]string{}, retry: map[*manifest.Record][]manifest.ReplacedLink{}}
	for _, r := range records {
		for _, link := range r.ReplacedLinks {
			lost := fmt.Sprintf("could not restore the symlink %s -> %s", link.Path, link.Target)
			if _, err := os.Lstat(link.Path); err == nil {
				var heir *manifest.Record
				for _, k := range remaining {
					if k != r && underLink(k.Path, link.Path) {
						heir = k
						break
					}
				}
				if heir == nil {
					failed.add(r, lost+": something else is there now")
					continue
				}
				links := make([]manifest.ReplacedLink, 0, len(heir.ReplacedLinks)+1)
				for _, l := range heir.ReplacedLinks {
					if l.Path != link.Path {
						links = append(links, l)
					}
				}
				heir.ReplacedLinks = append(links, link)
				// The folders created in the link's place that are still there go along, so the heir
				// prunes them first.
				dirs := []string{}
				seen := map[string]bool{}
				inside := []string{}
				for _, d := range r.CreatedDirs {
					if underLink(d, link.Path) && isRealDir(d) {
						inside = append(inside, d)
					}
				}
				for _, d := range append(append([]string{}, heir.CreatedDirs...), inside...) {
					if !seen[d] {
						seen[d] = true
						dirs = append(dirs, d)
					}
				}
				sort.SliceStable(dirs, func(i, j int) bool { return jsLen(dirs[i]) > jsLen(dirs[j]) })
				heir.CreatedDirs = dirs
				continue
			}
			// A link above the record's target held a directory.
			if err := restoreLink(link.Target, link.Path, link.Path != r.Path); err != nil {
				failed.add(r, lost+": "+err.Error())
				failed.retry[r] = append(failed.retry[r], link)
			}
		}
	}
	return failed
}

// Uninstall undoes, in reverse order of application, every record the filter accepts, and
// saves the manifest with the records that remain (the filtered-out ones and those kept
// because they were modified). A selected record of a kind this version does not support fails
// the whole call before anything is changed. When undoing a record fails, it stops there: that
// record and the ones not reached stay in the manifest, and the results of those already undone
// come back with the error.
func (e *Engine) Uninstall(filter func(*manifest.Record) bool, force bool) ([]UndoResult, error) {
	m, err := manifest.Load(e.Paths.StatePaths().Manifest)
	if err != nil {
		return nil, err
	}
	for _, r := range m.Records {
		if !filter(r) {
			continue
		}
		if _, ok := readText(r.Path); !ok {
			continue
		}
		if _, err := handlerFor(r.Kind); err != nil {
			return nil, fmt.Errorf("cannot uninstall %s (%s): this version does not support its kind %q; update agent-config and try again",
				r.Label, r.Path, string(r.Kind))
		}
	}
	proof := readProofs(m.Records)
	// The records to undo, with the proof that still holds. One that is kept is saved as it was.
	undo := slices.Clone(m.Records)
	for i, r := range undo {
		if filter(r) {
			undo[i] = proof.settle(r)
		}
	}
	var results []UndoResult
	var keepRev []*manifest.Record
	var undoErr error
	for i := len(m.Records) - 1; i >= 0; i-- {
		r := m.Records[i]
		if undoErr != nil || !filter(r) {
			keepRev = append(keepRev, r)
			continue
		}
		// The records as saved come too: one that is kept must not bring back a proof this undo ends.
		res, err := e.undoAmong(undo[i], slices.Concat(keepRev, undo[:i], m.Records[:i]), force)
		if err != nil {
			undoErr = err
			keepRev = append(keepRev, r)
			continue
		}
		results = append(results, res)
		if res.Outcome == UndoKeptModified {
			keepRev = append(keepRev, r)
		}
	}
	keep := make([]*manifest.Record, 0, len(keepRev))
	for i := len(keepRev) - 1; i >= 0; i-- {
		keep = append(keep, keepRev[i])
	}
	var undone []*manifest.Record
	for _, res := range results {
		if res.Outcome != UndoKeptModified {
			undone = append(undone, res.Record)
		}
	}
	pruneCreatedDirs(undone)
	handOverDirs(undone, keep)
	failed := restoreLinks(undone, keep)
	if retryFailedLinks && len(failed.retry) > 0 {
		// Windows: a record whose link could not be made stays, in manifest order, so
		// re-running uninstall retries the link once Developer Mode is on.
		kept := map[*manifest.Record]bool{}
		for _, r := range keep {
			kept[r] = true
		}
		keep = keep[:0:0]
		for i, r := range m.Records {
			if kept[r] {
				keep = append(keep, r)
			} else if links, ok := failed.retry[undo[i]]; ok {
				// Only the links still missing come back on the retry.
				r.ReplacedLinks = links
				keep = append(keep, r)
			}
		}
	}
	for i := range results {
		if note, ok := failed.notes[results[i].Record]; ok {
			if results[i].Note != "" {
				results[i].Note += "; " + note
			} else {
				results[i].Note = note
			}
		}
	}
	return results, errors.Join(undoErr, e.save(keep))
}
