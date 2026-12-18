package plansettings

import (
	"reflect"
	"testing"
)

func TestPreset(t *testing.T) {
	withKaneo := Settings{
		Tracking: TrackingKaneo, KaneoURL: "https://a.example", KaneoProject: "P1",
		Sources: map[string]string{"tracking": "/x"},
	}
	tests := []struct {
		name string
		in   Settings
		want string
	}{
		{"zero settings default to solo", Settings{}, "solo"},
		{"local", Settings{Tracking: TrackingLocal}, "solo"},
		{"git", Settings{Tracking: TrackingGit}, "team"},
		{"kaneo", Settings{Tracking: TrackingKaneo}, "team-with-kaneo"},
		{"kaneo with url, project and sources", withKaneo, "team-with-kaneo"},
		{"local with kaneo url", Settings{Tracking: TrackingLocal, KaneoURL: "https://a.example"}, "solo"},
		{"unknown tracking", Settings{Tracking: "svn"}, PresetCustom},
		{"wrong case tracking", Settings{Tracking: "Local"}, PresetCustom},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Preset(tt.in); got != tt.want {
				t.Errorf("Preset(%+v) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestApplyPreset(t *testing.T) {
	tests := []struct {
		name string
		want Tracking
	}{
		{"solo", TrackingLocal},
		{"team", TrackingGit},
		{"solo-with-kaneo", TrackingKaneo},
		{"team-with-kaneo", TrackingKaneo},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sources := map[string]string{"kaneo.url": "/cfg"}
			s := Settings{
				Tracking: TrackingGit, KaneoURL: "https://a.example", KaneoProject: "P1", Sources: sources,
			}
			if err := ApplyPreset(&s, tt.name); err != nil {
				t.Fatal(err)
			}
			if s.Tracking != tt.want {
				t.Errorf("Tracking = %q, want %q", s.Tracking, tt.want)
			}
			if s.KaneoURL != "https://a.example" || s.KaneoProject != "P1" ||
				!reflect.DeepEqual(s.Sources, map[string]string{"kaneo.url": "/cfg"}) {
				t.Errorf("other fields changed: %+v", s)
			}
		})
	}
}

func TestApplyPresetRoundTrip(t *testing.T) {
	for _, name := range PresetNames() {
		t.Run(name, func(t *testing.T) {
			want := name
			if name == "solo-with-kaneo" {
				want = "team-with-kaneo"
			}
			var s Settings
			if err := ApplyPreset(&s, name); err != nil {
				t.Fatal(err)
			}
			if got := Preset(s); got != want {
				t.Errorf("Preset after ApplyPreset(%q) = %q, want %q", name, got, want)
			}
		})
	}
}

func TestApplyPresetUnknown(t *testing.T) {
	for _, name := range []string{"custom", "", "Solo"} {
		t.Run(name, func(t *testing.T) {
			s := Settings{Tracking: TrackingGit, KaneoURL: "https://a.example"}
			err := ApplyPreset(&s, name)
			mustContain(t, err, "unknown preset", `"`+name+`"`)
			if s.Tracking != TrackingGit || s.KaneoURL != "https://a.example" {
				t.Errorf("settings changed: %+v", s)
			}
		})
	}
}

func TestPresetNames(t *testing.T) {
	want := []string{"solo", "team", "solo-with-kaneo", "team-with-kaneo"}
	got := PresetNames()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("PresetNames() = %v, want %v", got, want)
	}
	got[0] = "changed"
	if again := PresetNames(); !reflect.DeepEqual(again, want) {
		t.Errorf("mutation leaked: %v", again)
	}
}
