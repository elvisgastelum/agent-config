package tuicatalog

import (
	"github.com/elvisgastelum/agent-config/internal/app"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

const ArmDelay = armDelay

// The catalog screen lists registered items only, so these run a session's uninstall steps on a
// key it cannot open.

func SessionUninstall(env *tuiapp.Env, key string) {
	(&session{env: env, w: &wizard{}, title: key}).uninstall(key)
}

func SessionRemoveKept(env *tuiapp.Env, sel app.Selection) {
	(&session{env: env, w: &wizard{}, title: sel.Key}).removeKept(sel, nil)
}
