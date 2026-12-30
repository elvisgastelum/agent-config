package planstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/content"
)

// TicketStatuses are the values of tickets.status, in the order work moves through them.
var TicketStatuses = []string{"todo", "in_progress", "done"}

// PlanStatuses are the values of plan.status.
var PlanStatuses = []string{"interview", "review", PlanWritten}

// PlanWritten is the status of a plan whose tickets can be started.
const PlanWritten = "written"

// PlanEdit is what the edit form changed. Each field that is not nil is saved; the others keep
// what the plan holds when it is saved, so a change made meanwhile (by an agent, say) to a field
// the form left alone is kept. An empty or blank Outcome is stored as NULL.
type PlanEdit struct {
	Title, Kind, Request, Outcome, Status *string
}

// sqlText quotes s as an SQL string literal.
func sqlText(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// requireJSON refuses a plan that is not a JSON plan: its actions wait until it is imported.
func requireJSON(p Plan) error {
	if p.Format != FormatText {
		return fmt.Errorf("plan %s is stored only as SQLite; import it as a JSON plan first (agi run plan import --plan %s)", p.ID, p.ID)
	}
	return nil
}

// EditPlan saves the fields the edit changed through agi run query's checked transaction, so only
// plan.json changes. An edit that changes nothing writes nothing.
func EditPlan(ctx context.Context, p Plan, e PlanEdit) error {
	if err := requireJSON(p); err != nil {
		return err
	}
	if (e.Title != nil && strings.TrimSpace(*e.Title) == "") || (e.Request != nil && strings.TrimSpace(*e.Request) == "") {
		return errors.New("the title and the request cannot be empty")
	}
	var set []string
	for _, f := range []struct {
		col string
		val *string
	}{{"title", e.Title}, {"kind", e.Kind}, {"request", e.Request}, {"status", e.Status}} {
		if f.val != nil {
			set = append(set, f.col+" = "+sqlText(*f.val))
		}
	}
	if e.Outcome != nil {
		outcome := "NULL"
		if strings.TrimSpace(*e.Outcome) != "" {
			outcome = sqlText(*e.Outcome)
		}
		set = append(set, "outcome = "+outcome)
	}
	if len(set) == 0 {
		return nil
	}
	_, err := Query(ctx, p, "UPDATE plan SET "+strings.Join(set, ", ")+" WHERE id = 1", Options{})
	return err
}

// SetPlanState sets plan.state (active, cancelled or archived) through agi run query.
func SetPlanState(ctx context.Context, p Plan, state string) error {
	if err := requireJSON(p); err != nil {
		return err
	}
	if !slices.Contains(PlanStates, state) {
		return fmt.Errorf("unknown plan state %q; use one of %s", state, strings.Join(PlanStates, ", "))
	}
	_, err := Query(ctx, p, "UPDATE plan SET state = "+sqlText(state)+" WHERE id = 1", Options{})
	return err
}

// SetTicketStatus sets a ticket's status through agi run query, which writes one progress event.
func SetTicketStatus(ctx context.Context, p Plan, ticket, status string) error {
	if err := requireJSON(p); err != nil {
		return err
	}
	if !slices.Contains(TicketStatuses, status) {
		return fmt.Errorf("unknown ticket status %q; use one of %s", status, strings.Join(TicketStatuses, ", "))
	}
	res, err := Query(ctx, p, "UPDATE tickets SET status = "+sqlText(status)+" WHERE id = "+sqlText(ticket), Options{})
	if err != nil {
		return err
	}
	if res.Changes == 0 {
		return fmt.Errorf("plan %s has no ticket %s", p.ID, ticket)
	}
	return nil
}

// SetTicketSprint puts tickets of a plan into a sprint, or takes them out of theirs when sprint is "". It returns how
// many changed.
func SetTicketSprint(ctx context.Context, p Plan, tickets []string, sprint string) (int64, error) {
	if err := requireJSON(p); err != nil {
		return 0, err
	}
	value := "NULL"
	if sprint != "" {
		value = sqlText(sprint)
	}
	ids := make([]string, len(tickets))
	for i, id := range tickets {
		ids[i] = sqlText(id)
	}
	res, err := Query(ctx, p, "UPDATE tickets SET sprint = "+value+" WHERE id IN ("+strings.Join(ids, ", ")+") AND sprint IS NOT "+value, Options{})
	if err != nil {
		return 0, err
	}
	return int64(res.Changes), nil
}

// DeleteReport lists what DeletePlan removed.
type DeleteReport struct {
	Dir    string // the plan folder of the checkout
	Engine string // the engine; "" when there was none
}

// DeletePlan removes a JSON plan for good: its folder in the checkout at root (plan.json, the
// records, progress/ and an export) and its engine, with the engine's pre-migration backups, in
// the main checkout. typed must be the plan's slug, as the user typed it to confirm. Nothing outside those paths is touched; the
// engine's folder and the month folders go only when they end up empty. It waits for the
// engine's write lock first, so no agi run query is mid-write. Committed files come back from git.
func DeletePlan(ctx context.Context, root string, p Plan, typed string) (DeleteReport, error) {
	var rep DeleteReport
	if p.Repo != nil {
		return rep, p.errInRepo("plans there are kept; set its state to archived or cancelled instead")
	}
	if err := requireJSON(p); err != nil {
		return rep, err
	}
	if typed != p.Slug {
		return rep, fmt.Errorf("type the slug %q to delete plan %s", p.Slug, p.ID)
	}
	if err := checkSegment(p.Month); err != nil {
		return rep, err
	}
	if err := checkSegment(p.Slug); err != nil {
		return rep, err
	}
	plans := filepath.Join(root, content.PlansDir)
	dir := filepath.Join(plans, p.Month, p.Slug)
	st, err := os.Lstat(dir)
	if err != nil {
		return rep, err
	}
	if !st.IsDir() {
		return rep, fmt.Errorf("%s is not a folder", dir)
	}
	if filepath.Base(p.DB) != content.PlanDB || filepath.Base(filepath.Dir(p.DB)) != p.Slug ||
		filepath.Base(filepath.Dir(filepath.Dir(p.DB))) != p.Month {
		return rep, fmt.Errorf("planstore: the engine path %s does not belong to plan %s", p.DB, p.ID)
	}
	engine, err := isRegular(p.DB)
	if err != nil {
		return rep, err
	}
	// Hold the engine's write lock while the plan's files go, so an agi run query that starts meanwhile
	// waits and then finds no plan instead of writing record files into a half-deleted folder. The
	// engine files themselves go after the lock is released: Windows cannot delete a file this
	// connection still has open.
	engineFiles := []string{"", "-journal", "-wal", "-shm"}
	release := func() {}
	if engine {
		db, err := OpenCache(p.DB)
		if err != nil {
			return rep, err
		}
		tx, err := db.BeginTx(ctx, nil) // waits for a writer to finish
		if err != nil {
			_ = db.Close()
			return rep, fmt.Errorf("planstore: delete %s: the engine is busy: %w", p.ID, err)
		}
		release = func() {
			_ = tx.Rollback()
			_ = db.Close()
		}
	}
	rep.Dir = dir
	entries, err := os.ReadDir(dir)
	for _, e := range entries {
		if err != nil {
			break
		}
		if slices.ContainsFunc(engineFiles, func(s string) bool { return e.Name() == content.PlanDB+s }) {
			continue
		}
		err = os.RemoveAll(filepath.Join(dir, e.Name()))
	}
	if err == nil {
		deleteLocked()
	}
	release()
	if err != nil {
		return rep, fmt.Errorf("planstore: delete %s: %w", dir, err)
	}
	if engine {
		rep.Engine = p.DB
		for _, suffix := range engineFiles {
			if err := removeEngineFile(p.DB + suffix); err != nil {
				return rep, fmt.Errorf("planstore: delete %s: %w", p.DB+suffix, err)
			}
		}
	}
	// A backup left behind would keep the engine's folder, and NewPlan refuses its name.
	// Symlinked folders are not the plan's (scan skips them too), so they are left alone.
	engineDir := filepath.Dir(p.DB)
	monthDir := filepath.Dir(engineDir)
	own := isRealDir(engineDir) && isRealDir(monthDir)
	if own {
		for _, b := range engineBackups(p.DB) {
			if err := removeEngineFile(b); err != nil {
				return rep, fmt.Errorf("planstore: delete %s: %w", b, err)
			}
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		return rep, fmt.Errorf("planstore: delete %s: %w", dir, err)
	}
	_ = os.Remove(filepath.Dir(dir)) // the month folder, when empty
	if own {
		_ = os.Remove(engineDir)
		_ = os.Remove(monthDir)
	}
	return rep, nil
}

// isRealDir reports whether path is a directory and not a symlink to one.
func isRealDir(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.IsDir()
}

// deleteLocked runs after the plan's files are gone and before the engine lock is released (tests).
var deleteLocked = func() {}

// engineRemoveWait is how long removeEngineFile keeps retrying on Windows: an agi run query that was
// waiting on the lock holds the file open until it finds plan.json gone, within the busy timeout.
var engineRemoveWait = 5 * time.Second

// removeEngineFile removes one engine file; a missing file is fine. Windows refuses to delete a
// file another process has open, so there it retries until engineRemoveWait runs out.
func removeEngineFile(path string) error {
	deadline := time.Now().Add(engineRemoveWait)
	for {
		err := os.Remove(path)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if runtime.GOOS != "windows" || time.Now().After(deadline) {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}
