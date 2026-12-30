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

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

const (
	updateTitle  = "Update agent-config version"
	restoreTitle = "Restore the previous version"
	switchTitle  = "Switch the release channel"
)

// UpdateOptions are the selfupdate options of the flow; tests point them at a local release.
var UpdateOptions = func(env *tuiapp.Env) selfupdate.Options { return selfupdate.Options{} }

// ReapplyCommand is the child that re-applies the saved configuration with the new binary at exe.
var ReapplyCommand = func(exe string) *exec.Cmd {
	return selfupdate.ReapplyCommand(context.Background(), exe, nil)
}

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

// runMsg is one message of a running update: a progress line, or the final outcome.
type runMsg struct {
	id     uint64
	detail string
	out    *outcome
}

// outcome is what a finished update or restore did, with the warnings of saving the choice.
type outcome struct {
	res      selfupdate.Result
	warnings []string
}

// update is the Update agent-config version entry (selfUpdateFlow in TS src/tui.ts), and the
// Restore the previous version entry, and the switch the Channel tab opens.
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
	// choice is what a switch follows; zero in the other flows, which keep the saved channel.
	choice config.Channel
	// back is where a switch returns to; nil means the menu.
	back func() (tuiapp.Flow, tea.Cmd)
	// ctx ends when the user cancels the check, the download or the build.
	ctx       context.Context
	cancel    context.CancelFunc
	cancelled bool
	// lines are shown; reported ones are also printed after quit.
	lines   []string
	confirm *confirmPrompt
	events  chan runMsg

	// finished is closed when the running check, update or restore returns; unseen is set before
	// that, until the result is shown.
	mu       sync.Mutex
	finished chan struct{}
	unseen   *outcome
	// closed is set once the app quits: messages that were still queued then start nothing. Only the
	// app's own loop uses it.
	closed bool
}

// updateIDs numbers the update flows.
var updateIDs atomic.Uint64

// UpdateFlow opens the update flow: check, ask, update in this process (which re-applies
// the installed items), and offer to retry a re-apply that failed.
func UpdateFlow(env *tuiapp.Env) tuiapp.Flow {
	ctx, cancel := context.WithCancel(context.Background())
	return &update{look: look{env: env}, env: env, opts: UpdateOptions(env), id: updateIDs.Add(1), ctx: ctx, cancel: cancel}
}

// SwitchOptions are the options that follow choice, a release channel with an optional line or a
// branch to build.
func SwitchOptions(env *tuiapp.Env, choice config.Channel) selfupdate.Options {
	o := UpdateOptions(env)
	if choice.Name == config.ChannelBranch {
		o.Branch, o.Checkout = choice.Branch, choice.Checkout
	} else {
		o.Channel, o.Line = choice.Name, choice.Line
	}
	return o
}

// SwitchFlow opens the update flow for choice, which the user just picked: the same steps as
// UpdateFlow, and choice is saved in the configuration once the install follows it. When the user
// leaves it, back gives the flow to show.
func SwitchFlow(env *tuiapp.Env, choice config.Channel, back func() (tuiapp.Flow, tea.Cmd)) tuiapp.Flow {
	f := UpdateFlow(env).(*update)
	f.opts, f.choice, f.back = SwitchOptions(env, choice), choice, back
	return f
}

// RestoreFlow opens the restore flow: check the restore point, ask, and bring it back in this
// process, as `agent-config self-update --restore` does.
func RestoreFlow(env *tuiapp.Env) tuiapp.Flow {
	f := UpdateFlow(env).(*update)
	f.restoring = true
	return f
}

func (f *update) title() string {
	switch {
	case f.restoring:
		return restoreTitle
	case !f.choice.IsZero():
		return switchTitle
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
	opts, id, ctx, restoring := f.opts, f.id, f.ctx, f.restoring
	done := f.begin()
	found := make(chan checkMsg, 1)
	go func() {
		defer close(done)
		if restoring {
			c := selfupdate.CheckRestore(opts)
			found <- checkMsg{id: id, restore: &c}
			return
		}
		found <- checkMsg{id: id, check: selfupdate.CheckForUpdate(ctx, opts)}
	}()
	return tea.Batch(tea.WindowSize(), func() tea.Msg { return <-found })
}

// begin gives the channel that background work closes when it returns.
func (f *update) begin() chan struct{} {
	done := make(chan struct{})
	f.mu.Lock()
	f.finished = done
	f.mu.Unlock()
	return done
}

// Close cancels a running check, download or build and waits for it. A swap that has started, or a
// restore, runs to its end first, so quitting never leaves it half done, and its result is reported.
func (f *update) Close() {
	f.closed = true
	f.mu.Lock()
	done := f.finished
	f.mu.Unlock()
	if done == nil {
		return
	}
	f.cancel()
	<-done
	if o := f.take(); o != nil {
		f.tell(*o)
	}
}

// take returns the outcome that was not shown yet, once.
func (f *update) take() *outcome {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.unseen
	f.unseen = nil
	return o
}

// leave ends the flow: back to where a switch was opened, else to the menu.
func (f *update) leave() (tuiapp.Flow, tea.Cmd) {
	f.cancel()
	if f.back != nil {
		return f.back()
	}
	return nil, nil
}

// show adds a line to the view; say also reports it for after quit.
func (f *update) show(lines ...string) { f.lines = append(f.lines, lines...) }

func (f *update) say(lines ...string) {
	f.show(lines...)
	f.env.Report(lines...)
}

// Update implements tuiapp.Flow.
func (f *update) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	if f.closed || f.guard.handle(msg) || f.guard.ignores(msg) {
		return f, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width, f.height = msg.Width, msg.Height
	case checkMsg:
		if msg.id != f.id {
			return f, nil
		}
		if f.cancelled {
			return f.leave()
		}
		if msg.restore != nil {
			return f, f.restoreChecked(*msg.restore)
		}
		return f, f.checked(msg.check)
	case runMsg:
		if msg.id != f.id {
			return f, nil
		}
		if msg.out == nil {
			f.show(msg.detail)
			return f, f.next()
		}
		f.take()
		return f, f.ran(*msg.out)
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
		// The flow ends when the check has stopped, so that a new one never meets it.
		if esc {
			f.cancelled = true
			f.cancel()
		}
	case updAsk:
		if esc {
			return f.leave()
		}
		if f.confirm.key(k) {
			if !f.confirm.yes {
				return f.leave()
			}
			return f, f.start()
		}
	case updRunning:
		if esc && !f.restoring && !f.cancelled {
			f.cancelled = true
			f.show("Cancelling, unless the new version is already being put in place" + f.dots())
			f.cancel()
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
			return f.leave()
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
	switching := !f.choice.IsZero()
	switch {
	case switching && !c.Updatable && (!c.PackageManaged() || c.Refused()):
		f.say("Cannot switch to "+f.choice.String(), c.Reason)
	case c.PackageManaged():
		f.say(c.Summary())
	case !c.Updatable:
		f.say("This copy cannot update itself", c.Summary())
	case !c.NeedsRun():
		f.say(c.Summary())
		if switching {
			f.say(f.save(c.Install)...)
		}
	case c.Available:
		installed := c.Channel
		if switching && c.Install.Receipt != nil {
			installed = c.Install.Receipt.Follows().String()
		}
		f.show(fmt.Sprintf("Installed: v%s (%s)", c.Current, installed),
			fmt.Sprintf("Newest:    v%s (%s)", c.Latest, c.Repo), c.Summary())
		question := "Update agent-config now?"
		if switching {
			question = "Switch to " + f.choice.String() + " now?"
		}
		if b := c.Build; b != nil {
			// The commit stands in the question, which is never cut off the screen.
			question = fmt.Sprintf("Build and install commit %s of branch %s from %s? It is unsigned: nobody vouches for its code, which runs with your permissions.",
				b.ShortCommit(), b.Branch, b.Source())
		}
		f.confirm = newConfirm(f.look, question)
		f.confirm.yes = c.Build == nil
		f.stage = updAsk
		return f.guard.disarm()
	default:
		// Only the channel switch is left to save: the CLI does it without asking.
		return f.start()
	}
	f.stage = updDone
	return nil
}

// save records the choice in the configuration once in follows it, and returns the warnings.
func (f *update) save(in selfupdate.Install) []string {
	if err := selfupdate.SaveFollowed(f.env.App.Paths().ConfigPath(), in); err != nil {
		return []string{"warning: " + err.Error()}
	}
	return nil
}

// dots end the line of something that is still running.
func (f *update) dots() string {
	if f.env.Accessible {
		return "..."
	}
	return "…"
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
	switch {
	case f.restoring:
		f.show("", "Restoring…")
	case f.check.Build != nil:
		f.show("", "Building; this can take some minutes"+f.dots())
	case !f.choice.IsZero():
		f.show("", "Switching"+f.dots())
	default:
		f.show("", "Updating…")
	}
	events := make(chan runMsg, 64)
	f.events = events
	done := f.begin()
	opts, check, id, ctx := f.opts, f.check, f.id, f.ctx
	restoring, restore := f.restoring, f.restore
	opts.Progress = func(p selfupdate.Progress) {
		if p.Detail != "" {
			events <- runMsg{id: id, detail: p.Detail}
		}
	}
	go func() {
		defer close(done)
		var o outcome
		if restoring {
			o.res = selfupdate.Restore(context.Background(), restore, opts)
		} else {
			o.res = selfupdate.Run(ctx, check, opts)
			// Here, so that quitting during the swap saves the choice too.
			if o.res.Err == nil && !f.choice.IsZero() {
				o.warnings = f.save(check.Install)
				if cfg, err := f.env.App.LoadConfig(); err == nil {
					o.warnings = append(o.warnings, selfupdate.HiddenItems(cfg, o.res.Channel)...)
				}
			}
		}
		f.mu.Lock()
		f.unseen = &o
		f.mu.Unlock()
		events <- runMsg{id: id, out: &o}
	}()
	return f.next()
}

// next reads the next message of the running update.
func (f *update) next() tea.Cmd {
	events := f.events
	return func() tea.Msg { return <-events }
}

// tell shows and reports what an update or restore did.
func (f *update) tell(o outcome) {
	res := o.res
	if res.Err != nil && !res.Inconsistent && errors.Is(res.Err, context.Canceled) {
		f.say("Cancelled; the installed version did not change.")
		return
	}
	f.say(res.Message)
	f.say(res.Notes...)
	if res.Warning != "" {
		f.say("warning: " + res.Warning)
	}
	f.say(o.warnings...)
	if res.Err == nil && !res.Updated && f.check.Downgrade && !f.choice.IsZero() {
		f.say("To install the older release now, run `agent-config self-update --force`.")
	}
}

// ran handles the result of the update.
func (f *update) ran(o outcome) tea.Cmd {
	f.tell(o)
	res := o.res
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
		switch {
		case f.cancelled:
			b.WriteString("Cancelling" + f.dots())
		case f.restoring:
			b.WriteString("Checking the restore point…")
		case f.choice.Name == config.ChannelBranch && f.choice.Checkout == "":
			b.WriteString("Downloading branch " + f.choice.Branch + "; the first time can take some minutes" + f.dots())
		case !f.choice.IsZero():
			b.WriteString("Checking " + f.choice.String() + f.dots())
		default:
			b.WriteString("Checking for a new version…")
		}
		return wrapTo(f.env, f.width, b.String())
	}
	if len(f.lines) > 0 {
		b.WriteString(strings.Join(f.lines, "\n") + "\n")
	}
	return wrapTo(f.env, f.width, strings.TrimRight(b.String(), "\n"))
}
