package tuicatalog

import (
	"os"
	"os/exec"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/items/track"
	"github.com/elvisgastelum/agent-config/internal/products"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// runChildren runs the commands of a connect flow; tests replace it.
var runChildren = tuiapp.RunChildren

// ConnectFlow offers to connect the repository of dir to the plan repo of a team, or to make one first. It is nil when
// the repository has one, and outside a repository. lines are shown above the question, and next, what else is left to
// do, at the end.
//
// It runs the commands of `agi run plan repo` on the terminal, so they ask there whether to trust a new remote.
func ConnectFlow(env *tuiapp.Env, dir string, lines, next []string) tuiapp.Flow {
	root := track.Unconnected(dir)
	if root == "" {
		return nil
	}
	s := newSession(env, "Connect a plan repo")
	question := env.App.Tildify(root) + " has no plan repo yet, so its plans stay in .plans. Connect it?"
	p := newSelect(s.look, question, []option{
		{value: "connect", label: "Connect", hint: "to the plan repo that your team has"},
		{value: "create", label: "Create", hint: "a plan repo for your team, in an empty git repository, and connect"},
		{value: "later", label: "Not now"},
	}, "connect")
	// The question and the options are always on the screen; lines get the rest of it.
	p.head = func() []string {
		ask, room := s.wrap([]string{question}), s.room()
		if len(lines) == 0 {
			return ask
		}
		if room > 0 {
			room -= len(ask) + len(p.opts)
		}
		return append(fit(nil, s.wrap(lines), room), ask...)
	}
	later := func() outcome {
		return s.result(nil, slices.Concat([]string{"Nothing was connected."}, track.ConnectSteps(env.App.Paths(), root), next)...)
	}
	ask := push(p, func() outcome {
		if p.value() == "later" {
			return later()
		}
		return s.askRemote(root, p.value() == "create", next)
	})
	ask.push.esc = later
	return s.w.start(ask)
}

func (s *session) askRemote(root string, create bool, next []string) outcome {
	p := newText(s.look, "URL of the plan repo", "git@github.com:team/plans.git", "", func(v string) string {
		if err := products.ValidatePlanRemote(strings.TrimSpace(v)); err != nil {
			return err.Error()
		}
		return ""
	})
	return push(p, func() outcome { return s.askProduct(root, strings.TrimSpace(p.value()), create, next) })
}

func (s *session) askProduct(root, remote string, create bool, next []string) outcome {
	message := "Product of this repository, by its id (empty when the plan repo has only one)"
	if create {
		message = "Id of the product of this repository, such as web"
	}
	p := newText(s.look, message, "web", "", func(v string) string {
		if v = strings.TrimSpace(v); v == "" && !create {
			return ""
		}
		if err := products.ValidateFolderID("product:", v); err != nil {
			return err.Error()
		}
		return ""
	})
	return push(p, func() outcome {
		product := strings.TrimSpace(p.value())
		connect := []string{"connect", remote}
		if product != "" {
			connect = append(connect, "--product", product)
		}
		list := [][]string{connect}
		if create {
			list = [][]string{{"create", remote, "--product", product}, connect}
		}
		return done(&connecting{s: s, root: root, commands: list, next: next})
	})
}

// connecting runs the commands of `agi run plan repo`, given by their arguments, and says how it went.
type connecting struct {
	s        *session
	root     string
	commands [][]string
	next     []string
}

// Init implements tuiapp.Flow.
func (c *connecting) Init() tea.Cmd {
	exe, err := os.Executable()
	if err != nil {
		return func() tea.Msg { return tuiapp.ChildDone{Err: err} }
	}
	var list []*exec.Cmd
	for _, args := range c.commands {
		cmd := exec.Command(exe, append([]string{"run", "plan", "repo"}, args...)...)
		cmd.Dir = c.root
		list = append(list, cmd)
	}
	return runChildren("connect", list...)
}

// Update implements tuiapp.Flow.
func (c *connecting) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	child, ok := msg.(tuiapp.ChildDone)
	if !ok {
		return c, nil
	}
	var lines []string
	if root := track.Unconnected(c.root); child.Err != nil || root != "" {
		lines = []string{"The repository was not connected. To try again in a terminal:"}
		for _, args := range c.commands {
			lines = append(lines, "  agi run plan repo "+strings.Join(args, " "))
		}
	} else {
		lines = []string{"Connected. Commit .plans/settings.json and merge it into the default branch, so your team has it too."}
	}
	f := c.s.result(nil, append(lines, c.next...)...).done
	return f, f.Init()
}

// View implements tuiapp.Flow.
func (c *connecting) View() string { return "Connecting…" }
