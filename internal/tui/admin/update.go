package admin

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

const (
	updateTitle  = "Update agent-config version"
	restoreTitle = "Restore the previous version"
)

// UpdateOptions are the selfupdate options of the flow; tests point them at a local release.
var UpdateOptions = func(env *tuiapp.Env) selfupdate.Options { return selfupdate.Options{} }

// ReapplyCommand is the child that re-applies the saved configuration with the new binary at exe.
var ReapplyCommand = func(exe string) *exec.Cmd { return exec.Command(exe, "install", "--yes") }

type updateStage int

const (
	updChecking updateStage = iota
	updAsk
	updRunning
	updReapply
	updReapplying
	updDone
)

// checkMsg is the result of the update check.
type checkMsg struct {
	id    uint64
	check selfupdate.Check
	// restore is set instead of check in a restore flow.
	restore *selfupdate.RestoreCheck
}

// runMsg is one message of a running update: a progress line, or the final result.
type runMsg struct {
	id     uint64
	detail string
	res    *selfupdate.Result
}

// update is the Update agent-config version entry (selfUpdateFlow in TS src/tui.ts), and the
// Restore the previous version entry.
type update struct {
	look
	env  *tuiapp.Env
	opts selfupdate.Options
	// id tags the messages of this flow, so one from an earlier flow is ignored.
	id     uint64
	guard  guard
	width  int
	height int
	stage  updateStage
	check  selfupdate.Check
	// restoring is true in a restore flow, where restore is the check result.
	restoring bool
	restore   selfupdate.RestoreCheck
	// lines are shown; reported ones are also printed after quit.
	lines   []string
	confirm *confirmPrompt
	events  chan runMsg

	mu       sync.Mutex
	finished chan struct{}
}

// updateIDs numbers the update flows.
var updateIDs atomic.Uint64

// UpdateFlow opens the update flow: check, ask, update in this process (which re-applies
// the installed items), and offer to retry a re-apply that failed.
func UpdateFlow(env *tuiapp.Env) tuiapp.Flow {
	return &update{look: look{env: env}, env: env, opts: UpdateOptions(env), id: updateIDs.Add(1)}
}

// RestoreFlow opens the restore flow: check the restore point, ask, and bring it back in this
// process, as `agent-config self-update --restore` does.
func RestoreFlow(env *tuiapp.Env) tuiapp.Flow {
	f := UpdateFlow(env).(*update)
	f.restoring = true
	return f
}

func (f *update) title() string {
	if f.restoring {
		return restoreTitle
	}
	return updateTitle
}

// executable is the agi that the flow replaces.
func (f *update) executable() string {
	if f.restoring {
		return f.restore.Install.Executable
	}
	return f.check.Install.Executable
}

// Init implements tuiapp.Flow.
func (f *update) Init() tea.Cmd {
	opts, id := f.opts, f.id
	if f.restoring {
		return tea.Batch(tea.WindowSize(), func() tea.Msg {
			c := selfupdate.CheckRestore(opts)
			return checkMsg{id: id, restore: &c}
		})
	}
	return tea.Batch(tea.WindowSize(), func() tea.Msg {
		return checkMsg{id: id, check: selfupdate.CheckForUpdate(context.Background(), opts)}
	})
}

// Close waits for a running update, so quitting never leaves a half-done swap.
func (f *update) Close() {
	f.mu.Lock()
	done := f.finished
	f.mu.Unlock()
	if done != nil {
		<-done
	}
}

// show adds a line to the view; say also reports it for after quit.
func (f *update) show(lines ...string) { f.lines = append(f.lines, lines...) }

func (f *update) say(lines ...string) {
	f.show(lines...)
	f.env.Report(lines...)
}

// Update implements tuiapp.Flow.
func (f *update) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	if f.guard.handle(msg) || f.guard.ignores(msg) {
		return f, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width, f.height = msg.Width, msg.Height
	case checkMsg:
		if msg.id != f.id {
			return f, nil
		}
		if msg.restore != nil {
			return f, f.restoreChecked(*msg.restore)
		}
		return f, f.checked(msg.check)
	case runMsg:
		if msg.id != f.id {
			return f, nil
		}
		if msg.res == nil {
			f.show(msg.detail)
			return f, f.next()
		}
		return f, f.ran(*msg.res)
	case tuiapp.ChildDone:
		if msg.Tag != "reapply" {
			return f, nil
		}
		if msg.Err != nil {
			code := -1
			var ee *exec.ExitError
			if errors.As(msg.Err, &ee) {
				code = ee.ExitCode()
			}
			f.say(fmt.Sprintf("Re-applying exited with code %d; run `agent-config install` to retry.", code))
		}
		return f, f.quit()
	case tea.KeyMsg:
		return f.key(msg)
	}
	return f, nil
}

func (f *update) key(k tea.KeyMsg) (tuiapp.Flow, tea.Cmd) {
	esc := k.String() == "esc"
	switch f.stage {
	case updChecking:
		if esc {
			return nil, nil
		}
	case updAsk:
		if esc {
			return nil, nil
		}
		if f.confirm.key(k) {
			if !f.confirm.yes {
				return nil, nil
			}
			return f, f.start()
		}
	case updReapply:
		if esc {
			return f, f.quit()
		}
		if f.confirm.key(k) {
			if !f.confirm.yes {
				return f, f.quit()
			}
			f.stage = updReapplying
			return f, tuiapp.RunChild("reapply", ReapplyCommand(f.executable()))
		}
	case updDone:
		switch k.String() {
		case "esc", "enter", "q":
			return nil, nil
		}
	}
	return f, nil
}

// checked decides what the check result needs.
func (f *update) checked(c selfupdate.Check) tea.Cmd {
	f.check = c
	if c.Warning != "" {
		f.say("warning: " + c.Warning)
	}
	switch {
	case c.PackageManaged():
		f.say(c.Summary())
	case !c.Updatable:
		f.say("This copy cannot update itself", c.Summary())
	case !c.NeedsRun():
		f.say(c.Summary())
	case c.Available:
		f.show(fmt.Sprintf("Installed: v%s (%s)", c.Current, c.Channel),
			fmt.Sprintf("Newest:    v%s (%s)", c.Latest, c.Repo), c.Summary())
		f.confirm = newConfirm(f.look, "Update agent-config now?")
		f.stage = updAsk
		return f.guard.disarm()
	default:
		// Only the channel switch is left to save: the CLI does it without asking.
		return f.start()
	}
	f.stage = updDone
	return nil
}

// restoreChecked asks before it brings back what the check found.
func (f *update) restoreChecked(c selfupdate.RestoreCheck) tea.Cmd {
	f.restore = c
	if !c.Restorable {
		f.say(c.Summary())
		f.stage = updDone
		return nil
	}
	f.show(c.Summary(), "The installed version and its configuration are kept, so a second restore brings them back.")
	f.confirm = newConfirm(f.look, "Restore the previous version now?")
	f.stage = updAsk
	return f.guard.disarm()
}

// start runs the update or the restore in a goroutine; its progress and result come back as runMsg.
func (f *update) start() tea.Cmd {
	f.stage = updRunning
	if f.restoring {
		f.show("", "Restoring…")
	} else {
		f.show("", "Updating…")
	}
	events := make(chan runMsg, 64)
	done := make(chan struct{})
	f.events = events
	f.mu.Lock()
	f.finished = done
	f.mu.Unlock()
	opts, check, id := f.opts, f.check, f.id
	restoring, restore := f.restoring, f.restore
	opts.Progress = func(p selfupdate.Progress) {
		if p.Detail != "" {
			events <- runMsg{id: id, detail: p.Detail}
		}
	}
	go func() {
		defer close(done)
		var res selfupdate.Result
		if restoring {
			res = selfupdate.Restore(context.Background(), restore, opts)
		} else {
			res = selfupdate.Run(context.Background(), check, opts)
		}
		events <- runMsg{id: id, res: &res}
	}()
	return f.next()
}

// next reads the next message of the running update.
func (f *update) next() tea.Cmd {
	events := f.events
	return func() tea.Msg { return <-events }
}

// ran handles the result of the update.
func (f *update) ran(res selfupdate.Result) tea.Cmd {
	f.say(res.Message)
	f.say(res.Notes...)
	if res.Warning != "" {
		f.say("warning: " + res.Warning)
	}
	if res.Err != nil || !res.Updated {
		f.stage = updDone
		return nil
	}
	if res.Reapplied {
		f.say("Re-applied the installed items with it. Restart running agent sessions to load them.")
		return f.quit()
	}
	// A warning without a re-apply means it failed; no warning means there was nothing to re-apply.
	if res.Warning != "" {
		f.confirm = newConfirm(f.look, "Try to re-apply your saved configuration with "+f.newVersion()+" again?")
		f.stage = updReapply
		return f.guard.disarm()
	}
	return f.quit()
}

func (f *update) newVersion() string {
	if f.restoring {
		return "the restored version"
	}
	return "the new version"
}

// quit ends the app after an update: the new version starts on the next run.
func (f *update) quit() tea.Cmd {
	f.stage = updDone
	f.say("Start agent-config again to use " + f.newVersion() + ".")
	return tuiapp.Quit(tuiapp.ExitOK)
}

// View implements tuiapp.Flow.
func (f *update) View() string {
	if f.stage == updAsk || f.stage == updReapply {
		return questionView(f.env, f.width, f.height, f.title(), f.lines, f.confirm.view())
	}
	var b strings.Builder
	b.WriteString(f.title() + "\n\n")
	if f.stage == updChecking {
		if f.restoring {
			b.WriteString("Checking the restore point…")
		} else {
			b.WriteString("Checking for a new version…")
		}
		return wrapTo(f.env, f.width, b.String())
	}
	if len(f.lines) > 0 {
		b.WriteString(strings.Join(f.lines, "\n") + "\n")
	}
	return wrapTo(f.env, f.width, strings.TrimRight(b.String(), "\n"))
}
