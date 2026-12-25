package configscreen

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	"github.com/elvisgastelum/agent-config/internal/tui/admin"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// channelCheckTimeout bounds the look at the published releases that marks the rows.
const channelCheckTimeout = 30 * time.Second

// anyBranch stands for the branch in the commands shown before the user named one.
const anyBranch = "BRANCH"

// channelHints say in a few words what each release channel is.
var channelHints = map[string]string{
	version.ChannelStable:       "signed releases for everyone",
	version.ChannelDevelopment:  "signed builds of what comes next",
	version.ChannelExperimental: "signed builds of what is being tried out",
}

// channelRow is one choice of the Channel tab with what its last check found.
type channelRow struct {
	// choice has a Line only on a row of another release line, and no Branch on the branch row.
	choice config.Channel
	label  string
	hint   string
	// checking is true until the check answers.
	checking bool
	check    selfupdate.Check
	// reason says why the choice is not available, with the next command; "" when it is.
	reason string
}

func (r channelRow) branch() bool { return r.choice.Name == config.ChannelBranch }

// channelChecked is the result of checking one row. An answer of an older round is dropped.
type channelChecked struct {
	tab    *channel
	round  int
	row    int
	check  selfupdate.Check
	reason string
}

// branchStep is the entry step of the branch row; branchNone is no entry at all.
type branchStep int

const (
	branchNone branchStep = iota
	branchName
	branchCheckout
)

// channel is the Channel tab: it lists every channel and release line and the build of a branch,
// says why one is not available and what to run then, and opens the update flow for the one the
// user picks. That flow checks again, asks, switches and saves the choice; this tab changes nothing.
type channel struct {
	env    *tuiapp.Env
	screen *screen
	rows   []channelRow
	cursor int
	round  int
	width  int
	// installed is the install the rows are marked by.
	installed selfupdate.Install
	current   string

	step           branchStep
	name, checkout []rune
	// invalid is why the current step did not accept its input.
	invalid string
}

func newChannel(env *tuiapp.Env, s *screen) *channel {
	c := &channel{env: env, screen: s}
	running := version.ReleaseLine()
	add := func(line, prefix string) {
		for _, name := range []string{version.ChannelStable, version.ChannelDevelopment, version.ChannelExperimental} {
			c.rows = append(c.rows, channelRow{choice: config.Channel{Name: name, Line: line}, label: prefix + name, hint: channelHints[name]})
		}
	}
	add("", "")
	for _, line := range version.Lines() {
		if line != running {
			add(line, line+" line: ")
		}
	}
	c.rows = append(c.rows, channelRow{choice: config.Channel{Name: config.ChannelBranch}, label: "build of a branch", hint: "unsigned, compiled on this machine"})
	return c
}

func (c *channel) title() string { return "Channel" }

// capturing implements capturer: every key belongs to the entry while a step is active.
func (c *channel) capturing() bool { return c.step != branchNone }

// shown implements shower: the rows are checked the first time the tab shows.
func (c *channel) shown() tea.Cmd {
	if c.round > 0 {
		return nil
	}
	return c.refresh()
}

// refresh reads the install again and checks every row in the background.
func (c *channel) refresh() tea.Cmd {
	opts := admin.UpdateOptions(c.env)
	first := c.round == 0
	c.round++
	c.installed, c.current = opts.Installed(), opts.Current
	if c.current == "" {
		c.current = version.Version
	}
	if b := c.follows(); b.Name == config.ChannelBranch && len(c.name) == 0 {
		c.name, c.checkout = []rune(b.Branch), []rune(b.Checkout)
	}
	cmds := []tea.Cmd{tea.WindowSize()}
	for i := range c.rows {
		c.rows[i].checking, c.rows[i].reason = true, ""
		if first && c.isCurrent(c.rows[i]) {
			c.cursor = i
		}
		cmds = append(cmds, c.checkRow(i))
	}
	return tea.Batch(cmds...)
}

// checkRow is the command that checks row i. For the branch row it stays off the network: the
// branch itself is checked, which downloads it, only when the user picks one.
func (c *channel) checkRow(i int) tea.Cmd {
	choice := c.rows[i].choice
	msg := channelChecked{tab: c, round: c.round, row: i}
	if choice.Name == config.ChannelBranch {
		choice.Branch = anyBranch
		if b := c.follows(); b.Name == config.ChannelBranch {
			choice = b
		}
	}
	opts := admin.SwitchOptions(c.env, choice)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), channelCheckTimeout)
		defer cancel()
		if choice.Name == config.ChannelBranch {
			msg.reason = selfupdate.CannotBuild(ctx, opts)
			return msg
		}
		msg.check = selfupdate.CheckForUpdate(ctx, opts)
		// A package manager's own channel is no problem: its row says how to update.
		if !msg.check.Updatable && (!msg.check.PackageManaged() || msg.check.Refused()) {
			msg.reason = msg.check.Reason
		}
		return msg
	}
}

// receive implements receiver.
func (c *channel) receive(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		c.width = msg.Width
	case channelChecked:
		if msg.tab == c && msg.round == c.round {
			r := &c.rows[msg.row]
			r.checking, r.check, r.reason = false, msg.check, msg.reason
		}
	}
	return nil
}

// follows is the channel the install follows; zero when no receipt says it.
func (c *channel) follows() config.Channel {
	if c.installed.Receipt == nil {
		return config.Channel{}
	}
	return c.installed.Receipt.Follows()
}

// isCurrent reports whether the install follows the choice of r.
func (c *channel) isCurrent(r channelRow) bool {
	have, line := c.follows(), r.choice.Line
	if line == "" {
		line = version.ReleaseLine()
	}
	return have.Name == r.choice.Name && (r.branch() || have.Line == line)
}

func (c *channel) update(k tea.KeyMsg) tea.Cmd {
	if c.step != branchNone {
		return c.entry(k)
	}
	switch k.String() {
	case "up", "k":
		c.cursor = (c.cursor + len(c.rows) - 1) % len(c.rows)
	case "down", "j":
		c.cursor = (c.cursor + 1) % len(c.rows)
	case "enter":
		switch r := c.rows[c.cursor]; {
		case r.checking:
		case r.reason != "":
			return c.refresh()
		case r.branch():
			c.step, c.invalid = branchName, ""
		default:
			return c.open(r.choice)
		}
	}
	return nil
}

// open hands choice to the update flow, which comes back to this tab when nothing was installed.
func (c *channel) open(choice config.Channel) tea.Cmd {
	flow := admin.SwitchFlow(c.env, choice, func() (tuiapp.Flow, tea.Cmd) { return c.screen, c.refresh() })
	return func() tea.Msg { return openMsg{flow: flow} }
}

// entry handles a key while a step reads text. Esc goes one step back.
func (c *channel) entry(k tea.KeyMsg) tea.Cmd {
	field := &c.name
	if c.step == branchCheckout {
		field = &c.checkout
	}
	switch k.Type {
	case tea.KeyEsc:
		c.step, c.invalid = c.step-1, ""
	case tea.KeyEnter:
		return c.submit()
	case tea.KeyBackspace:
		if n := len(*field); n > 0 {
			*field = (*field)[:n-1]
		}
	case tea.KeyCtrlU:
		*field = nil
	case tea.KeyRunes, tea.KeySpace:
		r := k.Runes
		if len(r) == 0 {
			r = []rune{' '}
		}
		*field = append(*field, r...)
	}
	return nil
}

// submit checks the current step and moves on. A step that does not pass stays and says why.
func (c *channel) submit() tea.Cmd {
	choice := config.Channel{Name: config.ChannelBranch, Branch: strings.TrimSpace(string(c.name))}
	if c.step == branchName {
		if err := config.CheckBranch(choice.Branch); err != nil {
			c.invalid = err.Error()
			return nil
		}
		c.name = []rune(choice.Branch)
		c.step, c.invalid = branchCheckout, ""
		return nil
	}
	if path := strings.TrimSpace(string(c.checkout)); path != "" {
		abs, err := c.absolute(path)
		if err != nil {
			c.invalid = err.Error()
			return nil
		}
		choice.Checkout = abs
	}
	if err := choice.Check(); err != nil {
		c.invalid = err.Error()
		return nil
	}
	c.checkout = []rune(choice.Checkout)
	c.step, c.invalid = branchNone, ""
	return c.open(choice)
}

// absolute is the typed path without a leading ~, which no shell expands here.
func (c *channel) absolute(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~"+string(os.PathSeparator)) {
		path = filepath.Join(c.env.App.Paths().Home(), path[1:])
	}
	return filepath.Abs(path)
}

func (c *channel) view(l look) []string {
	if c.step != branchNone {
		return c.wrap(c.entryView(l))
	}
	follows := "it has no install receipt, so the channel is unknown"
	if f := c.follows(); !f.IsZero() {
		follows = "follows " + f.String()
	} else if m := c.installed.Manager(); m != "" {
		follows = "installed with " + m
	}
	lines := []string{l.bold("Release channel") + l.dim(" (agi v"+c.current+", "+follows+")")}
	for i, r := range c.rows {
		label := r.label
		if c.isCurrent(r) {
			label += " (current)"
		}
		state := l.dim(r.hint)
		switch {
		case r.checking:
			state = l.dim("checking" + dots(l))
		case r.reason != "":
			state = "unavailable"
		}
		marker, text := "  ", label
		if i == c.cursor {
			marker, text = l.cursor()+" ", l.current(label)
		}
		lines = append(lines, marker+text+"  "+state)
	}
	return c.wrap(append(append(lines, ""), c.detail(l)...))
}

// detail says what the choice under the cursor would do, or why it is not available.
func (c *channel) detail(l look) []string {
	r := c.rows[c.cursor]
	switch {
	case r.checking:
		return []string{"Checking what is available" + dots(l)}
	case r.reason != "":
		return []string{"Unavailable: " + r.reason, l.dim("Press enter to check again.")}
	case r.branch():
		return []string{"Enter asks for the branch, downloads it and shows its commit before anything is built."}
	case r.check.NeedsRun() && !r.check.Available:
		text := "Enter follows this channel; v" + r.check.Current + " stays installed"
		if r.check.Downgrade {
			text += ", because the newest release there, v" + r.check.Latest + ", is older"
		}
		return []string{text + "."}
	}
	return []string{r.check.Summary()}
}

func (c *channel) entryView(l look) []string {
	mark := func(on bool) string {
		if on {
			return l.cursor() + " "
		}
		return "  "
	}
	lines := []string{
		l.bold("Build of a branch"), "",
		mark(c.step == branchName) + "Branch: " + string(c.name),
	}
	if c.step == branchCheckout {
		lines = append(lines, mark(true)+"Local checkout: "+string(c.checkout), "",
			l.dim("The path of a git checkout that has the branch. Leave it empty to download the branch from "+selfupdate.Repo+"."))
	} else {
		lines = append(lines, "", l.dim("The name of a git branch of agent-config, such as main."))
	}
	if c.invalid != "" {
		lines = append(lines, "Not accepted: "+c.invalid)
	}
	return append(lines, l.dim("enter: next, esc: back, ctrl+u: clear"))
}

// wrap breaks lines at the terminal width, because the reasons are long. Accessible mode
// needs it too: the terminal output drops what is past the width.
func (c *channel) wrap(lines []string) []string {
	if c.width <= 0 {
		return lines
	}
	return strings.Split(ansi.Wrap(strings.Join(lines, "\n"), c.width, ""), "\n")
}

func dots(l look) string {
	if l.env.Accessible {
		return "..."
	}
	return "…"
}
