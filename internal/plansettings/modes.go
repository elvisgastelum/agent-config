package plansettings

import "slices"

// Mode is a tracking as people choose it. The name and what is saved differ for the two oldest ones.
type Mode struct {
	Name     string
	Tracking Tracking
	// Hint says in a few words what it means.
	Hint string
}

// modes are the modes in display order.
var modes = []Mode{
	{"solo", TrackingLocal, "plans stay on this machine"},
	{"shared", TrackingGit, "plans are committed in this repository"},
	{"plan-repo", TrackingPlanRepo, "plans of all repositories of a team in one git repository"},
	{"kaneo", TrackingKaneo, "tracked in Kaneo"},
}

// Modes returns the modes in display order, as a fresh slice on every call.
func Modes() []Mode { return slices.Clone(modes) }

// ModeNamed finds a mode by its name.
func ModeNamed(name string) (Mode, bool) {
	return find(func(m Mode) bool { return m.Name == name })
}

// ModeOf finds the mode that saves t. No tracking counts as the default, TrackingLocal.
func ModeOf(t Tracking) (Mode, bool) {
	if t == "" {
		t = TrackingLocal
	}
	return find(func(m Mode) bool { return m.Tracking == t })
}

func find(match func(Mode) bool) (Mode, bool) {
	i := slices.IndexFunc(modes, match)
	if i < 0 {
		return Mode{}, false
	}
	return modes[i], true
}
