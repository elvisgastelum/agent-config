package cli

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	"github.com/elvisgastelum/agent-config/internal/products"
	"github.com/elvisgastelum/agent-config/internal/sprint"
)

// sprintNow is the clock that dates a new sprint and a new roadmap; tests override it.
var sprintNow = time.Now

// sprintSub is a subcommand of run sprint: how many operands it takes (max -1 is any number) and what they are.
type sprintSub struct {
	name     string
	json     bool
	min, max int
	takes    string
	run      func(cmd *cobra.Command, s sprintRepo, args []string) error
}

// sprintSubs are the subcommands in the order of messages.
var sprintSubs = []sprintSub{
	{"next", true, 0, 0, "no argument", sprintNext},
	{"new", false, 0, 1, "at most the first day as YYYY-MM-DD", sprintNewPage},
	{"roadmap", false, 0, 0, "no argument", sprintRoadmap},
	{"backlog", true, 0, 0, "no argument", sprintBacklog},
	{"take", false, 2, -1, "a sprint label and at least one ticket", sprintTake},
	{"drop", false, 1, -1, "at least one ticket", sprintDrop},
	{"tally", true, 0, 1, "at most a sprint label", sprintTally},
	{"remove", false, 1, 1, "exactly one sprint label, roadmap or page", sprintRemove},
}

func init() {
	register("sprint", registration{
		build: newSprintCommand,
		usage: []usageLine{
			{form: "sprint next [--json]", text: "print the next sprint (sprint-YYYY-NN), its days and where its\n" +
				"capacity comes from"},
			{form: "sprint new [<first day>]", text: "make the page of the next sprint in the plan repo from the\n" +
				"template and share it"},
			{form: "sprint roadmap", text: "make the roadmap in the plan repo from the template"},
			{form: "sprint backlog [--json]", text: "list the tickets of the active plans that are not done"},
			{form: "sprint take <label> <ticket>...", text: "put tickets into a sprint"},
			{form: "sprint drop <ticket>...", text: "take tickets out of their sprint"},
			{form: "sprint tally [<label>] [--json]", text: "print the points of a sprint done and in progress, from the\n" +
				"tickets of the plan repo (default: the open sprint)"},
			{form: "sprint remove <label|roadmap|page>", text: "remove a sprint page or the roadmap from the plan repo, for\n" +
				"everyone"},
		},
	})
}

func newSprintCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sprint",
		Short: "plan the sprints of the plan repo and tally their points",
		Args:  cobra.ArbitraryArgs,
		RunE:  runSprint,
	}
	useGlobalFlags(cmd)
	return cmd
}

// sprintSubNames are the names of the subcommands, in the order of sprintSubs.
func sprintSubNames() []string {
	names := make([]string, len(sprintSubs))
	for i, s := range sprintSubs {
		names[i] = s.name
	}
	return names
}

func runSprint(cmd *cobra.Command, args []string) error {
	names := sprintSubNames()
	if len(args) == 0 {
		return usageErrorf("run sprint needs a subcommand: %s", orList(names))
	}
	at := slices.Index(names, args[0])
	if at < 0 {
		return usageErrorf("unknown run sprint subcommand %q; expected %s", args[0], orList(names))
	}
	sub, args := sprintSubs[at], args[1:]
	var flags []string
	if sub.json {
		flags = []string{"json"}
	}
	if err := refuseSubcommandFlags(newFlagValues(cmd), "sprint", sub.name, flags); err != nil {
		return err
	}
	if len(args) < sub.min || sub.max >= 0 && len(args) > sub.max {
		return usageErrorf("run sprint %s takes %s", sub.name, sub.takes)
	}
	s, err := openSprintRepo(cmd)
	if err != nil {
		return err
	}
	return sub.run(cmd, s, args)
}

// sprintRepo is the plan repo that a sprint command works on.
type sprintRepo struct {
	store planstore.Store
	dir   string // the folder of the pages
}

// openSprintRepo finds the plan repo of the current folder. Sprints live only there: a repository that is not connected
// gets an error, which also names the pages that a company folder of the old products.json has.
func openSprintRepo(cmd *cobra.Command) (sprintRepo, error) {
	wd, err := os.Getwd()
	if err != nil {
		return sprintRepo{}, failure(err)
	}
	store, err := openPlanStore(cmd, "")
	var outside *planstore.NotInRepoError
	if err != nil && !errors.As(err, &outside) {
		return sprintRepo{}, failure(err)
	}
	if store.Repo == nil {
		var err error = &planrepo.NotConnectedError{Root: wd}
		if file, e := products.DefaultPath(); e == nil {
			if f, e := products.Load(file); e == nil && f.Company != nil {
				err = fmt.Errorf("%w\nagi run sprint no longer reads the sprint pages in %s; in a connected repository, agi run plan move --pages copies them into the plan repo", err, f.Company.Path)
			}
		}
		return sprintRepo{}, &ExitError{Code: ExitUsage, Err: err}
	}
	return sprintRepo{store, filepath.Join(store.Repo.Root, planrepo.SprintsDir)}, nil
}

// pages reads the sprint pages under the lock of the clone.
func (s sprintRepo) pages(cmd *cobra.Command) ([]sprint.Page, error) {
	_, leave, err := s.store.Repo.Enter(cmd.Context())
	if err != nil {
		return nil, err
	}
	defer leave()
	return sprint.ReadPages(s.dir)
}

// next works out the next sprint. first is its first day, or zero for the day that follows from the pages.
func (s sprintRepo) next(first time.Time) (*sprint.NextResult, error) {
	settings, _, err := planrepo.Load(s.store.Repo.Root)
	if err != nil {
		return nil, err
	}
	pages, err := sprint.ReadPages(s.dir)
	if err != nil {
		return nil, err
	}
	if first.IsZero() {
		first = sprint.NextStart(pages, sprintNow(), settings.SprintDays)
	}
	return sprint.Next(pages, first, settings.SprintDays)
}

func sprintNext(cmd *cobra.Command, s sprintRepo, _ []string) error {
	_, leave, err := s.store.Repo.Enter(cmd.Context())
	if err != nil {
		return failure(err)
	}
	defer leave()
	res, err := s.next(time.Time{})
	if err != nil {
		return failure(err)
	}
	out := cmd.OutOrStdout()
	start, end := res.Start.Format(time.DateOnly), res.End.Format(time.DateOnly)
	if newFlagValues(cmd).flag("json") {
		return writeJSON(out, struct {
			Label    string          `json:"label"`
			Start    string          `json:"start"`
			End      string          `json:"end"`
			Folder   string          `json:"folder"`
			Capacity sprint.Capacity `json:"capacity"`
		}{res.Label, start, end, s.dir, res.Capacity})
	}
	_, err = fmt.Fprintf(out, "%s\n%s to %s\n%s\n", res.Label, start, end, capacityText(res.Capacity))
	return err
}

func capacityText(c sprint.Capacity) string {
	if c.Points == nil {
		return fmt.Sprintf("capacity: estimate (%d of 3 sprint pages with velocity)", len(c.Pages))
	}
	parts := make([]string, len(c.Pages))
	for i, p := range c.Pages {
		parts[i] = fmt.Sprintf("%s: %d", p.Label, p.VelocityDone)
	}
	return fmt.Sprintf("capacity: mean of last 3: %s points (%s)", strconv.FormatFloat(*c.Points, 'f', 1, 64), strings.Join(parts, ", "))
}

func sprintNewPage(cmd *cobra.Command, s sprintRepo, args []string) error {
	var first time.Time
	if len(args) == 1 {
		var err error
		if first, err = time.Parse(time.DateOnly, args[0]); err != nil || first.IsZero() {
			return usageErrorf("the first day must be a date as YYYY-MM-DD, got %q", args[0])
		}
	}
	in, leave, err := s.store.Repo.Enter(cmd.Context())
	if err != nil {
		return failure(err)
	}
	defer leave()
	res, err := s.next(first)
	if err != nil {
		return failure(err)
	}
	text, err := sprint.NewPage(res)
	if err != nil {
		return failure(err)
	}
	if err := s.store.Repo.AddPage(in, path.Join(planrepo.SprintsDir, res.Label+".md"), text); err != nil {
		return failure(err)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n%s\n", res.Label, filepath.Join(s.dir, res.Label+".md"))
	return err
}

func sprintRoadmap(cmd *cobra.Command, s sprintRepo, _ []string) error {
	in, leave, err := s.store.Repo.Enter(cmd.Context())
	if err != nil {
		return failure(err)
	}
	defer leave()
	text, err := sprint.NewRoadmap(sprintNow())
	if err != nil {
		return failure(err)
	}
	if err := s.store.Repo.AddPage(in, path.Join(planrepo.SprintsDir, sprint.RoadmapName), text); err != nil {
		return failure(err)
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), filepath.Join(s.dir, sprint.RoadmapName))
	return err
}

// team reads the plans, and says on stderr why one cannot be read.
func (s sprintRepo) team(cmd *cobra.Command) ([]planstore.TeamPlan, error) {
	plans, err := s.store.Team(cmd.Context(), nil)
	for _, p := range plans {
		if p.Err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: plan %s: %s\n", planstore.PlainText(p.ID, 0), planstore.PlainText(p.Err.Error(), 0))
		}
	}
	return plans, err
}

func sprintBacklog(cmd *cobra.Command, s sprintRepo, _ []string) error {
	plans, err := s.team(cmd)
	if err != nil {
		return failure(err)
	}
	return sprintPrint(cmd, sprint.Open(plans))
}

func sprintPrint(cmd *cobra.Command, res interface{ Text() string }) error {
	if newFlagValues(cmd).flag("json") {
		return writeJSON(cmd.OutOrStdout(), res)
	}
	_, err := fmt.Fprint(cmd.OutOrStdout(), res.Text())
	return err
}

func sprintTally(cmd *cobra.Command, s sprintRepo, args []string) error {
	if len(args) == 1 && !sprint.ValidLabel(args[0]) {
		return badLabel(args[0])
	}
	pages, err := s.pages(cmd)
	if err != nil {
		return failure(err)
	}
	var page *sprint.Page
	label := ""
	if len(args) == 1 {
		label = args[0]
		page = sprint.PageOf(pages, label)
	} else if page = sprint.OpenPage(pages); page != nil {
		label = page.Label
	} else {
		return failure(errors.New("the plan repo has no open sprint, which is a sprint page without velocity_done; name the sprint, or make a page with: agi run sprint new"))
	}
	plans, err := s.team(cmd)
	if err != nil {
		return failure(err)
	}
	res := sprint.Tally(label, page, plans)
	if page == nil && len(res.Tickets)+len(res.Excluded) == 0 {
		return failure(fmt.Errorf("the plan repo has no page of %s and no ticket in it", label))
	}
	return sprintPrint(cmd, res)
}

func badLabel(label string) error {
	return usageErrorf("%q is not the label of a sprint, such as sprint-2026-07", label)
}

func sprintTake(cmd *cobra.Command, s sprintRepo, args []string) error {
	label := args[0]
	if !sprint.ValidLabel(label) {
		return badLabel(label)
	}
	pages, err := s.pages(cmd)
	if err != nil {
		return failure(err)
	}
	if sprint.PageOf(pages, label) == nil {
		return usageErrorf("the plan repo has no page of %s; make it first with: agi run sprint new", label)
	}
	return s.setSprint(cmd, label, args[1:])
}

func sprintDrop(cmd *cobra.Command, s sprintRepo, args []string) error {
	return s.setSprint(cmd, "", args)
}

// setSprint puts the tickets that the user typed into a sprint, or takes them out of theirs when label is "". It looks all
// of them up before it changes one.
func (s sprintRepo) setSprint(cmd *cobra.Command, label string, typed []string) error {
	team, err := s.team(cmd)
	if err != nil {
		return failure(err)
	}
	take := map[string][]string{} // ticket ids by plan
	var lines []string
	for _, name := range typed {
		plan, t, err := teamTicket(team, name)
		if err != nil {
			return err
		}
		if slices.Contains(take[plan], t.ID) {
			continue
		}
		take[plan] = append(take[plan], t.ID)
		shown := t.Tracker
		if shown == "" {
			shown = t.ID
		}
		shown = planstore.PlainText(shown+": "+t.Title, 0)
		switch {
		case t.Sprint == label && label == "":
			lines = append(lines, shown+" is in no sprint")
		case t.Sprint == label:
			lines = append(lines, shown+" is in "+label+" already")
		case label == "":
			lines = append(lines, shown+" left "+planstore.PlainText(t.Sprint, 0))
		case t.Sprint == "":
			lines = append(lines, shown+" is in "+label+" now")
		default:
			lines = append(lines, shown+" moved from "+planstore.PlainText(t.Sprint, 0)+" to "+label)
		}
	}
	plans, _, err := s.store.Plans(cmd.Context())
	if err != nil {
		return failure(err)
	}
	for _, p := range plans {
		if p.Repo == nil || len(take[p.ID]) == 0 {
			continue
		}
		if _, err := planstore.SetTicketSprint(cmd.Context(), p, take[p.ID], label); err != nil {
			return failure(fmt.Errorf("plan %s: %w", planstore.PlainText(p.ID, 0), err))
		}
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), strings.Join(lines, "\n"))
	return err
}

// teamTicket finds the ticket with the id, or the number in the tracker, that the user typed, which may stand after the id
// of its plan and a slash.
func teamTicket(team []planstore.TeamPlan, typed string) (plan string, found planstore.TeamTicket, err error) {
	in, name := "", typed
	if at := strings.LastIndex(typed, "/"); at >= 0 {
		in, name = typed[:at], typed[at+1:]
	}
	var where []string
	for _, p := range team {
		if in != "" && p.ID != in {
			continue
		}
		for _, t := range p.Tickets {
			if t.ID == name || t.Tracker != "" && strings.EqualFold(t.Tracker, name) {
				plan, found = p.ID, t
				where = append(where, planstore.PlainText(p.ID+"/"+t.ID, 0))
			}
		}
	}
	shown := planstore.PlainText(typed, 100)
	switch len(where) {
	case 0:
		return "", found, usageErrorf("no plan of the plan repo that agi can read has the ticket %s", shown)
	case 1:
		return plan, found, nil
	}
	slices.Sort(where)
	return "", found, usageErrorf("more than one ticket is %s; name one of them as %s", shown, orList(where))
}

// sprintRemove removes a page, named by its label, by roadmap, by its path in the plan repo or by its file.
func sprintRemove(cmd *cobra.Command, s sprintRepo, args []string) error {
	name, ok := s.pageName(args[0])
	if !ok {
		return usageErrorf("%q is no page in %s: name a sprint label, roadmap or a file there", args[0], s.dir)
	}
	in, leave, err := s.store.Repo.Enter(cmd.Context())
	if err != nil {
		return failure(err)
	}
	defer leave()
	if name, err = s.asOnDisk(name); err != nil {
		return failure(err)
	}
	commit, err := s.store.Repo.RemovePage(in, name)
	if err != nil {
		return failure(err)
	}
	line := fmt.Sprintf("Removed %s. agi removes it for everyone with its next push. git -C %s show %s still shows it.",
		name, planrepo.ShellWord(s.store.Repo.Root), planrepo.ShellWord(commit[:12]+":"+name))
	if label := strings.TrimSuffix(path.Base(name), ".md"); sprint.ValidLabel(label) {
		if plans, err := s.store.Team(in, nil); err == nil {
			if n := len(sprint.Tally(label, nil, plans).Tickets); n > 0 {
				line += fmt.Sprintf("\nTickets that still are in %s: %d. agi run sprint drop <ticket> takes one out.", label, n)
			}
		}
	}
	file := filepath.Join(s.store.Repo.Root, filepath.FromSlash(name))
	return afterSync(cmd, func() error {
		if _, err := os.Lstat(file); err == nil {
			return failure(fmt.Errorf("%s is back: somebody else changed it meanwhile. Read it, then remove it again", name))
		}
		_, err := fmt.Fprintln(cmd.OutOrStdout(), line)
		return err
	})
}

// asOnDisk is name with its last part spelled as the file in the clone is. git knows only that spelling, and some disks
// find the file by any other letter case.
func (s sprintRepo) asOnDisk(name string) (string, error) {
	entries, err := os.ReadDir(filepath.Join(s.store.Repo.Root, filepath.FromSlash(path.Dir(name))))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	found := name
	for _, e := range entries {
		if e.Name() == path.Base(name) {
			return name, nil
		}
		if strings.EqualFold(e.Name(), path.Base(name)) {
			found = path.Join(path.Dir(name), e.Name())
		}
	}
	return found, nil
}

// pageName is the slash path in the plan repo of the page that the user typed.
func (s sprintRepo) pageName(typed string) (string, bool) {
	name := filepath.ToSlash(typed)
	switch {
	case filepath.IsAbs(typed):
		dir, err := filepath.EvalSymlinks(s.dir)
		if err != nil {
			return "", false
		}
		parent, err := filepath.EvalSymlinks(filepath.Dir(typed))
		if err != nil {
			return "", false
		}
		rel, err := filepath.Rel(dir, filepath.Join(parent, filepath.Base(typed)))
		if err != nil {
			return "", false
		}
		name = path.Join(planrepo.SprintsDir, filepath.ToSlash(rel))
	case !strings.Contains(name, "/"):
		if !strings.HasSuffix(strings.ToLower(name), ".md") {
			name += ".md"
		}
		name = path.Join(planrepo.SprintsDir, name)
	}
	return name, name == path.Clean(name) && strings.HasPrefix(name, planrepo.SprintsDir+"/")
}
