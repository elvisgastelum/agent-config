package planstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/content"
)

// TicketStatuses are the values of tickets.status, in the order work moves through them.
var TicketStatuses = []string{"todo", "in_progress", "done"}

// PlanStatuses are the values of plan.status.
var PlanStatuses = []string{"interview", "review", "written"}

// PlanEdit is the plan row as the edit form changes it. An empty Outcome is stored as NULL.
type PlanEdit struct {
	Title, Kind, Request, Outcome, Status string
}

// sqlText quotes s as an SQL string literal.
func sqlText(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// requireJSON refuses a plan that is not a JSON plan: its actions wait until it is imported.
func requireJSON(p Plan) error {
	if p.Format != FormatText {
		return fmt.Errorf("plan %s is stored only as SQLite; import it as a JSON plan first (agi plan import --plan %s)", p.ID, p.ID)
	}
	return nil
}

// EditPlan saves the plan row through agi query's checked transaction, so only plan.json changes.
func EditPlan(ctx context.Context, p Plan, e PlanEdit) error {
	if err := requireJSON(p); err != nil {
		return err
	}
	if strings.TrimSpace(e.Title) == "" || strings.TrimSpace(e.Request) == "" {
		return errors.New("the title and the request cannot be empty")
	}
	outcome := "NULL"
	if strings.TrimSpace(e.Outcome) != "" {
		outcome = sqlText(e.Outcome)
	}
	_, err := Query(ctx, p, "UPDATE plan SET title = "+sqlText(e.Title)+", kind = "+sqlText(e.Kind)+
		", request = "+sqlText(e.Request)+", outcome = "+outcome+", status = "+sqlText(e.Status)+" WHERE id = 1", Options{})
	return err
}

// SetPlanState sets plan.state (active, cancelled or archived) through agi query.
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

// SetTicketStatus sets a ticket's status through agi query, which writes one progress event.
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

// DeleteReport lists what DeletePlan removed.
type DeleteReport struct {
	Dir    string // the plan folder of the checkout
	Engine string // the engine; "" when there was none
}

// DeletePlan removes a JSON plan for good: its folder in the checkout at root (plan.json, the
// records, progress/ and an export) and its engine in the main checkout. typed must be the
// plan's slug, as the user typed it to confirm. Nothing outside those paths is touched; the
// engine's folder and the month folders go only when they end up empty. It waits for the
// engine's write lock first, so no agi query is mid-write. Committed files come back from git.
func DeletePlan(ctx context.Context, root string, p Plan, typed string) (DeleteReport, error) {
	var rep DeleteReport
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
	if engine {
		db, err := OpenCache(p.DB)
		if err != nil {
			return rep, err
		}
		tx, err := db.BeginTx(ctx, nil) // waits for a writer to finish
		if err == nil {
			_ = tx.Rollback()
		}
		_ = db.Close()
		if err != nil {
			return rep, fmt.Errorf("planstore: delete %s: the engine is busy: %w", p.ID, err)
		}
	}
	rep.Dir = dir
	if err := os.RemoveAll(dir); err != nil {
		return rep, fmt.Errorf("planstore: delete %s: %w", dir, err)
	}
	_ = os.Remove(filepath.Dir(dir)) // the month folder, when empty
	if engine {
		rep.Engine = p.DB
		for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
			if err := os.Remove(p.DB + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return rep, fmt.Errorf("planstore: delete %s: %w", p.DB+suffix, err)
			}
		}
		_ = os.Remove(filepath.Dir(p.DB))
		_ = os.Remove(filepath.Dir(filepath.Dir(p.DB)))
	}
	return rep, nil
}
