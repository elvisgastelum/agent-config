package web

import "github.com/elvisgastelum/agent-config/internal/guide/book"

// installTexts are the words of the ways to install agi.
type installTexts struct {
	Title  string
	Labels [4]string

	script installScript
}

// installScript are the words of the install commands in guide.js.
type installScript struct{}

// installWay is one way to install agi.
type installWay struct{ Label, Language, Command string }

// installCommands are the commands in the order of the labels. A test compares them with README.md and
// docs/install.md.
var installCommands = [4]struct{ language, command string }{
	{"sh", "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh"},
	{"powershell", "& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.ps1)))"},
	{"sh", "brew install --cask elvisgastelum/tap/agent-config"},
	{"powershell", "scoop bucket add elvisgastelum https://github.com/elvisgastelum/scoop-bucket\nscoop install elvisgastelum/agent-config"},
}

// Ways joins each label with its command.
func (t installTexts) Ways() []installWay {
	var ways []installWay
	for i, c := range installCommands {
		ways = append(ways, installWay{t.Labels[i], c.language, c.command})
	}
	return ways
}

var installTextsOf = map[book.Lang]installTexts{
	book.English: {
		Title:  "Install agi",
		Labels: [4]string{"macOS/Linux", "Windows (PowerShell)", "Homebrew", "Scoop"},
	},
	book.Spanish: {
		Title:  "Instala agi",
		Labels: [4]string{"macOS/Linux", "Windows (PowerShell)", "Homebrew", "Scoop"},
	},
}
