package planrepo

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/version"
)

const minimal = `{"format":1,"minAgiVersion":"0.37.0"}`

func write(t *testing.T, body string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, SettingsFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// setBuild makes the running build version v of line.
func setBuild(t *testing.T, v, line string) {
	t.Helper()
	oldV, oldL := version.Version, version.Line
	t.Cleanup(func() { version.Version, version.Line = oldV, oldL })
	version.Version, version.Line = v, line
}

func TestLoadDefaults(t *testing.T) {
	setBuild(t, "0.37.0", version.LineMain)
	s, notice, err := Load(write(t, minimal))
	if err != nil || notice != "" {
		t.Fatalf("notice %q, err %v", notice, err)
	}
	want := Settings{Format: 1, MinAgiVersion: "0.37.0", SprintDays: 14, EventRetentionDays: 30}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got %+v, want %+v", s, want)
	}
}

func TestLoadFull(t *testing.T) {
	setBuild(t, "0.38.0", version.LineMain)
	s, _, err := Load(write(t, `{
  "format": 1,
  "minAgiVersion": "0.37.0",
  "products": [
    { "id": "yoomi", "name": "Yoomi – la app", "urlTemplate": "https://prd.example.com/{product}/{slug}" },
    { "id": "boxha" }
  ],
  "hosts": { "github.com": "github", "gitlab.example.com": "gitlab", "homelab": "gitea", "10.0.0.2": "git" },
  "sprintDays": 7,
  "eventRetentionDays": 90
}`))
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{
		Format: 1, MinAgiVersion: "0.37.0", SprintDays: 7, EventRetentionDays: 90,
		Products: []Product{
			{ID: "yoomi", Name: "Yoomi – la app", URLTemplate: "https://prd.example.com/{product}/{slug}"},
			{ID: "boxha"},
		},
		Hosts: map[string]Provider{
			"github.com": ProviderGitHub, "gitlab.example.com": ProviderGitLab, "homelab": ProviderGitea, "10.0.0.2": ProviderGit,
		},
	}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got %+v, want %+v", s, want)
	}
}

func TestLoadRefusesAnOlderBuild(t *testing.T) {
	for _, tc := range []struct{ name, running, line, body, channel string }{
		{"stable", "0.36.0", version.LineMain, minimal, "stable"},
		{"experimental", "0.36.0", version.LineMain, `{"format":1,"minAgiVersion":"0.37.0-exp.2"}`, "experimental"},
		{"development", "0.37.0-dev.1", version.LineMain, `{"format":1,"minAgiVersion":"0.37.0-dev.2"}`, "development"},
		{"pre-release of the minimum", "0.37.0-exp.9", version.LineMain, minimal, "stable"},
		{"gueyp build", "0.36.0-gueyp.exp.1", version.LineGueyp, minimal, "experimental"},
		{"gueyp minimum", "0.36.0", version.LineMain, `{"format":1,"minAgiVersion":"0.37.0-gueyp.exp.1"}`, "stable"},
		{"make install build", "0.36.0+3.g0a1b", version.LineMain, minimal, "stable"},
		{"newer format and keys", "0.36.0", version.LineMain, `{"later":1,"format":2,"minAgiVersion":"0.37.0"}`, "stable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setBuild(t, tc.running, tc.line)
			root := write(t, tc.body)
			s, notice, err := Load(root)
			if !errors.Is(err, ErrTooOld) || notice != "" || !reflect.DeepEqual(s, Settings{}) {
				t.Fatalf("got %+v, %q, %v", s, notice, err)
			}
			for _, want := range []string{
				filepath.Join(root, SettingsFile), "agi 0.37.0", "this is agi " + tc.running, "will not read or write",
				"switch to the " + tc.channel + " channel with `agi self-update --channel " + tc.channel + "`",
			} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%q lacks %q", err, want)
				}
			}
		})
	}
}

func TestLoadRefusesANewerFormat(t *testing.T) {
	for _, tc := range []struct{ name, running, body string }{
		{"minimum met", "0.37.0", `{"format":2,"minAgiVersion":"0.37.0","later":1}`},
		{"unknown version", "0.30.0-dev", `{"format":2,"minAgiVersion":"0.37.0"}`},
		{"minimum of a later kind", "0.37.0", `{"format":2,"minAgiVersion":"1.0.0-lts.1"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setBuild(t, tc.running, version.LineMain)
			_, _, err := Load(write(t, tc.body))
			if !errors.Is(err, ErrTooOld) || !strings.Contains(err.Error(), "format 2") || !strings.Contains(err.Error(), "`agi self-update`") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

// A build without a release version is let through, and the notice says it was not checked.
func TestLoadWithoutAReleaseVersion(t *testing.T) {
	for _, v := range []string{"0.30.0-dev", "0.38.0-0.snapshot+abc"} {
		setBuild(t, v, version.LineMain)
		s, notice, err := Load(write(t, minimal))
		if err != nil || s.SprintDays != DefaultSprintDays {
			t.Fatalf("%s: got %+v, %v", v, s, err)
		}
		for _, want := range []string{v, "not checked", "agi 0.37.0"} {
			if !strings.Contains(notice, want) {
				t.Errorf("notice %q lacks %q", notice, want)
			}
		}
	}
}

func TestLoadInvalid(t *testing.T) {
	setBuild(t, "0.37.0", version.LineMain)
	with := func(member string) string { return `{"format":1,"minAgiVersion":"0.37.0",` + member + `}` }
	for _, tc := range []struct{ name, body, errHas string }{
		{"empty", ``, "invalid JSON"},
		{"conflict markers", "<<<<<<< HEAD\n" + minimal, "invalid JSON"},
		{"trailing data", minimal + `{}`, "invalid JSON"},
		{"array", `[]`, "must be a JSON object"},
		{"too large", with(`"x":"` + strings.Repeat("a", maxSettingsSize) + `"`), "is larger than 256 KiB"},
		{"no format", `{"minAgiVersion":"0.37.0"}`, "format: is missing"},
		{"format 0", `{"format":0,"minAgiVersion":"0.37.0"}`, "format: must be a whole number"},
		{"format string", `{"format":"1","minAgiVersion":"0.37.0"}`, "format: must be a whole number"},
		{"format null", `{"format":null,"minAgiVersion":"0.37.0"}`, "format: must be a whole number"},
		{"no minimum", `{"format":1}`, "minAgiVersion: is missing"},
		{"minimum type", `{"format":1,"minAgiVersion":37}`, "minAgiVersion: must be a string"},
		{"minimum value", `{"format":1,"minAgiVersion":"v1"}`, `minAgiVersion: "v1" must be`},
		{"unknown key", with(`"later":1`), `"later": unknown field`},
		{"key in another case", with(`"SprintDays":7`), `"SprintDays": unknown field`},
		{"key set twice", with(`"format":1`), `"format": is set twice`},
		{"escape in a key", with(`"\u001b[31m":1`), `"\x1b[31m": unknown field`},
		{"sprint 0", with(`"sprintDays":0`), "sprintDays: must be a whole number from 1 to 366"},
		{"sprint fraction", with(`"sprintDays":1.5`), "sprintDays: must be"},
		{"sprint too long", with(`"sprintDays":367`), "sprintDays: must be"},
		{"retention 0", with(`"eventRetentionDays":0`), "eventRetentionDays: must be a whole number from 1 to 3650"},
		{"retention overflow", with(`"eventRetentionDays":99999999999999999999`), "eventRetentionDays: must be"},
		{"products type", with(`"products":{}`), "products: must be an array"},
		{"product type", with(`"products":["a"]`), "products[0]: must be a JSON object"},
		{"product without id", with(`"products":[{"name":"A"}]`), `products[0].id: "" is not a valid product id`},
		{"product path escape", with(`"products":[{"id":"../a"}]`), `products[0].id: "../a" is not a valid product id`},
		{"product device name", with(`"products":[{"id":"nul"}]`), "cannot name a folder on Windows"},
		{"product twice", with(`"products":[{"id":"a"},{"id":"a"}]`), `products[1].id: duplicate id "a"`},
		{"product key", with(`"products":[{"id":"a","prd_path":"/x"}]`), `products[0]: "prd_path": unknown field`},
		{"product name type", with(`"products":[{"id":"a","name":1}]`), "products[0].name: must be a string"},
		{"product name escape", with(`"products":[{"id":"a","name":"\u001b[31m"}]`), "products[0].name: must be at most"},
		{"product name bidi", with(`"products":[{"id":"a","name":"a\u202eb"}]`), "products[0].name: must be at most"},
		{"product name length", with(`"products":[{"id":"a","name":"` + strings.Repeat("a", 101) + `"}]`), "products[0].name: must be at most"},
		{"template", with(`"products":[{"id":"a","urlTemplate":"file:///{slug}"}]`), "products[0].urlTemplate:"},
		{"template space", with(`"products":[{"id":"a","urlTemplate":"https://x/ {slug}"}]`), "without spaces"},
		{"hosts type", with(`"hosts":[]`), "hosts: must be a JSON object"},
		{"host with port", with(`"hosts":{"git.example.com:22":"git"}`), `hosts: "git.example.com:22" is not a host name`},
		{"host upper case", with(`"hosts":{"GitHub.com":"github"}`), "is not a host name"},
		{"provider", with(`"hosts":{"github.com":"svn"}`), `hosts.github.com: unknown provider "svn"`},
		{"provider type", with(`"hosts":{"github.com":1}`), "hosts.github.com: must be a string"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := write(t, tc.body)
			s, _, err := Load(root)
			if err == nil || errors.Is(err, ErrTooOld) || !reflect.DeepEqual(s, Settings{}) {
				t.Fatalf("got %+v, %v", s, err)
			}
			if !strings.HasPrefix(err.Error(), filepath.Join(root, SettingsFile)+": ") || !strings.Contains(err.Error(), tc.errHas) {
				t.Errorf("err = %q, want %q", err, tc.errHas)
			}
		})
	}
}

func TestLoadNeedsARegularFile(t *testing.T) {
	setBuild(t, "0.37.0", version.LineMain)
	if _, _, err := Load(t.TempDir()); !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "not a plan repo") {
		t.Errorf("missing: %v", err)
	}

	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, SettingsFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(root); err == nil || !strings.Contains(err.Error(), "must be a regular file") {
		t.Errorf("folder: %v", err)
	}

	if runtime.GOOS == "windows" {
		t.Skip("symlinks need a privilege on Windows")
	}
	root = t.TempDir()
	if err := os.Symlink(filepath.Join(write(t, minimal), SettingsFile), filepath.Join(root, SettingsFile)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(root); err == nil || !strings.Contains(err.Error(), "must be a regular file") {
		t.Errorf("symlink: %v", err)
	}
}

// TestFirstMinimum: a new plan repo lets in only an agi that can read what the others write, and the one that made it.
func TestFirstMinimum(t *testing.T) {
	for running, want := range map[string]string{"0.37.1+3.gabc": "0.37.1", "0.38.0-exp.2": "0.38.0-exp.2", "0.38.0": "0.38.0", "0.39.0": "0.38.0", "dev": "0.38.0"} {
		if got := firstMinimum(running); got != want {
			t.Errorf("%s writes %s, want %s", running, got, want)
		}
	}
}
