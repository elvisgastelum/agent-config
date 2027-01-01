package planstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// MoveOptions says what Store.Move copies.
type MoveOptions struct {
	Name   string // the plan, "" for every plan that git does not ignore
	DryRun bool   // look at everything and write nothing
}

// MoveState is what a move did with a plan, or would do in a dry run.
type MoveState int

const (
	MoveCopied  MoveState = iota
	MoveThere             // the plan repo has all of it, and maybe later work
	MoveDiffers           // the plan repo has a plan with this id, without the files in Files or with others
	MoveLeftOut           // it is only on this machine, and nobody named it: see Why
	MoveFailed            // see Why
)

// MovedPlan is one plan of a move.
type MovedPlan struct {
	ID              string
	State           MoveState
	Records, Events int        // what was copied
	Files           []string   // MoveDiffers: the files of the code repo that the plan repo does not have like this
	Later           int        // MoveThere and MoveDiffers: how many files only the plan repo has
	Why             error      // MoveFailed and MoveLeftOut
	Extra           []string   // files in the folder of the plan that are no part of it, so they are not copied
	SetAside        []SetAside // dangling references, which are copied as they are
}

// movePlan is a plan on its way.
type movePlan struct {
	MovedPlan
	files  map[string][]byte // records, bodies and events, as they go into the plan repo
	prefix string
}

// Move copies JSON plans from .plans of the checkout into the plan repo and changes nothing in .plans. The next
// sync shares them. A plan goes as it is: the same record files, bodies and events, with the events that only the
// engine has, so it folds to the state that an export of it has. The events keep having no actor, as nobody knows
// who made them. What the plan repo has already is compared and never written over. When any plan holds a secret,
// nothing is copied at all. The report is complete also with an error.
func (s Store) Move(ctx context.Context, o MoveOptions) ([]MovedPlan, error) {
	if s.Repo == nil {
		return nil, &planrepo.NotConnectedError{Root: s.Info.Root}
	}
	plans, orphans, err := listPlans(s.Info)
	if err != nil {
		return nil, err
	}
	if o.Name != "" {
		if err := ValidateName(o.Name); err != nil {
			return nil, err
		}
		p, err := pickPlan(s.Info, plans, orphans, o.Name)
		if err != nil {
			return nil, err
		}
		plans = []Plan{p}
	}
	ignored := map[string]bool{}
	if o.Name == "" && len(plans) > 0 {
		if ignored, err = ignoredPlans(ctx, s.Info.Root); err != nil {
			return nil, err
		}
	}
	all := make([]*movePlan, len(plans))
	for i, p := range plans {
		m := &movePlan{MovedPlan: MovedPlan{ID: p.ID}}
		all[i] = m
		switch {
		case p.Format != FormatText:
			m.State = MoveFailed
			if o.Name == "" {
				m.State = MoveLeftOut
			}
			m.Why = fmt.Errorf("it is only a SQLite file of this machine; run `agi run plan import --plan %s` and move it then", PlainText(p.ID, 0))
		case ignored[p.ID]:
			m.State, m.Why = MoveLeftOut, fmt.Errorf("git ignores it here, so your team does not have it; to share it, name it with --plan %s", PlainText(p.ID, 0))
		default:
			if err := m.read(ctx, s.Info.Root, p); err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				m.State, m.Why = MoveFailed, err
			}
		}
	}

	ctx, leave, err := s.Repo.Enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	report := func() []MovedPlan {
		out := make([]MovedPlan, len(all))
		for i, m := range all {
			out[i] = m.MovedPlan
		}
		return out
	}
	there, err := s.repoPlans(ctx)
	if err != nil {
		return nil, err
	}
	owner := map[string]string{} // of each readable id, its plan
	for _, p := range there {
		if prefix := filePrefix(p.Dir); prefix != "" {
			for _, id := range readableFiles(p.Dir, prefix) {
				owner[id] = p.ID
			}
		}
	}
	var secrets *planrepo.SecretError
	var copies []*movePlan
	var folders []planrepo.Moved
	for _, m := range all {
		if m.State != MoveCopied {
			continue
		}
		month, slug, _ := strings.Cut(m.ID, "/")
		p := s.repoPlan(month, slug)
		if _, err := os.Lstat(p.Dir); err == nil {
			if err := m.compare(p.Dir); err != nil {
				m.State, m.Why = MoveFailed, err
			}
			continue
		}
		if _, err := os.Lstat(filepath.Dir(p.DB)); err == nil {
			// It holds the events of another plan with this id (see New).
			m.State, m.Why = MoveFailed, fmt.Errorf("%s is left from another plan with this name; move that folder away", filepath.Dir(p.DB))
			continue
		}
		if m.Why = m.claim(owner); m.Why != nil {
			m.State = MoveFailed
			continue
		}
		var secret *planrepo.SecretError
		if err := s.Repo.CheckWrite(p.Dir, m.files, nil); errors.As(err, &secret) {
			m.State, m.Why = MoveFailed, errors.New("it holds what looks like a secret")
			if secrets == nil {
				secrets = secret
			} else {
				secrets.Files = append(secrets.Files, secret.Files...)
			}
			continue
		} else if err != nil {
			return nil, err
		}
		copies = append(copies, m)
		folders = append(folders, planrepo.Moved{Dir: path.Join(planrepo.PlansDir, m.ID), Files: m.files})
	}
	why, err := s.Repo.CheckMove(folders)
	if err != nil {
		return nil, err
	}
	for i := len(why) - 1; i >= 0; i-- {
		if why[i] != nil {
			copies[i].State, copies[i].Why = MoveFailed, why[i]
			copies, folders = slices.Delete(copies, i, i+1), slices.Delete(folders, i, i+1)
		}
	}
	if secrets != nil {
		for _, m := range copies {
			m.State, m.Why = MoveFailed, errors.New("another plan of this move holds what looks like a secret")
		}
		return report(), secrets
	}
	if o.DryRun || len(folders) == 0 {
		return report(), nil
	}
	done, err := s.Repo.Move(folders)
	if err != nil {
		for _, m := range copies[done:] {
			m.State, m.Why = MoveFailed, errors.New("the move stopped before it")
		}
		err = fmt.Errorf("copy the plans into the clone of the plan repo: %w", err)
	}
	return report(), err
}

// claim makes m the owner of its readable ids. It fails when another plan has one of them, which happens only to plans
// that did not know of each other.
func (m *movePlan) claim(owner map[string]string) error {
	if m.prefix == "" {
		return nil
	}
	for rel := range m.files {
		id, ok := strings.CutSuffix(path.Base(rel), ".json")
		if !ok || !strings.HasPrefix(id, m.prefix+"-") {
			continue
		}
		if other := owner[id]; other != "" {
			return fmt.Errorf("%s is also in plan %s, and an id belongs to one record; delete the record here, insert it again and move the plan then", id, PlainText(other, 0))
		}
		owner[id] = m.ID
	}
	return nil
}

// read fills m with the plan p of the code repo. It fails for a plan that does not load, since the plan repo
// would share a plan that nobody can read.
func (m *movePlan) read(ctx context.Context, root string, p Plan) error {
	records, err := recordFiles(p.Dir)
	if err != nil {
		return err
	}
	events, err := eventFiles(p.Dir)
	if err != nil {
		return err
	}
	engine, err := readEngineEvents(ctx, p.DB)
	if err != nil {
		return fmt.Errorf("%s cannot be read, and it may hold progress that is not in the files: %w", p.DB, err)
	}
	m.prefix = filePrefix(p.Dir)
	m.files = map[string][]byte{}
	crlf := false
	for rel, data := range records {
		if !isBody(rel) {
			m.files[rel] = unixLines(data)
			continue
		}
		if _, ok := records[bodyOwner(rel)]; !ok {
			m.Extra = append(m.Extra, rel)
			delete(records, rel)
			continue
		}
		if problem := bodyProblem(data); problem != "" {
			return fmt.Errorf("%s cannot be shared: %s", rel, problem)
		}
		m.files[rel] = data
		crlf = crlf || bytes.Contains(data, []byte("\r\n"))
	}
	if crlf {
		// The team gets the line ends that git has, and not those of this checkout.
		byGit, err := checkedOutCRLF(ctx, root, p.ID)
		if err != nil {
			return err
		}
		for _, rel := range byGit {
			if data, ok := m.files[rel]; ok && isBody(rel) {
				m.files[rel] = unixLines(data)
				records[rel] = m.files[rel]
			}
		}
	}
	recs, err := parseRecords(records)
	if err != nil {
		return err
	}
	evs, err := mergedEvents(engine, events)
	if err != nil {
		return err
	}
	for _, e := range evs {
		if e.Table == claimsTable {
			return fmt.Errorf("%s is about a claim, and only a plan repo has claims; remove that file", eventRel(e.ID))
		}
	}
	for id, data := range unionBodies(engine, events) {
		m.files[eventRel(id)] = unixLines(data)
	}
	tmp, err := os.MkdirTemp("", "agi-plan-move-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	res, err := buildExport(ctx, filepath.Join(tmp, "check.sqlite"), p.ID, recs, evs, "")
	if err != nil {
		return err
	}
	m.Records, m.Events, m.SetAside = res.Records, len(evs), res.SetAside
	extra, err := extraFiles(p.Dir, m.files)
	m.Extra = append(m.Extra, extra...)
	slices.Sort(m.Extra)
	m.Extra = slices.Compact(m.Extra)
	return err
}

// checkedOutCRLF returns the files of the plan id, relative to its folder, that git holds with LF and that have CRLF
// in the checkout, as core.autocrlf makes them on Windows.
func checkedOutCRLF(ctx context.Context, root, id string) ([]string, error) {
	dir := content.PlansDir + "/" + id + "/"
	out, err := gitLine(ctx, root, "ls-files", "--eol", "-z", "--", ":(literal)"+dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range strings.Split(out, "\x00") {
		about, name, _ := strings.Cut(entry, "\t")
		if f := strings.Fields(about); len(f) >= 2 && f[0] == "i/lf" && f[1] == "w/crlf" {
			files = append(files, strings.TrimPrefix(name, dir))
		}
	}
	return files, nil
}

// unixLines is text without the line ends that git makes on Windows. In JSON they are only between the values.
func unixLines(data []byte) []byte { return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")) }

// extraFiles lists the files in the folder of a plan that a move does not copy, other than those that git never
// had: the engine, exports and temporary files.
func extraFiles(dir string, files map[string][]byte) ([]string, error) {
	var extra []string
	err := filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if file == dir {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil || d.IsDir() || strings.Contains(d.Name(), ".sqlite") {
			return err
		}
		rel = filepath.ToSlash(rel)
		if _, ok := files[currentName(rel)]; !ok {
			extra = append(extra, rel)
		}
		return nil
	})
	return extra, err
}

// currentName is rel with the folder that its records are in now, for a plan from before the design_ rename.
func currentName(rel string) string {
	for _, k := range Kinds() {
		if rest, ok := strings.CutPrefix(rel, k.Legacy+"/"); ok && k.Legacy != "" {
			return k.Table + "/" + rest
		}
	}
	return rel
}

// compare looks at what the plan repo has in dir, the plan with the id of m. Its files say more than its state:
// in a plan repo a record never changes and an event is never removed, so a plan that was moved still has each file.
func (m *movePlan) compare(dir string) error {
	have, err := recordFilesIn(dir, false)
	if err != nil {
		return err
	}
	events, err := eventFiles(dir)
	if err != nil {
		return err
	}
	for id, data := range events {
		have[eventRel(id)] = data
	}
	m.State = MoveThere
	for rel, data := range m.files {
		if there, ok := have[rel]; !ok || !bytes.Equal(unixLines(there), unixLines(data)) {
			m.State = MoveDiffers
			m.Files = append(m.Files, rel)
		}
	}
	slices.Sort(m.Files)
	for rel := range have {
		if _, ok := m.files[rel]; !ok {
			m.Later++
		}
	}
	return nil
}

// ignoredPlans returns the ids of the JSON plans of the checkout that git ignores and does not have.
func ignoredPlans(ctx context.Context, root string) (map[string]bool, error) {
	out, err := gitLine(ctx, root, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--", ":(glob)"+content.PlansDir+"/*/*/"+PlanJSON)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, name := range strings.Split(out, "\x00") {
		if parts := strings.Split(name, "/"); len(parts) == 4 {
			ids[parts[1]+"/"+parts[2]] = true
		}
	}
	return ids, nil
}
