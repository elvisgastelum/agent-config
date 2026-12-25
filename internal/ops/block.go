package ops

import (
	"strings"

	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/textedit"
)

func init() { handlers[manifest.KindBlock] = blockHandler{} }

// blockHandler handles ops that keep a managed block inside a file.
type blockHandler struct{}

func (blockHandler) plan(_ *Engine, op manifest.Op, current *string, _ *manifest.Record) (Planned, error) {
	if current == nil {
		return Planned{Op: op, Action: ActionCreate}, nil
	}
	markers := textedit.Markers(op.Markers)
	// A line the block would define twice (a TOML table the user already has) wins over it.
	if op.Conflict != "" && textedit.BlockConflict(*current, markers, op.Conflict) {
		return Planned{Op: op, Action: ActionSkip, Reason: "already configured (" + op.Conflict + ")"}, nil
	}
	if textedit.WithBlock(*current, op.Content, markers) == *current {
		return Planned{Op: op, Action: ActionUnchanged}, nil
	}
	return Planned{Op: op, Action: ActionUpdate}, nil
}

func (blockHandler) write(e *Engine, w *writeCtx) (*manifest.Record, error) {
	op, existing, current := w.planned.Op, w.existing, w.current
	if w.planned.Action != ActionUnchanged {
		text := ""
		if current != nil {
			text = *current
		}
		if err := e.writeAtomic(op.Path, textedit.WithBlock(text, op.Content, textedit.Markers(op.Markers)), false); err != nil {
			return nil, err
		}
	}
	var trailing bool
	switch {
	case existing != nil && existing.TrailingNewline != nil:
		trailing = *existing.TrailingNewline
	default:
		trailing = current == nil || *current == "" || strings.HasSuffix(*current, "\n")
	}
	rec := w.base
	rec.CreatedFile = boolPtr(w.createdFile)
	rec.TrailingNewline = boolPtr(trailing)
	if op.Markers != nil {
		rec.Markers = op.Markers
	}
	rec.SetOrder(w.orderWith("createdFile", "trailingNewline", "markers")...)
	return rec, nil
}

func (blockHandler) undo(e *Engine, r *manifest.Record, current string, _ bool) (UndoResult, error) {
	markers := textedit.Markers(r.Markers)
	if !textedit.HasBlock(current, markers) {
		return UndoResult{Record: r, Outcome: UndoAlreadyGone}, nil
	}
	next := textedit.StripBlock(current, markers)
	if isTrue(r.CreatedFile) {
		// Blank lines the user added must survive: they keep the file from being deleted.
		next = textedit.CutBlock(current, markers)
	}
	// While another block ends the file, that one's record takes the missing newline over.
	// In a file agent-config created, newlines with no text before them are blank lines of the user.
	onlyBlank := isTrue(r.CreatedFile) && strings.Trim(next, "\n") == ""
	if r.TrailingNewline != nil && !*r.TrailingNewline && !endsInBlock(next) && !onlyBlank {
		next = strings.TrimSuffix(next, "\n")
	}
	if isTrue(r.CreatedFile) && next == "" {
		if err := e.dropCreated(r.Path, next); err != nil {
			return UndoResult{}, err
		}
		return UndoResult{Record: r, Outcome: UndoRemoved}, nil
	}
	if err := e.writeAtomic(r.Path, next, false); err != nil {
		return UndoResult{}, err
	}
	return UndoResult{Record: r, Outcome: UndoRemoved}, nil
}

func (blockHandler) state(_ *Engine, r *manifest.Record, current string) (RecordState, error) {
	if textedit.HasBlock(current, textedit.Markers(r.Markers)) {
		return StateOK, nil
	}
	return StateMissing, nil
}
