package tuicatalog

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/items/track"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/plansettings"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// restartNote closes a successful apply, as in TS tui.ts.
const restartNote = "Restart running agent sessions to pick up the new agents. Run `agent-config status` any time; `agent-config uninstall` undoes everything."

// session is what one open flow shares: the env, the wizard and the result title.
type session struct {
	env   *tuiapp.Env
	look  look
	w     *wizard
	title string
	// warns are the warnings of the plan being confirmed, reported with every outcome.
	warns []string
	// item and project are the scope that the plan installs, "" for a re-apply of everything.
	item, project string
}

// room is how many body lines fit the screen; 0 means no limit.
func (s *session) room() int {
	if s.env.Accessible {
		return 0
	}
	h := s.w.height
	if h == 0 {
		h = tuiapp.MinHeight
	}
	return h - 4 // header, blank, blank, key line
}

// fail ends the flow with an error view, also reported after quit.
func (s *session) fail(err error) outcome {
	return s.result(nil, "error: "+err.Error())
}

// result ends the flow with lines; the plan text (uncolored) and lines are reported after quit.
func (s *session) result(plan []string, lines ...string) outcome {
	s.env.Report(append(append(slices.Clone(s.warns), plan...), lines...)...)
	return done(tuiapp.TextFlow{Title: s.title, Lines: lines})
}

// confirmApply shows the plan and asks, then applies it and saves cfg, like applyWithConfirm
// in TS tui.ts.
func (s *session) confirmApply(plan app.Plan, cfg config.Config, warns []string) outcome {
	shown := visiblePlan(plan.Ops)
	planText := s.formatPlan(shown, s.env.Color && !s.env.Accessible)
	var plain []string
	if text := s.formatPlan(shown, false); text != "" {
		plain = []string{text}
	}
	changes := len(plan.Changes())
	s.warns = warns
	if changes == 0 {
		res, err := s.env.App.Apply(cfg, plan)
		if err != nil {
			return s.fail(err)
		}
		const msg = "Everything is already up to date."
		said := append([]string{msg}, res.Notes...)
		s.env.Report(append(append(append(slices.Clone(warns), plain...), ""), said...)...)
		// The message leads: the shell clips a long plan at the bottom of the screen.
		lines := append(append(slices.Clone(warns), said...), "", planText)
		if f := s.connect(cfg, said...); f != nil {
			return done(f)
		}
		if next := s.next(cfg); next != nil {
			s.env.Report(next...)
			lines = slices.Insert(lines, len(warns)+len(said), next...)
		}
		return done(tuiapp.TextFlow{Title: s.title, Lines: lines})
	}
	body := func(room int) []string {
		lines := slices.Clone(warns)
		return fit(append(lines, "Plan"), strings.Split(planText, "\n"), room)
	}
	c := newConfirm(s.look, fmt.Sprintf("Apply %d change(s)?", changes), body, s.room)
	return push(c, func() outcome {
		if !c.yes {
			return s.result(nil, "Nothing changed.")
		}
		return s.apply(plan, cfg, plain)
	})
}

// fit is a confirm body: head, tail and an empty line. A tail longer than the room is cut under
// a count of what is hidden; a room of 0 means no limit.
func fit(head, tail []string, room int) []string {
	if room > 0 {
		avail := max(room-len(head)-1, 3)
		if len(tail) > avail {
			hidden := len(tail) - avail + 1
			tail = append(tail[:avail-1:avail-1], fmt.Sprintf("… %d more line(s)", hidden))
		}
	}
	return append(append(head, tail...), "")
}

// apply writes the plan and reports how it went.
func (s *session) apply(plan app.Plan, cfg config.Config, plain []string) outcome {
	res, err := s.env.App.Apply(cfg, plan)
	if err != nil {
		return s.fail(err)
	}
	if len(res.Errors) > 0 {
		lines := []string{fmt.Sprintf("%d step(s) failed", len(res.Errors))}
		for _, e := range res.Errors {
			lines = append(lines, fmt.Sprintf("%s (%s): %s", e.Op.Label, s.env.App.Tildify(e.Op.Path), e.Err))
		}
		lines = append(lines, res.Notes...)
		return s.result(plain, lines...)
	}
	lines := append([]string{"Applied"}, res.Notes...)
	lines = append(lines, restartNote)
	if f := s.connect(cfg, lines...); f != nil {
		s.env.Report(append(append(slices.Clone(s.warns), plain...), lines...)...)
		return done(f)
	}
	return s.result(plain, append(lines, s.next(cfg)...)...)
}

// next is what the user still has to do after the install, one line each.
func (s *session) next(cfg config.Config) []string {
	if s.item == "" {
		return nil
	}
	return nextLines(s.env.App.NextSteps(cfg, s.item, s.project))
}

func nextLines(steps []string) []string {
	var out []string
	for _, step := range steps {
		out = append(out, "Next: "+step)
	}
	return out
}

// connect is the flow that offers to connect the repository when the install chose the plan repo mode there and it has
// no plan repo; else nil. lines are what the install said.
func (s *session) connect(cfg config.Config, lines ...string) tuiapp.Flow {
	if s.item != track.ID {
		return nil
	}
	tracking := cfg.Plans.Tracking
	if s.project != "" {
		tracking = cfg.RepoTracking[s.project]
	}
	if tracking != string(plansettings.TrackingPlanRepo) {
		return nil
	}
	dir := cmp.Or(s.project, s.cwd())
	offered := nextLines(track.ConnectSteps(s.env.App.Paths(), dir))
	rest := slices.DeleteFunc(s.next(cfg), func(step string) bool { return slices.Contains(offered, step) })
	return ConnectFlow(s.env, dir, lines, rest)
}

// formatPlan is the plan as text: a bold heading per runtime, then one line per op. It copies
// formatPlan of internal/cli, which this package may not import.
func (s *session) formatPlan(plan []ops.Planned, color bool) string {
	paint := func(code, text string) string {
		if !color {
			return text
		}
		return "\x1b[" + code + "m" + text + "\x1b[0m"
	}
	codes := map[ops.Action]string{
		ops.ActionCreate: "32", ops.ActionUpdate: "33", ops.ActionUnchanged: "2",
		ops.ActionSkip: "2", ops.ActionRemove: "31",
	}
	var lines []string
	var last tiers.Runtime
	for _, p := range plan {
		if p.Op.Runtime != last {
			lines = append(lines, paint("1", tiers.RuntimeLabels[p.Op.Runtime]))
			last = p.Op.Runtime
		}
		tag := fmt.Sprintf("%-9s", string(p.Action))
		if code := codes[p.Action]; code != "" {
			tag = paint(code, tag)
		}
		why := ""
		if p.Reason != "" {
			why = paint("2", " ("+p.Reason+")")
		}
		lines = append(lines, fmt.Sprintf("  %s %s%s %s", tag, p.Op.Label, why, paint("2", s.env.App.Tildify(p.Op.Path))))
	}
	return strings.Join(lines, "\n")
}

// visiblePlan drops an unchanged hook shim op that no hook entry in the plan needs. It copies
// visiblePlan of internal/cli.
func visiblePlan(plan []ops.Planned) []ops.Planned {
	if slices.ContainsFunc(plan, func(p ops.Planned) bool { return p.Op.Kind == manifest.KindJSONHook }) {
		return plan
	}
	return slices.DeleteFunc(slices.Clone(plan), func(p ops.Planned) bool {
		return p.Op.Item == hookcmd.ShimItem && p.Action == ops.ActionUnchanged
	})
}
