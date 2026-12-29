package plan

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/elvisgastelum/agent-config/internal/planstore"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// runKind is what a run does to each plan.
type runKind int

const (
	runImport runKind = iota
	runExport
)

const (
	phaseConfirm = iota
	phaseRun
	phaseDone
)

// runResult is the outcome of one target.
type runResult struct {
	id     string
	ok     bool
	text   string // what follows the mark
	report string // the line printed after the app quits
}

// runStep carries the outcome of one target.
type runStep struct{ res runResult }

// runFlow is the confirm, run and result screens of an import or an export, shared by the
// pickers and the plan page's actions.
type runFlow struct {
	screen
	env     *tuiapp.Env
	deps    Deps
	look    look
	kind    runKind
	targets []planstore.Summary
	// cancel returns from the confirm screen; done leaves the result screen.
	cancel func() (tuiapp.Flow, tea.Cmd)
	done   func() (tuiapp.Flow, tea.Cmd)
	// leave names what enter does on the result screen: "back" or "quit".
	leave string

	phase   int
	choice  int // 0 run, 1 cancel
	results []runResult
}

func newRun(env *tuiapp.Env, deps Deps, kind runKind, targets []planstore.Summary, leave string,
	cancel, done func() (tuiapp.Flow, tea.Cmd)) *runFlow {
	return &runFlow{env: env, deps: deps, look: look{env: env}, kind: kind, targets: targets, leave: leave, cancel: cancel, done: done}
}

func plansWord(n int) string {
	if n == 1 {
		return "1 plan"
	}
	return fmt.Sprintf("%d plans", n)
}

// Init implements tuiapp.Flow.
func (r *runFlow) Init() tea.Cmd { return tea.WindowSize() }

// Keys implements tuiapp.KeyLiner.
func (r *runFlow) Keys() string {
	switch r.phase {
	case phaseConfirm:
		return "↑/↓: move · enter: select · esc: back"
	case phaseRun:
		return "ctrl+c: quit"
	}
	return "enter: " + r.leave + " · esc: " + r.leave
}

// step runs the next target in a command, so Update never blocks.
func (r *runFlow) step() tea.Cmd {
	deps, kind, s := r.deps, r.kind, r.targets[len(r.results)]
	return func() tea.Msg { return runStep{res: runOne(deps, kind, s)} }
}

// firstLine is the first line of an error, which is what a result line can hold.
func firstLine(err error) string {
	return strings.TrimSpace(strings.SplitN(err.Error(), "\n", 2)[0])
}

func runOne(deps Deps, kind runKind, s planstore.Summary) runResult {
	res := runResult{id: s.ID}
	if kind == runImport {
		rep, err := deps.Import(deps.Ctx, deps.Info.Root, s.Plan)
		switch {
		case err != nil:
			res.text, res.report = firstLine(err), fmt.Sprintf("%s: %v", s.ID, err)
		case rep.InSync:
			res.ok, res.text = true, "in sync, nothing written"
			res.report = fmt.Sprintf("imported %s: nothing to import, the JSON plan in %s is in sync", s.ID, rep.Dir)
		default:
			res.ok, res.text = true, fmt.Sprintf("imported  %d records, %d new events", rep.Records, rep.Events)
			res.report = fmt.Sprintf("imported %s: %d records and %d new progress events to %s (%d written, %d removed); %s is its engine",
				s.ID, rep.Records, rep.Events, rep.Dir, rep.Written, rep.Removed, rep.Engine)
		}
		return res
	}
	rep, err := deps.Export(deps.Ctx, s.Plan, "")
	if err != nil {
		res.text, res.report = firstLine(err), fmt.Sprintf("%s: %v", s.ID, err)
		return res
	}
	res.ok, res.text = true, fmt.Sprintf("exported  %d records, %d events", rep.Records, rep.Events)
	res.report = fmt.Sprintf("exported %s: %d records and %d progress events to %s", s.ID, rep.Records, rep.Events, rep.Path)
	return res
}

// Update implements tuiapp.Flow.
func (r *runFlow) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		r.width, r.height = msg.Width, msg.Height
	case runStep:
		r.results = append(r.results, msg.res)
		if len(r.results) < len(r.targets) {
			return r, r.step()
		}
		r.phase = phaseDone
		for _, res := range r.results {
			r.env.Report(res.report)
		}
	case tea.KeyMsg:
		return r.key(msg)
	}
	return r, nil
}

func (r *runFlow) key(k tea.KeyMsg) (tuiapp.Flow, tea.Cmd) {
	switch r.phase {
	case phaseConfirm:
		switch k.String() {
		case "esc":
			return r.cancel()
		case "up", "k", "down", "j":
			r.choice = 1 - r.choice
		case "enter":
			if r.choice == 1 {
				return r.cancel()
			}
			r.phase = phaseRun
			return r, r.step()
		}
	case phaseDone:
		switch k.String() {
		case "enter", "esc":
			return r.done()
		}
	}
	return r, nil
}

// verb is the action word of the run.
func (k runKind) verb() string {
	if k == runImport {
		return "Import"
	}
	return "Export"
}

// View implements tuiapp.Flow.
func (r *runFlow) View() string {
	l := r.look
	width, height := r.dims()
	room := height - 4
	switch r.phase {
	case phaseRun:
		gerund := "Importing"
		if r.kind == runExport {
			gerund = "Exporting"
		}
		n := min(len(r.results)+1, len(r.targets))
		return fmt.Sprintf("%s %d of %d%s\n\n  %s", gerund, n, len(r.targets), l.ellipsis(), l.cut(r.targets[n-1].ID, width-2))
	case phaseDone:
		return r.resultView(width, room)
	}
	q := fmt.Sprintf("Export %s?", plansWord(len(r.targets)))
	if r.kind == runImport {
		head := fmt.Sprintf("Import %s into ", plansWord(len(r.targets)))
		q = head + l.cutLeft(r.deps.Info.Root, width-ansi.StringWidth(head)-1) + "?"
	}
	idW := 0
	for _, s := range r.targets {
		idW = max(idW, ansi.StringWidth(s.ID))
	}
	lines := []string{l.bold(l.cut(q, width))}
	show, more := capSection(len(r.targets), max(room-6, 3))
	for _, s := range r.targets[:show] {
		dest := ".plans/" + s.ID + "/"
		if r.kind == runExport {
			dest += planstore.ExportFile
			if s.Repo != nil {
				dest = s.ExportPath()
			}
		}
		lines = append(lines, l.cut("  "+l.fit(s.ID, idW)+"  "+l.to()+" "+dest, width))
	}
	if more {
		lines = append(lines, fmt.Sprintf("  %s %d more", l.ellipsis(), len(r.targets)-show))
	}
	note := "SQLite stays as the plan's engine (gitignored). Nothing is committed."
	if r.kind == runExport {
		note = "The plans stay JSON; export.sqlite is gitignored."
	}
	lines = append(lines, l.dim(l.cut(note, width)), "")
	for i, o := range []string{r.kind.verb(), "Cancel"} {
		if i == r.choice {
			lines = append(lines, l.cursor()+" "+l.current(o))
		} else {
			lines = append(lines, "  "+o)
		}
	}
	return strings.Join(lines, "\n")
}

func (r *runFlow) resultView(width, room int) string {
	l := r.look
	idW := 0
	imported := false
	for _, res := range r.results {
		idW = max(idW, ansi.StringWidth(res.id))
		imported = imported || (r.kind == runImport && res.ok)
	}
	show, more := capSection(len(r.results), max(room-2, 3))
	var lines []string
	for _, res := range r.results[:show] {
		mark := "✓"
		switch {
		case !res.ok && r.env.Accessible:
			mark = "failed"
		case !res.ok:
			mark = "✗"
		case r.env.Accessible:
			mark = "ok"
		}
		line := l.cut(mark+" "+l.fit(res.id, idW)+"  "+res.text, width)
		if !res.ok {
			line = l.red(line)
		}
		lines = append(lines, line)
	}
	if more {
		lines = append(lines, fmt.Sprintf("%s %d more", l.ellipsis(), len(r.results)-show))
	}
	if imported {
		lines = append(lines, "", "Next: review and commit .plans/ with the code.")
	}
	return strings.Join(lines, "\n")
}
