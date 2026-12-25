package configscreen

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/credentials"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/tui/secretinput"
)

// kaneoStep is the entry step the Kaneo tab is on; stepList is no entry at all.
type kaneoStep int

const (
	stepList kaneoStep = iota
	stepName
	stepURL
	stepToken
	stepConfirm
)

// kaneo is the Kaneo tab: it lists the saved Kaneo instances with whether a token is stored for
// each, adds an instance, replaces a token, and removes an instance with its token. Names and
// URLs go to the configuration file, tokens only to the credentials store, typed into a masked
// input that is never shown or formatted.
type kaneo struct {
	env    *tuiapp.Env
	cfg    config.Config
	cursor int
	// err is why the saved configuration cannot be edited; nothing can be saved then.
	err error
	// status is the line under the rows: what was saved, or why saving failed.
	status string
	// tokens holds, per instance URL, the line that says whether a token is stored (never the token).
	tokens map[string]string

	step kaneoStep
	// name and url are the plain fields of the add flow; adding tells it from the token-only flow,
	// which keeps the instance chosen in target.
	name, url []rune
	adding    bool
	target    config.KaneoInstance
	secret    *secretinput.Input
	// invalid is why the current step did not accept its input.
	invalid string
}

func newKaneo(env *tuiapp.Env) *kaneo {
	k := &kaneo{env: env}
	k.reload()
	return k
}

// reload reads the saved configuration, like the Global tab, and refreshes the token status. It
// returns the error that stops the tab, if any.
func (k *kaneo) reload() error {
	k.err = config.CheckFile(k.env.App.Paths().ConfigPath())
	if k.err != nil {
		return k.err
	}
	cfg, err := k.env.App.LoadConfig()
	k.cfg = cfg
	k.err = err
	if err == nil && cfg.PlansErr != nil {
		k.err = fmt.Errorf("the saved plans setting is not valid: %w", cfg.PlansErr)
	}
	k.refreshTokens()
	return k.err
}

// refreshTokens asks the store only whether each instance has a token; the value is dropped at once.
func (k *kaneo) refreshTokens() {
	k.tokens = map[string]string{}
	store := credentials.ForPaths(k.env.App.Paths())
	for _, in := range k.cfg.KaneoInstances {
		_, ok, err := store.Get(in.URL)
		switch {
		case err != nil:
			k.tokens[in.URL] = "(token unreadable)"
		case ok:
			k.tokens[in.URL] = "(token saved)"
		default:
			k.tokens[in.URL] = "(no token)"
		}
	}
}

func (k *kaneo) title() string { return "Kaneo" }

// capturing implements capturer: every key belongs to the entry while a step is active.
func (k *kaneo) capturing() bool { return k.step != stepList }

func (k *kaneo) update(msg tea.KeyMsg) tea.Cmd {
	if k.err != nil {
		return nil
	}
	if k.step == stepConfirm {
		k.confirm(msg)
		return nil
	}
	if k.step != stepList {
		k.entry(msg)
		return nil
	}
	rows := len(k.cfg.KaneoInstances) + 1
	switch msg.String() {
	case "up", "k":
		k.cursor = (k.cursor + rows - 1) % rows
	case "down", "j":
		k.cursor = (k.cursor + 1) % rows
	case "d", "delete":
		if k.cursor < len(k.cfg.KaneoInstances) {
			k.status, k.invalid = "", ""
			k.target = k.cfg.KaneoInstances[k.cursor]
			k.step = stepConfirm
		}
	case "enter":
		k.status, k.invalid = "", ""
		if k.cursor < len(k.cfg.KaneoInstances) {
			k.adding, k.target = false, k.cfg.KaneoInstances[k.cursor]
			k.begin(stepToken)
		} else {
			k.adding, k.name, k.url = true, nil, nil
			k.begin(stepName)
		}
	}
	return nil
}

// begin enters a step; the token step starts with an empty masked input.
func (k *kaneo) begin(s kaneoStep) {
	k.step, k.invalid = s, ""
	if s == stepToken {
		k.wipe()
		k.secret = secretinput.New()
	}
}

// wipe zeroes and drops the typed token, if any.
func (k *kaneo) wipe() {
	if k.secret != nil {
		k.secret.Wipe()
		k.secret = nil
	}
}

// cancel ends the entry without saving anything.
func (k *kaneo) cancel() {
	k.wipe()
	k.step, k.invalid, k.status = stepList, "", "Cancelled"
}

// entry handles a key while a step reads text.
func (k *kaneo) entry(msg tea.KeyMsg) {
	var field *[]rune
	switch k.step {
	case stepName:
		field = &k.name
	case stepURL:
		field = &k.url
	}
	switch msg.Type {
	case tea.KeyEsc:
		k.cancel()
	case tea.KeyEnter:
		k.submit()
	case tea.KeyBackspace:
		switch {
		case field != nil && len(*field) > 0:
			*field = (*field)[:len(*field)-1]
		case field == nil:
			k.secret.Backspace()
		}
	case tea.KeyRunes, tea.KeySpace:
		r := msg.Runes
		if len(r) == 0 {
			r = []rune{' '}
		}
		if field != nil {
			*field = append(*field, r...)
		} else {
			k.secret.Add(r)
		}
	}
}

// submit checks the current step and moves on. A step that does not pass stays and says why.
func (k *kaneo) submit() {
	switch k.step {
	case stepName:
		name := strings.TrimSpace(string(k.name))
		switch {
		case name == "":
			k.invalid = "The name is empty"
		case k.hasName(name):
			k.invalid = "An instance with this name already exists"
		default:
			k.name = []rune(name)
			k.begin(stepURL)
		}
	case stepURL:
		u, err := credentials.NormalizeURL(strings.TrimSpace(string(k.url)))
		switch {
		case err != nil:
			k.invalid = err.Error()
		case k.hasURL(u):
			k.invalid = "An instance with this URL already exists"
		default:
			k.url = []rune(u)
			k.begin(stepToken)
		}
	case stepToken:
		if k.adding {
			k.saveNew()
		} else {
			k.saveToken()
		}
	}
}

func (k *kaneo) hasName(name string) bool {
	for _, in := range k.cfg.KaneoInstances {
		if in.Name == name {
			return true
		}
	}
	return false
}

// hasURL compares u, already normalized, with the saved URLs normalized the same way, so a
// saved "https://Alpha.example.com/" still counts as "https://alpha.example.com".
func (k *kaneo) hasURL(u string) bool {
	for _, in := range k.cfg.KaneoInstances {
		saved, err := credentials.NormalizeURL(in.URL)
		if err != nil {
			saved = in.URL
		}
		if saved == u {
			return true
		}
	}
	return false
}

// normURL is the URL as the credentials store keys it, or the raw string when it cannot normalize.
func normURL(u string) string {
	if n, err := credentials.NormalizeURL(u); err == nil {
		return n
	}
	return u
}

// indexOf returns the position of the saved instance with the target's name and URL, comparing
// URLs normalized (the raw string when normalization fails), or -1.
func (k *kaneo) indexOf(target config.KaneoInstance) int {
	want := normURL(target.URL)
	for i, in := range k.cfg.KaneoInstances {
		if in.Name == target.Name && normURL(in.URL) == want {
			return i
		}
	}
	return -1
}

// confirm handles a key on the removal question: only y removes, n or esc keeps, and every other
// key (enter included) is ignored, so one stray key press never deletes.
func (k *kaneo) confirm(msg tea.KeyMsg) {
	switch msg.String() {
	case "y", "Y":
		k.remove()
	case "n", "N", "esc":
		k.step = stepList
		k.status = "Kept " + k.target.Name
	}
}

// remove deletes the token of the confirmed instance first, then its configuration entry. If the
// token cannot be deleted the instance stays listed with the error, so removing it again retries
// and an instance is never dropped while its token is left behind as an orphan. If the config save
// fails after the token is gone, the instance stays listed with "(no token)" and removing it again
// finishes the job (deleting a missing token is a no-op). No status line ever holds a token.
func (k *kaneo) remove() {
	target := k.target
	k.step = stepList
	if k.reload() != nil {
		k.status = ""
		return
	}
	idx := k.indexOf(target)
	if idx < 0 {
		k.status = target.Name + " was already removed"
		k.clampCursor()
		return
	}
	inst := k.cfg.KaneoInstances[idx]
	store := credentials.ForPaths(k.env.App.Paths())
	// Instances may share a URL under different names, and the token is stored per URL, so the
	// token is only deleted when no other instance still uses it.
	sharer := k.sharerOf(idx)
	// A URL the store cannot normalize cannot hold a token (Set would have refused it), and
	// Delete would fail on it forever, so such an instance is removed without touching the store.
	if _, err := credentials.NormalizeURL(inst.URL); err == nil && sharer == nil {
		if err := store.Delete(inst.URL); err != nil {
			k.status = fmt.Sprintf("Could not remove %s; it is kept, press d to retry. Token delete failed: %v", inst.Name, err)
			k.refreshTokens()
			return
		}
	}
	next := k.cfg
	next.KaneoInstances = append(append([]config.KaneoInstance(nil), k.cfg.KaneoInstances[:idx]...), k.cfg.KaneoInstances[idx+1:]...)
	if err := k.env.App.SaveConfig(next); err != nil {
		cfgPath := k.env.App.Tildify(k.env.App.Paths().ConfigPath())
		k.status = fmt.Sprintf("Deleted the token of %s but kept it listed; press d to retry. Saving %s failed: %v",
			inst.Name, cfgPath, err)
		if sharer != nil {
			k.status = fmt.Sprintf("Could not remove %s; it is kept, press d to retry. Saving %s failed: %v",
				inst.Name, cfgPath, err)
		}
		k.refreshTokens()
		return
	}
	k.status = fmt.Sprintf("Removed %s and its stored token", inst.Name)
	if sharer != nil {
		k.status = fmt.Sprintf("Removed %s; its token is kept because %s uses the same URL", inst.Name, sharer.Name)
	}
	if err := k.reload(); err != nil {
		k.cfg = next
		k.refreshTokens()
	}
	k.clampCursor()
}

// sharerOf returns another saved instance with the same normalized URL as the one at idx, whose
// token is therefore the same stored token, or nil.
func (k *kaneo) sharerOf(idx int) *config.KaneoInstance {
	if idx < 0 {
		return nil
	}
	want := normURL(k.cfg.KaneoInstances[idx].URL)
	for i, in := range k.cfg.KaneoInstances {
		if i != idx && normURL(in.URL) == want {
			return &k.cfg.KaneoInstances[i]
		}
	}
	return nil
}

// clampCursor keeps the cursor on a row; the last row is Add instance.
func (k *kaneo) clampCursor() {
	if k.cursor > len(k.cfg.KaneoInstances) {
		k.cursor = len(k.cfg.KaneoInstances)
	}
	if k.cursor < 0 {
		k.cursor = 0
	}
}

// finish leaves the entry with a status line.
func (k *kaneo) finish(status string) {
	k.wipe()
	k.step, k.invalid, k.status = stepList, "", status
}

// saveNew appends the instance to a copy of the config as it is on disk now, then stores the
// token, if one was typed. The token never goes through the config.
func (k *kaneo) saveNew() {
	inst := config.KaneoInstance{Name: string(k.name), URL: string(k.url)}
	if k.reload() != nil {
		k.finish("")
		return
	}
	if k.hasName(inst.Name) || k.hasURL(inst.URL) {
		k.finish("Could not save: an instance with this name or URL was saved meanwhile")
		return
	}
	next := k.cfg
	next.KaneoInstances = append(append([]config.KaneoInstance(nil), k.cfg.KaneoInstances...), inst)
	if err := k.env.App.SaveConfig(next); err != nil {
		k.finish("Could not save: " + err.Error())
		return
	}
	store := credentials.ForPaths(k.env.App.Paths())
	status := fmt.Sprintf("Saved %s to %s", inst.Name, k.env.App.Tildify(k.env.App.Paths().ConfigPath()))
	if !k.secret.Empty() {
		tok := k.secret.Take()
		err := store.Set(inst.URL, tok)
		tok = ""
		_ = tok
		if err != nil {
			status = fmt.Sprintf("Saved %s to %s, but could not save its token: %v",
				inst.Name, k.env.App.Tildify(k.env.App.Paths().ConfigPath()), err)
		}
	}
	k.finish(status)
	if err := k.reload(); err != nil {
		k.cfg = next
		k.refreshTokens()
	}
	k.cursor = len(k.cfg.KaneoInstances)
}

// saveToken replaces the token of the chosen instance. An empty input saves nothing.
func (k *kaneo) saveToken() {
	if k.secret.Empty() {
		k.finish("No token entered; nothing saved")
		return
	}
	store := credentials.ForPaths(k.env.App.Paths())
	tok := k.secret.Take()
	err := store.Set(k.target.URL, tok)
	tok = ""
	_ = tok
	if err != nil {
		k.finish("Could not save: " + err.Error())
		return
	}
	k.finish(fmt.Sprintf("Saved token for %s to %s", k.target.Name, k.env.App.Tildify(store.Path())))
	k.refreshTokens()
}

func (k *kaneo) view(l look) []string {
	if k.err != nil {
		lines := []string{
			"Could not use the saved configuration: " + k.err.Error(),
			"Configuration file: " + k.env.App.Tildify(k.env.App.Paths().ConfigPath()),
			l.dim("Fix the file and open this screen again; nothing is saved over it."),
		}
		if k.status != "" {
			lines = append(lines, k.status)
		}
		return lines
	}
	if k.step != stepList {
		return k.entryView(l)
	}
	lines := []string{l.bold("Kaneo instances") + l.dim(" (tokens are stored apart from the configuration)")}
	for i, in := range k.cfg.KaneoInstances {
		label := in.Name + "  " + in.URL
		marker, text := "  ", label
		if i == k.cursor {
			marker, text = l.cursor()+" ", l.current(label)
		}
		lines = append(lines, marker+text+"  "+l.dim(k.tokens[in.URL]))
	}
	add := "Add instance"
	if k.cursor == len(k.cfg.KaneoInstances) {
		add = l.cursor() + " " + l.current(add)
	} else {
		add = "  " + add
	}
	lines = append(lines, add)
	if k.cursor < len(k.cfg.KaneoInstances) {
		lines = append(lines, l.dim("enter: replace token · d: remove instance"))
	}
	lines = append(lines, "")
	if k.status != "" {
		lines = append(lines, k.status)
	}
	return lines
}

// entryView is the question of the current step: plain text as typed, or only the mask.
func (k *kaneo) entryView(l look) []string {
	mask := "•"
	if k.env.Accessible {
		mask = "*"
	}
	var lines []string
	switch k.step {
	case stepConfirm:
		what := "This removes the instance from the configuration and deletes its stored token from " +
			k.env.App.Tildify(k.env.App.Paths().CredentialsPath()) + "."
		if other := k.sharerOf(k.indexOf(k.target)); other != nil {
			what = "This removes the instance from the configuration; its token is kept because " +
				other.Name + " uses the same URL."
		}
		return []string{
			l.bold("Remove " + k.target.Name + "?"),
			k.target.URL,
			l.dim(what),
			l.dim("y: remove · n or esc: keep"),
		}
	case stepName:
		lines = []string{l.bold("New Kaneo instance: name"), "> " + string(k.name)}
	case stepURL:
		lines = []string{l.bold("New Kaneo instance: URL"), "> " + string(k.url)}
	case stepToken:
		who := k.target.Name
		if k.adding {
			who = string(k.name)
		}
		creds := k.env.App.Tildify(k.env.App.Paths().CredentialsPath())
		lines = []string{
			l.bold("API token for " + who),
			"> " + k.secret.View(mask),
			l.dim("Paste the API token; it is hidden and stored only in " + creds + ". Leave empty to skip."),
		}
	}
	if k.invalid != "" {
		lines = append(lines, k.invalid)
	}
	return append(lines, l.dim("enter: continue · esc: cancel"))
}
