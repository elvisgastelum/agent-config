package planstore

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/content"
)

// Found is a record that FindRecord found.
type Found struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // ticket, epic, decision, fact or finding
	Title  string `json:"title"`
	Status string `json:"status"` // of a ticket or a finding, else ""
	Plan   string `json:"plan"`
	State  string `json:"state"` // of the plan
	Repo   string `json:"repo"`  // the plan repo that has the plan, "" for .plans
	Epic   string `json:"epic"`  // of a ticket, "" without one
	File   string `json:"file"`  // relative to the checkout when it is in there

	EpicTitle string `json:"-"`
}

// findSQL has one row per record with the id or the number in the tracker. A finding has more to say than its title.
const findSQL = `SELECT 'ticket', t.id, t.title, t.status, coalesce(t.epic_id, ''), coalesce(e.title, '')
  FROM tickets t LEFT JOIN epics e ON e.id = t.epic_id WHERE ?1 COLLATE NOCASE IN (t.id, t.tracker_id)
UNION ALL SELECT 'epic', id, title, '', '', '' FROM epics WHERE ?1 COLLATE NOCASE IN (id, tracker_id)
UNION ALL SELECT 'decision', id, question || ' ' || answer, '', '', '' FROM decisions WHERE id = ?1 COLLATE NOCASE
UNION ALL SELECT 'fact', id, fact, '', '', '' FROM facts WHERE id = ?1 COLLATE NOCASE
UNION ALL SELECT 'finding', id, detail, status, '', '' FROM findings WHERE id = ?1 COLLATE NOCASE`

// FindRecord finds the records that somebody named by their id, or by their number in the tracker, in every plan of the
// checkout and of the plan repo. It writes nothing. Without readable ids two plans can have the same id, so there can be
// more than one record. A plan that agi cannot read does not hide the records of another one: broken says which plans
// those are. Without any record it fails with a LookupError.
func (s Store) FindRecord(ctx context.Context, typed string) (found []Found, broken []error, err error) {
	plans, orphans, _, err := s.list(ctx)
	if err != nil {
		return nil, nil, err
	}
	found = []Found{} // an empty list in JSON
	for _, p := range plans {
		more, err := s.findIn(ctx, p, typed)
		if err != nil {
			broken = append(broken, fmt.Errorf("plan %s: %w", PlainText(p.ID, 0), err))
		}
		found = append(found, more...)
	}
	if len(found) > 0 {
		return found, broken, nil
	}
	where := content.PlansDir
	if s.Repo != nil {
		where += " and in the plan repo " + s.Repo.Key
	}
	reason := fmt.Sprintf("no plan has the record %s; agi looked in %s", PlainText(typed, 100), where)
	if prefix, _, ok := strings.Cut(strings.ToUpper(typed), "-"); ok {
		for i, p := range append(plans, orphans...) {
			if p.prefix(ctx) != prefix {
				continue
			}
			reason += fmt.Sprintf(". The ids of plan %s start with %s", p.ID, prefix)
			if i >= len(plans) {
				reason += ", and this checkout does not have that plan: it is on another branch, or deleted"
			}
		}
	}
	return found, broken, &LookupError{reason}
}

// findIn is FindRecord for one plan. Most plans do not have the record, and reading their files as text says so much
// faster than loading them.
func (s Store) findIn(ctx context.Context, p Plan, typed string) (found []Found, err error) {
	ctx, leave, err := p.enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	var sets [3]map[string][]byte
	if p.Format == FormatText {
		files, err1 := recordFiles(p.Dir)
		events, err2 := eventFiles(p.Dir)
		engine, err3 := readEngineEvents(ctx, p.DB)
		if err := cmp.Or(err1, err2, err3); err != nil {
			return nil, err
		}
		if sets = [...]map[string][]byte{files, engine, events}; !contain(typed, sets[:]) {
			return nil, nil
		}
	}
	mem, err := openMemory()
	if err != nil {
		return nil, err
	}
	defer func() { _ = mem.Close() }()
	if p.Format == FormatText {
		_, err = loadJSON(ctx, mem, sets[0], sets[1], sets[2])
	} else {
		_, err = loadSQLite(ctx, mem, p.DB)
	}
	if err != nil {
		return nil, err
	}
	all := Found{Plan: p.ID}
	if p.Repo != nil {
		all.Repo = p.Repo.Key
	}
	if err := mem.QueryRowContext(ctx, "SELECT state FROM plan").Scan(&all.State); err != nil {
		return nil, fmt.Errorf("planstore: read the plan: %w", err)
	}
	rows, err := mem.QueryContext(ctx, findSQL, typed)
	if err != nil {
		return nil, fmt.Errorf("planstore: look for the record: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		f := all
		if err := rows.Scan(&f.Kind, &f.ID, &f.Title, &f.Status, &f.Epic, &f.EpicTitle); err != nil {
			return nil, fmt.Errorf("planstore: look for the record: %w", err)
		}
		f.File = p.DB
		if p.Format == FormatText {
			k, _ := kindOf(f.Kind + "s")
			rel, err := FileName(k, []any{f.ID})
			if err != nil {
				return nil, err
			}
			f.File = filepath.Join(p.Dir, filepath.FromSlash(rel))
		}
		if rel, err := filepath.Rel(s.Info.Root, f.File); err == nil && filepath.IsLocal(rel) {
			f.File = rel
		}
		found = append(found, f)
	}
	return found, rows.Err()
}

// contain reports whether one of the files has the text, in any letter case.
func contain(text string, sets []map[string][]byte) bool {
	lower := bytes.ToLower([]byte(text))
	for _, files := range sets {
		for _, data := range files {
			if bytes.Contains(bytes.ToLower(data), lower) {
				return true
			}
		}
	}
	return false
}
