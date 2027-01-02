package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInboxModeSavesAndReloads(t *testing.T) {
	for _, mode := range InboxModes {
		t.Run(string(mode), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			cfg := Default()
			cfg.InboxMode = mode
			next, first := saveLoad(t, path, cfg, DefaultOptions())
			if next.InboxMode != mode || next.InboxModeErr != nil || next.InboxMode.OrDefault() != mode {
				t.Errorf("Save: %q, %v", next.InboxMode, next.InboxModeErr)
			}
			if _, second := saveLoad(t, path, next, DefaultOptions()); string(first) != string(second) {
				t.Errorf("second save differs:\n%s\n%s", first, second)
			}
			alone := filepath.Join(t.TempDir(), "dir", "config.json")
			if err := SaveInboxMode(alone, mode); err != nil {
				t.Fatal(err)
			}
			got, err := Load(alone)
			if err != nil || got.InboxMode != mode {
				t.Errorf("SaveInboxMode: %q, %v", got.InboxMode, err)
			}
			got.InboxMode = ""
			if !reflect.DeepEqual(got, Default()) {
				t.Errorf("SaveInboxMode changed the defaults: %+v", got)
			}
		})
	}
}

func TestInboxModeDefaultsToDeltas(t *testing.T) {
	cfg := Default()
	if cfg.InboxMode != "" || cfg.InboxMode.OrDefault() != InboxDeltas {
		t.Errorf("%q, by default %q", cfg.InboxMode, cfg.InboxMode.OrDefault())
	}
	if strings.Contains(string(cfg.Marshal()), InboxModeKey) {
		t.Errorf("saved without a choice:\n%s", cfg.Marshal())
	}
}

// A mode this version does not know is refused, reported when it is loaded, and written back as it was.
func TestUnknownInboxMode(t *testing.T) {
	for raw, want := range map[string]string{
		`"hourly"`: `inboxMode: unknown mode "hourly" (want deltas, session-start, checkpoints or off)`,
		`"Off"`:    `inboxMode: unknown mode "Off"`,
		`""`:       `inboxMode: unknown mode ""`,
		`false`:    "inboxMode: must be a string",
		`null`:     "inboxMode: must be a string",
	} {
		cfg, err := Parse([]byte(`{"inboxMode":`+raw+`}`), DefaultOptions())
		if err != nil {
			t.Fatal(err)
		}
		if cfg.InboxMode != "" || cfg.InboxModeErr == nil || !strings.HasPrefix(cfg.InboxModeErr.Error(), want) {
			t.Errorf("%s: %q, %v", raw, cfg.InboxMode, cfg.InboxModeErr)
		}
		if saved := string(cfg.Marshal()); !strings.Contains(saved, `"inboxMode": `+raw) {
			t.Errorf("%s is not kept:\n%s", raw, saved)
		}
		cfg.InboxMode = InboxOff
		if saved := string(cfg.Marshal()); strings.Count(saved, InboxModeKey) != 1 || !strings.Contains(saved, `"inboxMode": "off"`) {
			t.Errorf("%s: a new choice does not replace it:\n%s", raw, saved)
		}
	}
	path := filepath.Join(t.TempDir(), "config.json")
	for _, mode := range []InboxMode{"", "hourly"} {
		if err := SaveInboxMode(path, mode); err == nil {
			t.Errorf("%q was saved", mode)
		}
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("a refused mode wrote the file")
	}
}

// SaveInboxMode touches only its own member.
func TestSaveInboxModeLeavesTheRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"minLines":-4,"inboxMode":"later","big":12345678901234567890}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveInboxMode(path, InboxCheckpoints); err != nil {
		t.Fatal(err)
	}
	const want = "{\n  \"minLines\": -4,\n  \"inboxMode\": \"checkpoints\",\n  \"big\": 12345678901234567890\n}\n"
	if data, _ := os.ReadFile(path); string(data) != want {
		t.Errorf("%s", data)
	}
}

// The settings of a repository cannot set the mode.
func TestRepositoryCannotSetInboxMode(t *testing.T) {
	with, _ := ParsePlanSettings([]byte(`{"tracking":"git","inboxMode":"checkpoints"}`))
	if without, _ := ParsePlanSettings([]byte(`{"tracking":"git"}`)); !reflect.DeepEqual(with, without) {
		t.Errorf("%+v", with)
	}
}
