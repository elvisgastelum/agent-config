package selfupdate

import (
	"fmt"
	"slices"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
)

// Installed is the detected install of o.Executable.
func (o Options) Installed() Install { return Detect(o.Executable, o.env()) }

// SaveFollowed saves what the receipt of in follows now as the wanted channel in the config at
// configPath, so that the two agree. Call it after the user picked a channel, line or branch and
// CheckForUpdate or Run made the receipt follow it, never for a plain update.
func SaveFollowed(configPath string, in Install) error {
	rec, err := ReadReceipt(in.ReceiptPath)
	if err == nil {
		err = config.SaveChannel(configPath, rec.Follows())
	}
	if err != nil {
		return fmt.Errorf("could not save the chosen channel in the configuration: %w", err)
	}
	return nil
}

// HiddenItems is one warning line per installed catalog item that the channel hides. Such items
// stay installed and saved; only installing them again is refused. An empty or unknown channel (no
// receipt, or a branch build) warns about nothing.
func HiddenItems(cfg config.Config, channel string) []string {
	channel, err := ParseChannel(channel)
	if err != nil {
		return nil
	}
	var out []string
	var seen []string
	for _, e := range cfg.Catalog {
		it, ok := catalog.Lookup(e.Item)
		if !ok || slices.Contains(seen, it.ID) {
			continue
		}
		m := it.EffectiveMaturity()
		if catalog.Visible(m, channel) {
			continue
		}
		seen = append(seen, it.ID)
		out = append(out, fmt.Sprintf("warning: %s is %s and stays installed, but the %s channel hides it; switch back with: %s", it.ID, m, channel, switchCommand(string(m))))
	}
	return out
}
