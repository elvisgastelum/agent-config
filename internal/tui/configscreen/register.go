package configscreen

import tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"

func init() {
	tuiapp.RegisterFlow("configuration", Open)
}
