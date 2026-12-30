package ops

import (
	"fmt"

	"github.com/elvisgastelum/agent-config/internal/hookentry"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
)

func init() { handlers[manifest.KindJSONHook] = jsonHookHandler{} }

// jsonHookHandler handles ops that add one command hook to a settings file.
type jsonHookHandler struct{}

func (jsonHookHandler) plan(_ *Engine, op manifest.Op, current *string, _ *manifest.Record) (Planned, error) {
	if current == nil {
		return Planned{Op: op, Action: ActionCreate}, nil
	}
	root, err := jsonc.ParseJSON(op.Path, *current)
	if err != nil {
		return Planned{}, err
	}
	has, err := hasHookStrict(root, op.Event, op.Matcher, op.Command, op.Args)
	if err != nil {
		return Planned{}, err
	}
	if name := hookentry.Name(op.Args); name != "" {
		if _, _, _, _, old := findOldHook(root, name); old {
			return Planned{Op: op, Action: ActionUpdate, Reason: "replaces the old `agi hook " + name + "`"}, nil
		}
	}
	if has {
		if op.Args != nil {
			_, _, h, err := findHookEntry(root, op.Event, op.Matcher, op.Command, op.Args)
			if err != nil {
				return Planned{}, err
			}
			if h != nil && onFailureOf(h) != op.OnFailure {
				return Planned{Op: op, Action: ActionUpdate, Reason: "onFailure differs from \"" + op.OnFailure + "\""}, nil
			}
		}
		return Planned{Op: op, Action: ActionUnchanged}, nil
	}
	return Planned{Op: op, Action: ActionUpdate}, nil
}

// hookChanged reports whether the op's hook identity (command and args) differs from the
// record's.
func hookChanged(r *manifest.Record, op manifest.Op) bool {
	return manifest.HookIdentity(*r.Command, r.Args) != manifest.HookIdentity(op.Command, op.Args)
}

// swapHook adds the new hook and then removes the old one from the result, so the caller
// writes both in one go. This is an intentional difference from TypeScript (decision
// 2026-12-03, ticket RIG-21): adding the new entry before removing the old in one write means
// a failure cannot lose the hook.
func swapHook(text string, op manifest.Op, old *manifest.Record) (string, manifest.HookCreated, error) {
	added, created, err := addHook(text, op.Event, op.Matcher, op.Command, op.Args, op.OnFailure)
	if err != nil {
		return "", "", err
	}
	oldCreated := manifest.HookCreatedGroup
	if old.HookCreated != nil {
		oldCreated = *old.HookCreated
	}
	event, command := "", ""
	if old.Event != nil {
		event = *old.Event
	}
	if old.Command != nil {
		command = *old.Command
	}
	out, err := removeHook(added, event, command, old.Args, oldCreated)
	if err != nil {
		return "", "", err
	}
	// The new entry inherits what the old one created, except when the old hook is no longer
	// in the file (its containers may be the user's now) and when an entry the old one joined
	// cannot stand for a group the new one had to add: uninstall would leave it empty.
	if old.HookCreated == nil || out == added ||
		(oldCreated == manifest.HookCreatedEntry && created == manifest.HookCreatedGroup) {
		return out, created, nil
	}
	return out, oldCreated, nil
}

// moveHook puts the recorded hook where the op wants it, when only its matcher or event changed: without
// it the hook would run from both entries, and uninstall would remove one of them. moved is false when the
// recorded entry is no longer in the file.
func moveHook(text string, op manifest.Op, old *manifest.Record) (next string, created manifest.HookCreated, moved bool, err error) {
	oldCreated := manifest.HookCreatedGroup
	if old.HookCreated != nil {
		oldCreated = *old.HookCreated
	}
	// The old entry goes first: the two have the same identity, so afterwards it could not be told apart.
	out, err := removeHook(text, *old.Event, *old.Command, old.Args, oldCreated)
	if err != nil {
		return "", "", false, err
	}
	moved = out != text
	next, created, err = addHook(out, op.Event, op.Matcher, op.Command, op.Args, op.OnFailure)
	if err != nil {
		return "", "", false, err
	}
	// What the old entry created around the group is still agent-config's. A group that was there already may be the
	// user's: then only another hook can take that over, see handOver.
	if moved && created != manifest.HookCreatedEntry && *old.Event == op.Event && (oldCreated == manifest.HookCreatedHooks || oldCreated == manifest.HookCreatedEvent) {
		created = oldCreated
	}
	return next, created, moved, nil
}

func (jsonHookHandler) write(e *Engine, w *writeCtx) (*manifest.Record, error) {
	op := w.planned.Op
	var hookCreated *manifest.HookCreated
	if w.existing != nil {
		hookCreated = w.existing.HookCreated
	}
	if w.planned.Action != ActionUnchanged {
		text := "{}\n"
		if w.current != nil {
			text = *w.current
		}
		var next string
		var created manifest.HookCreated
		var err error
		recorded := w.existing != nil && w.existing.Event != nil && w.existing.Command != nil
		swapping := recorded && hookChanged(w.existing, op)
		moved := false
		fixed := false
		if op.Args != nil && w.current != nil {
			// The entry is there, with another onFailure or beside an old one: fix it in place, add
			// nothing.
			next, fixed, err = setHookOnFailure(text, op)
			if err != nil {
				return nil, err
			}
		}
		if fixed {
			created = ""
			if swapping {
				next, err = removeHook(next, *w.existing.Event, *w.existing.Command, w.existing.Args, manifest.HookCreatedGroup)
			}
		} else if swapping && w.current != nil {
			next, created, err = swapHook(text, op, w.existing)
		} else if recorded && w.current != nil {
			next, created, moved, err = moveHook(text, op, w.existing)
		} else {
			next, created, err = addHook(text, op.Event, op.Matcher, op.Command, op.Args, op.OnFailure)
		}
		if err != nil {
			return nil, err
		}
		kept, err := dropOldHooks(next, hookentry.Name(op.Args), manifest.HookCreatedEvent)
		if err != nil {
			return nil, err
		}
		// The new entry took the place of one that no record explains, such as a teammate's, so
		// nothing is known about its group: as for an entry that was already there.
		joined := kept != next && created == manifest.HookCreatedEntry && hookCreated == nil
		if err := e.writeAtomic(op.Path, kept, false); err != nil {
			return nil, err
		}
		if !joined && !fixed && (hookCreated == nil || swapping || moved) {
			hookCreated = &created
		}
	}
	rec := w.base
	rec.Event = strPtr(op.Event)
	rec.Command = strPtr(op.Command)
	rec.Args = op.Args
	rec.CreatedFile = boolPtr(w.createdFile)
	rec.HookCreated = hookCreated
	if w.existing != nil && w.existing.Prev != nil && w.existing.Command != nil && hookChanged(w.existing, op) {
		rec.Prev = w.existing.Prev
	}
	rec.SetOrder(w.orderWith("event", "command", "args", "createdFile", "hookCreated")...)
	return rec, nil
}

func (jsonHookHandler) undo(e *Engine, r *manifest.Record, current string, _ bool) (UndoResult, error) {
	event, command := "", ""
	if r.Event != nil {
		event = *r.Event
	}
	if r.Command != nil {
		command = *r.Command
	}
	created := manifest.HookCreatedGroup
	if r.HookCreated != nil {
		created = *r.HookCreated
	}
	next, err := removeHook(current, event, command, r.Args, created)
	if err != nil {
		return UndoResult{}, err
	}
	// A checkout of an older commit may have brought the old entry back.
	if next, err = dropOldHooks(next, hookentry.Name(r.Args), created); err != nil {
		return UndoResult{}, err
	}
	if next == current {
		return UndoResult{Record: r, Outcome: UndoAlreadyGone}, nil
	}
	if err := writeOrDropJSON(e, r, current, next); err != nil {
		return UndoResult{}, err
	}
	return UndoResult{Record: r, Outcome: UndoRemoved}, nil
}

func (jsonHookHandler) state(_ *Engine, r *manifest.Record, current string) (RecordState, error) {
	root, err := jsonc.ParseJSON(r.Path, current)
	if err != nil {
		return "", err
	}
	event, command := "", ""
	if r.Event != nil {
		event = *r.Event
	}
	if r.Command != nil {
		command = *r.Command
	}
	// groups.some((g) => (g.hooks ?? []).some((h) => h.command === r.command)), throwing where
	// it throws.
	for _, g := range hookGroups(root, event) {
		hooks, err := groupHooksStrict(g)
		if err != nil {
			return "", err
		}
		i, err := hookIndexStrict(hooks, command, r.Args)
		if err != nil {
			return "", err
		}
		if i >= 0 {
			return StateOK, nil
		}
	}
	return StateMissing, nil
}

// findOldHook locates the first entry, under any event, that runs hook name by its old command name:
// its event, group index and entry index, and the size of its group.
func findOldHook(root *jsonc.Value, name string) (event string, gi, hi, size int, ok bool) {
	hooks, found := root.Get("hooks")
	if !found || hooks.Kind != jsonc.Object {
		return "", -1, -1, 0, false
	}
	for _, m := range hooks.Members {
		for gi, g := range hookGroups(root, m.Key) {
			entries, _ := groupHooks(g)
			for hi, h := range entries {
				if OldHookName(h) == name {
					return m.Key, gi, hi, len(entries), true
				}
			}
		}
	}
	return "", -1, -1, 0, false
}

// OldHookName is the hook that the entry h of a settings file runs by its old command name, in exec
// or shell form; "" for any other entry.
func OldHookName(h *jsonc.Value) string {
	command, ok := h.Get("command")
	if !ok || command.Kind != jsonc.String {
		return ""
	}
	list, ok := h.Get("args")
	if !ok {
		return hookentry.OldName(command.Str, nil)
	}
	if list.Kind != jsonc.Array {
		return ""
	}
	args := make([]string, len(list.Items))
	for i, a := range list.Items {
		if a.Kind != jsonc.String {
			return ""
		}
		args[i] = a.Str
	}
	return hookentry.OldName(command.Str, args)
}

// dropOldHooks removes every entry that runs hook name by its old command name. No record has to
// explain them: a project's settings file may come from a teammate. An empty name removes nothing.
func dropOldHooks(text, name string, created manifest.HookCreated) (string, error) {
	if name == "" {
		return text, nil
	}
	for {
		root, err := jsonc.ParseJSON("settings", text)
		if err != nil {
			return "", err
		}
		event, gi, hi, size, ok := findOldHook(root, name)
		if !ok {
			return text, nil
		}
		next, err := removeHookAt(text, event, gi, hi, size, created)
		if err != nil {
			return "", err
		}
		if next == text {
			return "", fmt.Errorf("could not remove the old `agi hook %s` entry", name)
		}
		text = next
	}
}
