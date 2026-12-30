package hookcmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/hookentry"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// ProjectHooksWarning says a project's committed hooks call agi but agi is not on PATH.
type ProjectHooksWarning struct {
	// Settings is the project settings file with the hooks.
	Settings string
	Message  string
}

// CheckProjectHooks looks for project-scope `agi run hook` entries (command ProjectCommand, args Args,
// or the old form of either) in <projectDir>/.claude/settings.json. When there are any and lookPath("agi")
// fails it returns a warning naming the file and giving the install command and link; a
// missing file or a resolvable agi gives nil. A nil lookPath is exec.LookPath. RIG-25 wires
// this into `agi doctor`.
func CheckProjectHooks(projectDir string, lookPath func(string) (string, error)) (*ProjectHooksWarning, error) {
	file := filepath.Join(projectDir, ".claude", "settings.json")
	data, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	root, err := jsonc.ParseJSON(file, string(data))
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(hookEntries(root), runsProjectHook) {
		return nil, nil
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if _, err := lookPath(ProjectCommand); err == nil {
		return nil, nil
	}
	return &ProjectHooksWarning{
		Settings: file,
		Message: file + " runs " + ProjectCommand + " hooks but " + ProjectCommand + " is not on PATH, so guarded tool calls are blocked. Install it with: " +
			version.InstallCommand() + " (" + InstallURL + ")",
	}, nil
}

// hookItems is the item that installs each hook.
var hookItems = map[string]string{
	"brief-guard":    "brief",
	"commit-guard":   "commit",
	"planning-guard": "planning",
	"prd-guard":      "prd",
	"read-guard":     "model-ladder",
	"sprint-guard":   "sprint",
	"inbox-start":    "track", "inbox-prompt": "track", "inbox-checkpoint": "track", "inbox-stop": "track",
}

// HookItem is the item that installs hook name; "" when none does.
func HookItem(name string) string { return hookItems[name] }

// CheckOldEntries looks in the Claude Code settings file for hook and status line entries that run agi
// by the old names of these commands, which this version refuses. It returns what to do about them,
// "" when there are none or no file. project is the folder of a project's settings file, "" for the
// user's.
func CheckOldEntries(file, project string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	root, err := jsonc.ParseJSON(file, string(data))
	if err != nil {
		return "", err
	}
	var old, fixes, unknown []string
	add := func(name, item string) {
		if slices.Contains(old, name) {
			return
		}
		old = append(old, name)
		switch fix := "agi install " + item; {
		case item == "":
			unknown = append(unknown, name)
		case project != "":
			fixes = append(fixes, fix+" --project "+ShellWord(project))
		default:
			fixes = append(fixes, fix)
		}
	}
	for _, h := range hookEntries(root) {
		if name := ops.OldHookName(h); name != "" {
			item := HookItem(name)
			if project != "" && item == HookItem("read-guard") {
				item = "" // The model ladder has no project scope.
			}
			add("agi hook "+name, item)
		}
	}
	blocked := len(old) > 0
	if cmd := member(member(root, StatusLinePointer[0]), "command"); cmd != nil && cmd.Kind == jsonc.String && hookentry.IsOldStatusLine(cmd.Str) {
		item := "statusline"
		if project != "" {
			item = ""
		}
		add("agi "+hookentry.OldStatusLine, item)
	}
	if len(old) == 0 {
		return "", nil
	}
	msg := file + " runs commands that agi no longer has (" + strings.Join(old, ", ") + ")"
	if blocked {
		msg += ", so guarded tool calls are blocked"
	}
	if len(fixes) > 0 {
		msg += "; run `" + strings.Join(fixes, "`, `") + "` to rewrite them"
	}
	if len(unknown) > 0 {
		msg += "; no item installs " + strings.Join(unknown, ", ") + " there, so remove it from the file"
	}
	return msg, nil
}

// ShellWord is path as one word of the user's shell. On Windows that is Git Bash or PowerShell, and
// forward slashes mean the same in both.
func ShellWord(path string) string {
	if goos == "windows" {
		path = strings.ReplaceAll(path, `\`, "/")
	}
	if plainShellWord(path) {
		return path
	}
	if goos == "windows" {
		return `"` + path + `"`
	}
	return shQuote(path)
}

func member(v *jsonc.Value, key string) *jsonc.Value {
	got, _ := v.Get(key)
	return got
}

// hookEntries is every hooks.<event>[].hooks[] entry of a settings file.
func hookEntries(root *jsonc.Value) []*jsonc.Value {
	hooks := member(root, "hooks")
	if hooks == nil || hooks.Kind != jsonc.Object {
		return nil
	}
	var out []*jsonc.Value
	for _, ev := range hooks.Members {
		if ev.Value.Kind != jsonc.Array {
			continue
		}
		for _, group := range ev.Value.Items {
			if list := member(group, "hooks"); list != nil && list.Kind == jsonc.Array {
				out = append(out, list.Items...)
			}
		}
	}
	return out
}

// runsProjectHook reports whether a hook entry runs `agi run hook ...`, or a hook by its old name,
// with the agi on PATH.
func runsProjectHook(entry *jsonc.Value) bool {
	cmd, args := member(entry, "command"), member(entry, "args")
	if cmd == nil || cmd.Kind != jsonc.String {
		return false
	}
	if ops.OldHookName(entry) != "" {
		return cmd.Str == ProjectCommand || strings.HasPrefix(cmd.Str, ProjectCommand+" ")
	}
	want := Args("")[:2]
	if cmd.Str != ProjectCommand || args == nil || args.Kind != jsonc.Array || len(args.Items) < len(want) {
		return false
	}
	for i, w := range want {
		if a := args.Items[i]; a.Kind != jsonc.String || a.Str != w {
			return false
		}
	}
	return true
}
