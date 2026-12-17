package plan

import tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"

// NewImportPicker is replaced by the import picker (part B); this stub keeps the CLI building.
func NewImportPicker(env *tuiapp.Env, deps Deps, standalone bool) tuiapp.Flow {
	return &tuiapp.TextFlow{Title: "Import plans", Lines: []string{"Not built yet."}}
}

// NewExportPicker is replaced by the export picker (part B); this stub keeps the CLI building.
func NewExportPicker(env *tuiapp.Env, deps Deps, standalone bool) tuiapp.Flow {
	return &tuiapp.TextFlow{Title: "Export plans", Lines: []string{"Not built yet."}}
}
