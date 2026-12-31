package admin

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

const uninstallTitle = "Uninstall"

type uninstallStage int

const (
	stageKind uninstallStage = iota
	stagePick
	stageConfirm
	stageForce
	stageResult
)

// kindOptions are the answers of the first question: by item, then by agent.
var kindOptions = []string{
	"Items: remove the items you pick, from every agent",
	"Agents: remove everything from the agents you pick",
}

// installedItem is one catalog entry the saved configuration or the manifest names.
type installedItem struct {
	key, item, project, label string
	// unknown is an item this version does not have.
	unknown  bool
	runtimes []tiers.Runtime
	// first is the place of its first manifest record, -1 with none.
	first int
}

// job is one uninstall to run; label is empty for the single selection covering whole agents.
type job struct {
	sel   app.Selection
	label string
}

// uninstall is the Uninstall menu entry: pick items or agents, confirm, undo, and offer to
// remove the files the user changed.
type uninstall struct {
	look
	env    *tuiapp.Env
	stage  uninstallStage
	guard  guard
	width  int
	height int
	// items and agents are what is installed, read once when the flow opens.
	items  []installedItem
	agents []tiers.Runtime
	// byItem is whether items are picked, rather than agents; kind is the highlighted answer.
	byItem  bool
	kind    int
	multi   *multiPrompt
	confirm *confirmPrompt
	// jobs are what Yes runs; notes are reported then. above is shown over that question.
	jobs  []job
	notes []string
	above []string
	// retry is the jobs that kept files, rerun with force on Yes.
	retry []job
	// lines are the result lines shown so far; each is also reported for after quit.
	lines []string
	// said holds the kept files and restore errors already reported.
	said map[string]bool
}

// UninstallFlow opens the Uninstall flow (uninstallFlow in TS src/tui.ts).
func UninstallFlow(env *tuiapp.Env) tuiapp.Flow {
	cfg, err := env.App.LoadConfig()
	if err != nil {
		return uninstallError(err)
	}
	// Not App.Status: it fails on a file it cannot parse, which would hide every other item.
	m, err := manifest.Load(env.App.Paths().StatePaths().Manifest)
	if err != nil {
		return uninstallError(err)
	}
	f := &uninstall{look: look{env: env}, env: env, said: map[string]bool{},
		items: installedItems(env.App, cfg, m.Records), agents: installedAgents(m.Records)}
	switch {
	case len(f.items) == 0 && len(f.agents) == 0:
		return tuiapp.TextFlow{Title: uninstallTitle, Lines: []string{"Nothing to uninstall."}}
	case len(f.agents) == 0:
		f.pick(true)
	case len(f.items) == 0:
		f.pick(false)
	}
	return f
}

func uninstallError(err error) tuiapp.Flow {
	return tuiapp.TextFlow{Title: uninstallTitle, Lines: []string{"error: " + err.Error()}}
}

// installedAgents are the runtimes with records, in manifest order.
func installedAgents(records []*manifest.Record) []tiers.Runtime {
	var out []tiers.Runtime
	for _, r := range records {
		if !slices.Contains(out, r.Runtime) {
			out = append(out, r.Runtime)
		}
	}
	return out
}

// installedItems is every entry the saved configuration or the records name, in catalog order
// with unknown items last, and user scope before projects.
func installedItems(a *app.App, cfg config.Config, records []*manifest.Record) []installedItem {
	runtimes, first := map[string][]tiers.Runtime{}, map[string]int{}
	add := func(key string, more ...tiers.Runtime) {
		have := runtimes[key]
		for _, r := range more {
			if !slices.Contains(have, r) {
				have = append(have, r)
			}
		}
		runtimes[key] = have
	}
	for _, e := range cfg.Catalog {
		add(catalog.EntryKey(e.Item, e.Project), e.Runtimes...)
	}
	for _, u := range cfg.Unknown {
		add(catalog.EntryKey(u.Item, u.Project), u.Runtimes...)
	}
	for i, r := range records {
		if key, ok := app.RecordKey(r); ok {
			add(key, r.Runtime)
			if _, ok := first[key]; !ok {
				first[key] = i
			}
		}
	}
	out := make([]installedItem, 0, len(runtimes))
	for key, rs := range runtimes {
		it := newInstalledItem(a, key, rs)
		it.first = -1
		if i, ok := first[key]; ok {
			it.first = i
		}
		out = append(out, it)
	}
	known := catalog.All()
	rank := func(i installedItem) int {
		if n := slices.IndexFunc(known, func(k catalog.Item) bool { return k.ID == i.item }); n >= 0 {
			return n
		}
		return len(known)
	}
	slices.SortFunc(out, func(x, y installedItem) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), cmp.Compare(x.item, y.item), cmp.Compare(x.project, y.project))
	})
	return out
}

func newInstalledItem(a *app.App, key string, runtimes []tiers.Runtime) installedItem {
	item, project := catalog.ParseEntryKey(key)
	_, ok := catalog.Lookup(item)
	return installedItem{key: key, item: item, project: project, unknown: !ok, runtimes: runtimes,
		label: app.EntryLabel(key, a.Tildify)}
}

// removalOrder is the order to remove items in. Composers go first: removing one re-applies the
// items it composes, which would put back an item removed just before it whose edited files were
// kept. The rest go newest first, because older records leave deleting a shared file to its creator,
// and only once nothing else is left in it.
func removalOrder(items []installedItem) []installedItem {
	out := slices.Clone(items)
	rank := func(i installedItem) int {
		if catalog.IsComposer(i.item) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(x, y installedItem) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), cmp.Compare(y.first, x.first))
	})
	return out
}

// pick opens the item picker, nothing checked, or the agent picker, everything checked.
func (f *uninstall) pick(byItem bool) {
	f.byItem, f.stage = byItem, stagePick
	if byItem {
		opts := make([]choice, len(f.items))
		for i, it := range f.items {
			opts[i] = choice{value: it.key, label: it.label}
		}
		f.multi = newMulti(f.look, "Which items do you want to uninstall?", opts, false)
		return
	}
	opts := make([]choice, len(f.agents))
	for i, r := range f.agents {
		opts[i] = choice{value: string(r), label: cmp.Or(tiers.RuntimeLabels[r], string(r))}
	}
	f.multi = newMulti(f.look, "Uninstall from which agents?", opts, true)
}

// picked sets the jobs of the picker's answer and returns the question confirming them.
func (f *uninstall) picked() string {
	values := f.multi.values()
	if f.byItem {
		for _, it := range removalOrder(f.items) {
			if slices.Contains(values, it.key) {
				f.jobs = append(f.jobs, job{sel: app.Selection{Key: it.key, Remember: true}, label: it.label})
			}
		}
		for _, it := range f.items {
			if slices.Contains(values, it.key) {
				f.above = append(f.above, it.label)
			}
		}
		return fmt.Sprintf("Remove %d item(s) and restore what they replaced?", len(f.jobs))
	}
	runtimes := make([]tiers.Runtime, len(values))
	for i, v := range values {
		runtimes[i] = tiers.Runtime(v)
	}
	f.jobs, f.notes = f.agentJobs(runtimes)
	f.above = f.notes
	return "Remove agent-config files and restore what they replaced?"
}

// agentJobs is what removing everything from the picked agents runs: one selection, unless an
// unknown item is installed for one of them. A file an unknown item shares between agents
// cannot be put back, because only the catalog can render it, so it is removed only whole, and
// a note says which ones stay.
func (f *uninstall) agentJobs(picked []tiers.Runtime) (jobs []job, notes []string) {
	isPicked := func(r tiers.Runtime) bool { return slices.Contains(picked, r) }
	affected := func(it installedItem) bool { return slices.ContainsFunc(it.runtimes, isPicked) }
	everything := len(picked) == len(f.agents)
	if !slices.ContainsFunc(f.items, func(it installedItem) bool { return it.unknown && affected(it) }) {
		return []job{{sel: app.Selection{Runtimes: picked, Everything: everything}}}, nil
	}
	for _, it := range removalOrder(f.items) {
		if !affected(it) {
			continue
		}
		sel := app.Selection{Key: it.key, Runtimes: picked, Everything: everything}
		if it.unknown {
			others := slices.ContainsFunc(it.runtimes, func(r tiers.Runtime) bool { return !isPicked(r) })
			if others && len(picked) < len(f.agents) {
				notes = append(notes, fmt.Sprintf("Left %s: it can only be removed from every agent at once. Pick it under Items.", it.label))
				continue
			}
			sel.Runtimes = nil
		}
		jobs = append(jobs, job{sel: sel, label: it.label})
	}
	return jobs, notes
}

// Init implements tuiapp.Flow.
func (f *uninstall) Init() tea.Cmd { return tea.WindowSize() }

// Update implements tuiapp.Flow.
func (f *uninstall) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	if f.guard.handle(msg) {
		return f, nil
	}
	if w, ok := msg.(tea.WindowSizeMsg); ok {
		f.width, f.height = w.Width, w.Height
		return f, nil
	}
	k, ok := msg.(tea.KeyMsg)
	if !ok || f.guard.ignores(msg) {
		return f, nil
	}
	var cmd tea.Cmd
	esc := k.String() == "esc"
	switch f.stage {
	case stageKind:
		if esc {
			return nil, nil
		}
		f.kindKey(k)
	case stagePick:
		if esc {
			return nil, nil
		}
		if f.multi.key(k) {
			cmd = f.ask()
		}
	case stageConfirm:
		// Esc and No change nothing and return to the menu.
		if esc {
			return nil, nil
		}
		if f.confirm.key(k) {
			if !f.confirm.yes {
				return nil, nil
			}
			cmd = f.first()
		}
	case stageForce:
		// Esc is No: the files stay.
		if esc {
			f.stage = stageResult
		} else if f.confirm.key(k) {
			if f.confirm.yes {
				f.run(f.retry, true)
			}
			f.stage = stageResult
		}
	case stageResult:
		switch k.String() {
		case "esc", "enter", "q":
			return nil, nil
		}
	}
	return f, cmd
}

func (f *uninstall) kindKey(k tea.KeyMsg) {
	switch k.String() {
	case "up", "k":
		f.kind = 0
	case "down", "j":
		f.kind = 1
	case "enter":
		f.pick(f.kind == 0)
	}
}

// ask confirms the picker's answer; the command it returns arms that question. With nothing
// left to run, the notes are the result.
func (f *uninstall) ask() tea.Cmd {
	question := f.picked()
	if len(f.jobs) == 0 {
		f.sayNotes()
		f.stage = stageResult
		return nil
	}
	f.confirm = newConfirm(f.look, question)
	f.stage = stageConfirm
	return f.guard.disarm()
}

// say shows a line and reports it for after quit.
func (f *uninstall) say(line string) {
	f.lines = append(f.lines, line)
	f.env.Report(line)
}

// sayOnce says line unless something with the same id was already said.
func (f *uninstall) sayOnce(id, line string) {
	if !f.said[id] {
		f.said[id] = true
		f.say(line)
	}
}

func (f *uninstall) sayNotes() { f.sayAll(f.notes) }

func (f *uninstall) sayAll(lines []string) {
	for _, l := range lines {
		f.say(l)
	}
}

// sayKept reports each kept file once: two jobs can both keep the hook shim.
func (f *uninstall) sayKept(results []ops.UndoResult) {
	for _, r := range results {
		path := f.env.App.Tildify(r.Record.Path)
		f.sayOnce(path+"\x00"+r.Record.Label, fmt.Sprintf("Kept %s: %s", path, r.Note))
	}
}

func (f *uninstall) sayRestore(errs []ops.OpError) {
	for _, e := range errs {
		line := fmt.Sprintf("Could not restore %s (%s): %s", e.Op.Label, f.env.App.Tildify(e.Op.Path), e.Err)
		f.sayOnce(line, line)
	}
}

// kept is the number of results whose files were kept because the user changed them.
func kept(o app.UninstallOutcome) int { return len(o.Kept()) }

// first runs the jobs without force and offers to remove the kept files; the command it
// returns arms that question.
func (f *uninstall) first() tea.Cmd {
	f.sayNotes()
	f.retry = f.run(f.jobs, false)
	if len(f.retry) == 0 {
		f.stage = stageResult
		return nil
	}
	f.confirm = newConfirm(f.look, "Remove the files you changed too?")
	f.stage = stageForce
	return f.guard.disarm()
}

// run uninstalls every job, going on after an error, and returns those that kept files. Items
// are reported one by one on the first run; everything else is reported as one total.
func (f *uninstall) run(jobs []job, force bool) (keptIn []job) {
	perItem := f.byItem && !force
	undone, found, failed := 0, 0, false
	var left []ops.UndoResult
	var restore []ops.OpError
	var notes []string
	for i, j := range jobs {
		j.sel.Followed = i < len(jobs)-1
		out, err := f.env.App.UninstallSelection(j.sel, force)
		if err != nil {
			failed = true
			f.sayError(j.label, err)
		}
		n := len(out.Results) - kept(out)
		undone += n
		found += len(out.Results)
		// After an error, forcing would also remove edited files the run never reached or named.
		if err == nil && kept(out) > 0 {
			keptIn = append(keptIn, j)
		}
		if !perItem {
			left = append(left, out.Kept()...)
			restore = append(restore, out.RestoreErrors...)
			notes = append(notes, out.Notes...)
			continue
		}
		switch {
		case len(out.Results) > 0:
			f.say(fmt.Sprintf("%s: undid %d change(s).", j.label, n))
		case err == nil:
			f.say(j.label + ": no files to remove, forgot its saved entry.")
		}
		f.sayKept(out.Kept())
		f.sayAll(out.Notes)
		f.sayRestore(out.RestoreErrors)
	}
	if perItem {
		return keptIn
	}
	if !failed || found > 0 {
		total := "Undid %d change(s)."
		if force {
			total = "Removed %d more."
		}
		f.say(fmt.Sprintf(total, undone))
	}
	if !force {
		f.sayKept(left)
	}
	f.sayAll(notes)
	f.sayRestore(restore)
	return keptIn
}

func (f *uninstall) sayError(label string, err error) {
	if label != "" {
		label += ": "
	}
	f.say("error: " + label + err.Error())
}

// View implements tuiapp.Flow.
func (f *uninstall) View() string {
	switch f.stage {
	case stagePick:
		return pickerView(f.env, f.width, f.height, f.multi)
	case stageConfirm:
		return questionView(f.env, f.width, f.height, uninstallTitle, f.above, f.confirm.view())
	case stageForce:
		return questionView(f.env, f.width, f.height, uninstallTitle, f.lines, f.confirm.view())
	}
	var b strings.Builder
	b.WriteString(uninstallTitle + "\n\n")
	if f.stage == stageKind {
		b.WriteString(f.kindView())
	} else {
		b.WriteString(strings.Join(f.lines, "\n"))
	}
	return wrapTo(f.env, f.width, strings.TrimRight(b.String(), "\n"))
}

func (f *uninstall) kindView() string {
	lines := []string{"What do you want to uninstall?"}
	for i, o := range kindOptions {
		mark := "  "
		if i == f.kind {
			mark, o = f.cursor()+" ", f.sgr("1;36", o)
		}
		lines = append(lines, mark+o)
	}
	return strings.Join(lines, "\n")
}

// pickerView is a picker under the title. The shell keeps only the top height-4 rows of a body,
// so options that do not fit are shown as a window around the current one. An unknown height (0)
// or accessible mode shows them all.
func pickerView(env *tuiapp.Env, width, height int, p *multiPrompt) string {
	rows := func(s string) []string { return strings.Split(wrapTo(env, width, s), "\n") }
	// the prompt is its message, one line per option, then any error
	lines := strings.Split(p.view(), "\n")
	out := append(rows(uninstallTitle), "")
	out = append(out, rows(lines[0])...)
	var tail []string
	for _, l := range lines[1+len(p.opts):] {
		tail = append(tail, rows(l)...)
	}
	opts := make([][]string, len(p.opts))
	total := 0
	for i := range opts {
		opts[i] = rows(lines[1+i])
		total += len(opts[i])
	}
	start, end := 0, len(opts)
	if avail := height - 4 - len(out) - len(tail); height > 0 && !env.Accessible && total > avail {
		// two rows are for the notes about the options out of view
		start, end = window(opts, p.cur, avail-2)
	}
	if start > 0 {
		out = append(out, fmt.Sprintf("… %d more above", start))
	}
	for _, o := range opts[start:end] {
		out = append(out, o...)
	}
	if end < len(opts) {
		out = append(out, fmt.Sprintf("… %d more below", len(opts)-end))
	}
	return strings.Join(append(out, tail...), "\n")
}

// window is the range of options around cur whose rows fit in avail; cur is always in it.
func window(opts [][]string, cur, avail int) (start, end int) {
	start, end = cur, cur+1
	used := len(opts[cur])
	for grew := true; grew; {
		grew = false
		if end < len(opts) && used+len(opts[end]) <= avail {
			used += len(opts[end])
			end++
			grew = true
		}
		if start > 0 && used+len(opts[start-1]) <= avail {
			start--
			used += len(opts[start])
			grew = true
		}
	}
	return start, end
}
