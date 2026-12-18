package plansettings

// Presets are named shortcuts for the plan settings. A preset sets only Tracking: plan storage
// is always JSON, so there is no storage setting to choose.

import (
	"fmt"
	"strings"
)

// PresetCustom is what Preset reports when the settings match no preset.
const PresetCustom = "custom"

// presets is the ordered preset table.
var presets = []struct {
	name     string
	tracking Tracking
}{
	{"solo", TrackingLocal},
	{"team", TrackingGit},
	{"solo-with-kaneo", TrackingKaneo},
	{"team-with-kaneo", TrackingKaneo},
}

// PresetNames returns the preset names in order, as a fresh slice on every call.
func PresetNames() []string {
	names := make([]string, len(presets))
	for i, p := range presets {
		names[i] = p.name
	}
	return names
}

// ApplyPreset sets s.Tracking to the preset's tracking and touches nothing else (not KaneoURL,
// KaneoProject or Sources). An unknown name returns an error and leaves s unchanged.
func ApplyPreset(s *Settings, name string) error {
	for _, p := range presets {
		if p.name == name {
			s.Tracking = p.tracking
			return nil
		}
	}
	return fmt.Errorf("unknown preset %q (want one of %s)", name, strings.Join(PresetNames(), ", "))
}

// Preset names the preset that s matches, or PresetCustom. It looks at Tracking only: KaneoURL,
// KaneoProject and Sources never make the result custom. An empty Tracking counts as the default,
// TrackingLocal. solo-with-kaneo and team-with-kaneo apply the same tracking and nothing in
// Settings separates them, so kaneo tracking is reported as team-with-kaneo.
func Preset(s Settings) string {
	t := s.Tracking
	if t == "" {
		t = TrackingLocal
	}
	switch t {
	case TrackingLocal:
		return "solo"
	case TrackingGit:
		return "team"
	case TrackingKaneo:
		return "team-with-kaneo"
	}
	return PresetCustom
}
