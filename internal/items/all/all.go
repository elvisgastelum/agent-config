// Package all registers every catalog item with internal/catalog. It is the only place that
// lists all items: importing it (cmd/agi does) makes the full 0.26 catalog available.
// catalog.Items returns them in the 0.26 CATALOG order whatever the import order here.
package all

import (
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/items/guide"
	"github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/items/prd"
	"github.com/elvisgastelum/agent-config/internal/items/sprint"

	// Each of these registers its item (and any composer) in its init.
	_ "github.com/elvisgastelum/agent-config/internal/items/brief"
	_ "github.com/elvisgastelum/agent-config/internal/items/bypass"
	_ "github.com/elvisgastelum/agent-config/internal/items/commit"
	_ "github.com/elvisgastelum/agent-config/internal/items/continue"
	_ "github.com/elvisgastelum/agent-config/internal/items/design"
	_ "github.com/elvisgastelum/agent-config/internal/items/kaneo"
	_ "github.com/elvisgastelum/agent-config/internal/items/macfixskill"
	_ "github.com/elvisgastelum/agent-config/internal/items/mcp"
	_ "github.com/elvisgastelum/agent-config/internal/items/statusline"
	_ "github.com/elvisgastelum/agent-config/internal/items/t3"
	_ "github.com/elvisgastelum/agent-config/internal/items/track"
	_ "github.com/elvisgastelum/agent-config/internal/runtimes"
)

// These packages leave their registration to the catalog wiring, so their own tests can
// register them without a duplicate.
func init() {
	catalog.Register(guide.Item())
	catalog.Register(planning.Item())
	catalog.Register(prd.Item())
	catalog.Register(sprint.Item())
	catalog.RegisterComposer(prd.Composer)
}
