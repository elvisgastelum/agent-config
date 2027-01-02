package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/tiers"
)

func roundTrip(t *testing.T, src string, opts Options) []byte {
	t.Helper()
	cfg, err := LoadWith(src, opts)
	if err != nil {
		t.Fatalf("LoadWith(%s): %v", src, err)
	}
	dst := filepath.Join(t.TempDir(), "config.json")
	if err := Save(dst, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestFixtures(t *testing.T) {
	wants, err := filepath.Glob("testdata/*.want.json")
	if err != nil || len(wants) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, want := range wants {
		name := strings.TrimSuffix(filepath.Base(want), ".want.json")
		t.Run(name, func(t *testing.T) {
			if runtime.GOOS == "windows" && (name == "fixture-rename" || name == "kick-off" || name == "plans") {
				t.Skip("the fixture catalog entries carry POSIX project paths like /work/app; config.go drops a project that filepath.IsAbs rejects, and on Windows /work/app has no drive, so the entry loses its project and the Linux golden cannot be compared (product gap: a rooted drive-less path is dropped) (RIG-113)")
			}
			opts := DefaultOptions()
			if name == "fixture-rename" {
				opts.Renames = map[string]string{"old-kaneo": "commit", "old-status": "statusline"}
			}
			wantBytes, err := os.ReadFile(want)
			if err != nil {
				t.Fatal(err)
			}
			got := roundTrip(t, filepath.Join("testdata", name+".json"), opts)
			if string(got) != string(wantBytes) {
				t.Errorf("output differs from %s:\n%s", want, got)
			}
		})
	}
}

func TestCurrentRoundTrips(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture catalog entries carry POSIX project paths like /work/app; config.go drops a project that filepath.IsAbs rejects, and on Windows /work/app has no drive, so the entry loses its project and the Linux golden cannot be compared (product gap: a rooted drive-less path is dropped) (RIG-113)")
	}
	src := filepath.Join("testdata", "current.json")
	orig, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if got := roundTrip(t, src, DefaultOptions()); string(got) != string(orig) {
		t.Errorf("current.json did not round-trip:\n%s", got)
	}
}

func TestKickOffRenamed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture catalog entries carry POSIX project paths like /work/app; config.go drops a project that filepath.IsAbs rejects, and on Windows /work/app has no drive, so the entry loses its project and the Linux golden cannot be compared (product gap: a rooted drive-less path is dropped) (RIG-113)")
	}
	cfg, err := Load(filepath.Join("testdata", "kick-off.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Catalog) != 2 || cfg.Catalog[0].Item != "brief" {
		t.Fatalf("catalog = %+v", cfg.Catalog)
	}
	e := cfg.Catalog[0]
	if e.Project != "/work/app" || len(e.Runtimes) != 2 {
		t.Errorf("entry = %+v", e)
	}
	if v, ok := e.Settings.Get("a"); !ok || v != "1" {
		t.Errorf("setting a = %q, %v", v, ok)
	}
	if got := RenamedItems["kick-off"]; got != "brief" {
		t.Errorf("RenamedItems[kick-off] = %q", got)
	}
}

func TestFigmaSourceOfTruthRenamed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture catalog entries carry POSIX project paths like /work/app; config.go drops a project that filepath.IsAbs rejects, and on Windows /work/app has no drive, so the entry loses its project (product gap: a rooted drive-less path is dropped) (RIG-113)")
	}
	cfg, err := Load(filepath.Join("testdata", "figma-source-of-truth.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Catalog) != 2 || cfg.Catalog[0].Item != "design-source-of-truth" {
		t.Fatalf("catalog = %+v", cfg.Catalog)
	}
	e := cfg.Catalog[0]
	if e.Project != "/work/app" || len(e.Runtimes) != 2 {
		t.Errorf("entry = %+v", e)
	}
	if v, ok := e.Settings.Get("frontend"); !ok || v != "suggested" {
		t.Errorf("setting frontend = %q, %v", v, ok)
	}
	if got := RenamedItems["figma-source-of-truth"]; got != "design-source-of-truth" {
		t.Errorf("RenamedItems[figma-source-of-truth] = %q", got)
	}
}

func TestRenamedEntryMergesWithCurrent(t *testing.T) {
	proj := filepath.Join(t.TempDir(), "app")
	quoted, err := json.Marshal(proj)
	if err != nil {
		t.Fatal(err)
	}
	const (
		old = `{"item":"figma-source-of-truth","runtimes":["codex","claude"],"settings":{"frontend":"off","backend":"required"}}`
		cur = `{"item":"design-source-of-truth","runtimes":["claude"],"settings":{"frontend":"required"}}`
	)
	merged := Entry{
		Item: "design-source-of-truth", Runtimes: []tiers.Runtime{"claude", "codex"},
		Settings: Settings{{"frontend", "required"}, {"backend", "required"}},
	}
	plainOld := Entry{
		Item: "design-source-of-truth", Runtimes: []tiers.Runtime{"codex", "claude"},
		Settings: Settings{{"frontend", "off"}, {"backend", "required"}},
	}
	plainCur := Entry{Item: "design-source-of-truth", Runtimes: []tiers.Runtime{"claude"}, Settings: Settings{{"frontend", "required"}}}
	inProject := func(s string) string { return `{"project":` + string(quoted) + `,` + s[1:] }
	at := func(e Entry) Entry { e.Project = proj; return e }

	tests := []struct {
		name    string
		entries []string
		want    []Entry
		keys    []string
	}{
		{"old first", []string{old, cur}, []Entry{merged}, nil},
		{"new first, new settings win", []string{cur, old}, []Entry{merged}, nil},
		{"same project", []string{inProject(old), inProject(cur)}, []Entry{at(merged)}, nil},
		{"different project", []string{inProject(old), cur}, []Entry{at(plainOld), plainCur}, nil},
		{"user and project scope", []string{old, inProject(cur)}, []Entry{plainOld, at(plainCur)}, nil},
		{"two current duplicates", []string{cur, cur}, []Entry{plainCur, plainCur}, nil},
		{"two old duplicates", []string{old, old}, []Entry{plainOld, plainOld}, nil},
		{"unknown keys", []string{
			`{"item":"figma-source-of-truth","later":1,"settings":{"deep":{"a":1}}}`,
			`{"item":"design-source-of-truth"}`,
		}, []Entry{{Item: "design-source-of-truth", Runtimes: []tiers.Runtime{}, Settings: Settings{}}}, []string{`"later": 1`, `"deep": {`}},
		{"unknown keys in both", []string{
			`{"item":"figma-source-of-truth","later":1,"both":"old","settings":{"x":{"a":1}}}`,
			`{"item":"design-source-of-truth","other":2,"both":"new","settings":{"y":{"b":1}}}`,
		}, []Entry{{Item: "design-source-of-truth", Runtimes: []tiers.Runtime{}, Settings: Settings{}}},
			[]string{`"later": 1`, `"other": 2`, `"both": "new"`, `"x": {`, `"y": {`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check := func(data []byte) Config {
				t.Helper()
				cfg, err := Parse(data, DefaultOptions())
				if err != nil {
					t.Fatal(err)
				}
				got := slices.Clone(cfg.Catalog)
				for i := range got {
					got[i].extra, got[i].settingsExtra = "", ""
					if len(got[i].Settings) == 0 {
						got[i].Settings = Settings{}
					}
				}
				if !reflect.DeepEqual(got, tt.want) {
					t.Errorf("catalog = %+v, want %+v", got, tt.want)
				}
				return cfg
			}
			saved := check([]byte(`{"catalog":[` + strings.Join(tt.entries, ",") + `]}`)).Marshal()
			check(saved)
			if strings.Contains(string(saved), "figma-source-of-truth") {
				t.Errorf("old name saved:\n%s", saved)
			}
			for _, k := range tt.keys {
				if !strings.Contains(string(saved), k) {
					t.Errorf("saved lacks %s:\n%s", k, saved)
				}
			}
		})
	}
}

func TestLegacyRuntimesSaveTwice(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg, err := Load(filepath.Join("testdata", "legacy-runtimes.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(path)
	cfg2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(path, cfg2); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(path)
	if string(first) != string(second) {
		t.Errorf("second save differs:\n%s\n%s", first, second)
	}
	if strings.Contains(string(second), "\n  \"runtimes\"") {
		t.Error("top-level runtimes written back")
	}
}

func TestParseEdgeCases(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantErr bool
		minLine int
	}{
		{"null", "null", true, 0},
		{"number", "5", false, DefaultMinLines},
		{"array", "[1]", false, DefaultMinLines},
		{"string", `"x"`, false, DefaultMinLines},
		{"empty", "", false, DefaultMinLines},
		{"trailing", `{} x`, false, DefaultMinLines},
		{"huge minLines", `{"minLines":1e300}`, false, DefaultMinLines},
		{"half minLines", `{"minLines":0.5}`, false, 0},
		{"dup key", `{"minLines":5,"minLines":9}`, false, 9},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Parse([]byte(tt.in), DefaultOptions())
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if !tt.wantErr && cfg.MinLines != tt.minLine {
				t.Errorf("MinLines = %d, want %d", cfg.MinLines, tt.minLine)
			}
		})
	}
}

func TestMissingFileIsDefault(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(cfg.Marshal()) != string(Default().Marshal()) {
		t.Error("missing file did not yield defaults")
	}
}

func TestSaveCreatesDirAndOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b", "config.json")
	if err := Save(path, Default()); err != nil {
		t.Fatal(err)
	}
	c := Default()
	c.MinLines = 7
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(c.Marshal()) {
		t.Error("file not overwritten")
	}
}

func TestWriteString(t *testing.T) {
	in := "\"\\\b\f\n\r\t\x01\x1f<>&\u2028\u2029\x7f\u00e9"
	want := "\"\\\"\\\\\\b\\f\\n\\r\\t\\u0001\\u001f<>&\u2028\u2029\x7f\u00e9\""
	var b strings.Builder
	writeString(&b, in)
	if b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

func TestSettingsOrdering(t *testing.T) {
	v, err := decodeDocument([]byte(`{"b":"2","10":"ten","a":"1","2":"two","01":"z","n":5,"4294967295":"big"}`))
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, s := range settingsOf(v) {
		keys = append(keys, s.Key)
	}
	want := []string{"2", "10", "b", "a", "01", "4294967295"}
	if !slices.Equal(keys, want) {
		t.Errorf("keys = %v, want %v", keys, want)
	}
	arr, _ := decodeDocument([]byte(`["x",1,"y"]`))
	got := settingsOf(arr)
	if len(got) != 2 || got[1].Key != "2" {
		t.Errorf("array settings = %v", got)
	}
	str, _ := decodeDocument([]byte(`"ab"`))
	if got := settingsOf(str); len(got) != 2 || got[1] != (Setting{"1", "b"}) {
		t.Errorf("string settings = %v", got)
	}
}

func TestSettingsSkipProto(t *testing.T) {
	cfg, err := Parse([]byte(`{"version":1,"catalog":[{"item":"kaneo","settings":{"__proto__":"x","a":"1"}}]}`), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Catalog) != 1 {
		t.Fatalf("catalog = %+v", cfg.Catalog)
	}
	if got := cfg.Catalog[0].Settings; !slices.Equal(got, Settings{{"a", "1"}}) {
		t.Errorf("settings = %v, want [{a 1}]", got)
	}
}

func TestSettingsSet(t *testing.T) {
	var s Settings
	s.Set("a", "1")
	s.Set("b", "2")
	s.Set("a", "3")
	if v, _ := s.Get("a"); v != "3" || len(s) != 2 {
		t.Errorf("settings = %v", s)
	}
}

func TestParsePlanSettings(t *testing.T) {
	const tokenMsg = "token fields are not allowed in settings files; keep Kaneo tokens out of them"
	tests := []struct {
		name, in string
		want     PlanSettings
		errHas   string
	}{
		{"full", `{"kaneo":{"project":"rig","url":"https://k.example.com"},"tracking":"kaneo"}`,
			PlanSettings{Tracking: "kaneo", KaneoURL: "https://k.example.com", KaneoProject: "rig"}, ""},
		{"instance", `{"kaneo":{"instance":"work"}}`, PlanSettings{KaneoInstance: "work"}, ""},
		{"unknown key", `{"foo":1}`, PlanSettings{}, "foo: unknown field"},
		{"kaneo token", `{"kaneo":{"token":"x"}}`, PlanSettings{}, "kaneo.token: " + tokenMsg},
		{"api token", `{"apiToken":"x"}`, PlanSettings{}, "apiToken: " + tokenMsg},
		{"bad tracking", `{"tracking":"svn"}`, PlanSettings{Tracking: "svn"}, `tracking: unknown value "svn" (want local, git, plan-repo or kaneo)`},
		{"bad url", `{"kaneo":{"url":"ftp://x"}}`, PlanSettings{KaneoURL: "ftp://x"}, "kaneo.url: must be an http or https URL"},
		{"both", `{"kaneo":{"instance":"a","url":"https://x.io"}}`, PlanSettings{KaneoInstance: "a", KaneoURL: "https://x.io"}, "kaneo: set instance or url, not both"},
		{"wrong type", `{"tracking":3}`, PlanSettings{}, "tracking: must be a string"},
		{"empty", `{"kaneo":{"project":""}}`, PlanSettings{}, "kaneo.project: must not be empty"},
		{"minimum", `{"minAgiVersion":"0.36.0"}`, PlanSettings{MinAgiVersion: "0.36.0"}, ""},
		{"malformed minimum", `{"minAgiVersion":"v1"}`, PlanSettings{}, `minAgiVersion: "v1" must be an agi release version`},
		{"minimum of the wrong type", `{"minAgiVersion":36}`, PlanSettings{}, "minAgiVersion: must be a string"},
		{"plan repo", `{"planRepo":{"remote":"git@github.com:team/plans.git","product":"yoomi"}}`,
			PlanSettings{PlanRepoRemote: "git@github.com:team/plans.git", PlanRepoProduct: "yoomi"}, ""},
		{"plan repo of the wrong type", `{"planRepo":"git@github.com:team/plans.git"}`, PlanSettings{}, "planRepo: must be an object"},
		{"plan repo without a product", `{"planRepo":{"remote":"git@github.com:team/plans.git"}}`, PlanSettings{}, "planRepo: needs remote and product"},
		{"plan repo without a remote", `{"planRepo":{"product":"yoomi"}}`, PlanSettings{}, "planRepo: needs remote and product"},
		{"plan repo unknown key", `{"planRepo":{"remote":"git@github.com:team/plans.git","product":"yoomi","path":"/x"}}`, PlanSettings{}, `planRepo: "path": unknown field`},
		{"plan repo token", `{"planRepo":{"token":"x"}}`, PlanSettings{}, `planRepo: "token": unknown field`},
		{"plan repo key with an escape", `{"planRepo":{"\u001b[2J":1}}`, PlanSettings{}, `planRepo: "\x1b[2J": unknown field`},
		{"plan repo remote type", `{"planRepo":{"remote":1,"product":"yoomi"}}`, PlanSettings{}, "planRepo.remote: must be a string"},
		{"plan repo file remote", `{"planRepo":{"remote":"file:///srv/plans","product":"yoomi"}}`, PlanSettings{}, "planRepo.remote: is not a git remote URL"},
		{"plan repo credentials", `{"planRepo":{"remote":"https://s3cret@github.com/team/plans","product":"yoomi"}}`, PlanSettings{}, "planRepo.remote: must not carry credentials"},
		{"plan repo product", `{"planRepo":{"remote":"git@github.com:team/plans.git","product":"../x"}}`, PlanSettings{}, `planRepo.product: "../x" is not a valid product id`},
		{"hosts", `{"hosts":{"gh.example.com":"github","gl.example.com":"gitlab","gt.example.com":"gitea","10.0.0.1":"git"}}`,
			PlanSettings{Hosts: map[string]string{"gh.example.com": "github", "gl.example.com": "gitlab", "gt.example.com": "gitea", "10.0.0.1": "git"}}, ""},
		{"empty hosts", `{"hosts":{}}`, PlanSettings{Hosts: map[string]string{}}, ""},
		{"hosts of the wrong type", `{"hosts":"gitlab"}`, PlanSettings{}, "hosts: must be an object"},
		{"host in upper case", `{"hosts":{"Git.example.com":"gitlab"}}`, PlanSettings{}, `hosts: "Git.example.com" is not a host name`},
		{"host with a port", `{"hosts":{"git.example.com:22":"gitlab"}}`, PlanSettings{}, `hosts: "git.example.com:22" is not a host name`},
		{"host kind of the wrong type", `{"hosts":{"git.example.com":1}}`, PlanSettings{}, "hosts.git.example.com: must be a string"},
		{"unknown host kind", `{"hosts":{"git.example.com":"svn"}}`, PlanSettings{}, `hosts.git.example.com: unknown provider "svn" (want github, gitlab, gitea or git)`},
		{"host named token", `{"hosts":{"token.example.com":"gitea"}}`, PlanSettings{Hosts: map[string]string{"token.example.com": "gitea"}}, ""},
		{"null", `null`, PlanSettings{}, "must be a JSON object"},
		{"invalid json", `{`, PlanSettings{}, "invalid JSON: "},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParsePlanSettings([]byte(tc.in))
			if tc.errHas == "" {
				if err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.errHas) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.errHas)
			}
		})
	}
}

func TestMinAgiVersionBesideAnUnknownField(t *testing.T) {
	got, err := ParsePlanSettings([]byte(`{"foo":1,"minAgiVersion":"0.36.0"}`))
	if err == nil || !strings.Contains(err.Error(), "foo: unknown field") || got.MinAgiVersion != "0.36.0" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestGlobalMinAgiVersionIsUnknownAndKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"plans":{"minAgiVersion":"0.36.0"}}`), 0o666); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PlansErr == nil || cfg.PlansErr.Error() != "plans.minAgiVersion: unknown field" || cfg.Plans.MinAgiVersion != "" {
		t.Fatalf("PlansErr = %v, Plans = %+v", cfg.PlansErr, cfg.Plans)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if saved, _ := os.ReadFile(path); !strings.Contains(string(saved), `"minAgiVersion": "0.36.0"`) {
		t.Errorf("saved:\n%s", saved)
	}
}

func TestGlobalPlanRepoIsUnknownAndKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"plans":{"planRepo":{"remote":"git@github.com:team/plans.git","product":"yoomi"}}}`), 0o666); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PlansErr == nil || cfg.PlansErr.Error() != "plans.planRepo: unknown field" || !cfg.Plans.IsZero() {
		t.Fatalf("PlansErr = %v, Plans = %+v", cfg.PlansErr, cfg.Plans)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if saved, _ := os.ReadFile(path); !strings.Contains(string(saved), `"product": "yoomi"`) {
		t.Errorf("saved:\n%s", saved)
	}
}

func TestGlobalHostsIsUnknownAndKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"plans":{"hosts":{"git.example.com":"gitlab"}}}`), 0o666); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PlansErr == nil || cfg.PlansErr.Error() != "plans.hosts: unknown field" || !cfg.Plans.IsZero() {
		t.Fatalf("PlansErr = %v, Plans = %+v", cfg.PlansErr, cfg.Plans)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if saved, _ := os.ReadFile(path); !strings.Contains(string(saved), `"git.example.com": "gitlab"`) {
		t.Errorf("saved:\n%s", saved)
	}
}

func TestInvalidPlansLoadLeniently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	src := `{"plans":{"tracking":"svn","foo":1,"token":"s","kaneo":{"url":"https://k.io","apiToken":"s"}}}`
	if err := os.WriteFile(path, []byte(src), 0o666); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PlansErr == nil || !strings.Contains(cfg.PlansErr.Error(), "plans.token") {
		t.Fatalf("PlansErr = %v", cfg.PlansErr)
	}
	if cfg.Plans.Tracking != "svn" || cfg.Plans.KaneoURL != "https://k.io" {
		t.Fatalf("Plans = %+v", cfg.Plans)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(path)
	s := string(saved)
	if !strings.Contains(s, `"tracking": "svn"`) || !strings.Contains(s, `"foo": 1`) || strings.Contains(strings.ToLower(s), "token") {
		t.Errorf("saved:\n%s", s)
	}
}

func TestDuplicateKaneoInstances(t *testing.T) {
	src := `{"kaneoInstances":[{"name":"x","url":"https://a.io"},{"name":"x","url":"https://b.io"}]}`
	cfg, err := Parse([]byte(src), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PlansErr == nil || !strings.Contains(cfg.PlansErr.Error(), `kaneoInstances[1].name: duplicate name "x"`) {
		t.Fatalf("PlansErr = %v", cfg.PlansErr)
	}
	if len(cfg.KaneoInstances) != 2 {
		t.Errorf("instances = %+v", cfg.KaneoInstances)
	}
}

func TestKaneoInstancesURLScheme(t *testing.T) {
	for _, u := range []string{"https://k.example.com", "http://localhost:3000", "http://127.0.0.1:3000"} {
		src := `{"kaneoInstances":[{"name":"work","url":"` + u + `"}]}`
		cfg, err := Parse([]byte(src), DefaultOptions())
		if err != nil || cfg.PlansErr != nil || len(cfg.KaneoInstances) != 1 {
			t.Errorf("%s: err=%v PlansErr=%v instances=%+v", u, err, cfg.PlansErr, cfg.KaneoInstances)
		}
	}
	src := `{"kaneoInstances":[{"name":"work","url":"http://k.example.com"}]}`
	cfg, err := Parse([]byte(src), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PlansErr == nil {
		t.Fatal("PlansErr = nil")
	}
	for _, want := range []string{"kaneoInstances[0].url", `"work"`, "must use https"} {
		if !strings.Contains(cfg.PlansErr.Error(), want) {
			t.Errorf("PlansErr = %v, missing %q", cfg.PlansErr, want)
		}
	}
	if strings.Contains(cfg.PlansErr.Error(), "k.example.com") {
		t.Errorf("PlansErr = %v, echoes the URL", cfg.PlansErr)
	}
}

func TestCheckFile(t *testing.T) {
	cases := []struct {
		name    string
		content *string
		dir     bool
		want    string // substring of the error; empty means nil
	}{
		{name: "missing"},
		{name: "empty", content: ptr(""), want: "config.json is not valid JSON"},
		{name: "open brace", content: ptr("{"), want: "config.json is not valid JSON"},
		{name: "array", content: ptr("[]"), want: "config.json is not a JSON object"},
		{name: "string", content: ptr(`"x"`), want: "config.json is not a JSON object"},
		{name: "null", content: ptr("null"), want: "config.json is not a JSON object"},
		{name: "empty object", content: ptr("{}")},
		{name: "plans", content: ptr(`{"plans":{"tracking":"git"}}`)},
		{name: "directory", dir: true, want: "config.json cannot be read"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			switch {
			case c.dir:
				if err := os.Mkdir(path, 0o755); err != nil {
					t.Fatal(err)
				}
			case c.content != nil:
				if err := os.WriteFile(path, []byte(*c.content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			err := CheckFile(path)
			switch {
			case c.want == "" && err != nil:
				t.Errorf("CheckFile = %v, want nil", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Errorf("CheckFile = %v, want an error containing %q", err, c.want)
			}
		})
	}
}

func ptr(s string) *string { return &s }

func TestDesignRootRoundTrips(t *testing.T) {
	src := filepath.Join(t.TempDir(), "in.json")
	if err := os.WriteFile(src, []byte(`{"design_root": "/some/dir"}`), 0o666); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(src)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DesignRoot != "/some/dir" {
		t.Fatalf("DesignRoot = %q, want /some/dir", cfg.DesignRoot)
	}
	dst := filepath.Join(t.TempDir(), "config.json")
	if err := Save(dst, cfg); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dst)
	if !strings.HasSuffix(string(got), "\n  \"design_root\": \"/some/dir\"\n}\n") {
		t.Errorf("design_root is not the last member:\n%s", got)
	}
	again, err := Load(dst)
	if err != nil || again.DesignRoot != "/some/dir" {
		t.Errorf("second Load = %q, %v; want /some/dir", again.DesignRoot, err)
	}
}

func TestDesignRootUnsetIsNotWritten(t *testing.T) {
	if got := Default().Marshal(); strings.Contains(string(got), DesignRootKey) {
		t.Errorf("unset design_root was written:\n%s", got)
	}
}

func TestDesignRootIgnoresNonStringAndBlank(t *testing.T) {
	for _, doc := range []string{`{"design_root": 5}`, `{"design_root": "  "}`, `{"design_root": null}`} {
		cfg, err := Parse([]byte(doc), DefaultOptions())
		if err != nil || cfg.DesignRoot != "" {
			t.Errorf("%s: DesignRoot = %q, %v; want empty", doc, cfg.DesignRoot, err)
		}
	}
}

func TestEntryAutomatic(t *testing.T) {
	const head = `{"catalog":[{"item":"design-source-of-truth","runtimes":["claude"],"settings":{}`
	plain, err := Parse([]byte(head+`}]}`), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, member string
		want         bool
		saved        string // the member as written after settings; empty means not written
	}{
		{"true", `,"automatic":true`, true, `"automatic": true`},
		{"false", `,"automatic":false`, false, ""},
		{"absent", "", false, ""},
		{"not a boolean", `,"automatic":"yes"`, false, `"automatic": "yes"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := Parse([]byte(head+c.member+`}]}`), DefaultOptions())
			if err != nil {
				t.Fatal(err)
			}
			if len(cfg.Catalog) != 1 || cfg.Catalog[0].Automatic != c.want {
				t.Fatalf("catalog = %+v, want Automatic %v", cfg.Catalog, c.want)
			}
			saved := string(cfg.Marshal())
			if c.saved == "" {
				if saved != string(plain.Marshal()) {
					t.Errorf("saved:\n%s", saved)
				}
				return
			}
			at, settings := strings.Index(saved, c.saved), strings.Index(saved, `"settings"`)
			if at < 0 || at < settings {
				t.Errorf("saved lacks %s after settings:\n%s", c.saved, saved)
			}
		})
	}
}

func TestRenamedEntryMergeKeepsAutomaticOfBoth(t *testing.T) {
	for _, c := range []struct {
		old, cur, want bool
	}{{true, true, true}, {true, false, false}, {false, true, false}} {
		doc := fmt.Sprintf(`{"catalog":[{"item":"figma-source-of-truth","automatic":%v},{"item":"design-source-of-truth","automatic":%v}]}`, c.old, c.cur)
		cfg, err := Parse([]byte(doc), DefaultOptions())
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Catalog) != 1 || cfg.Catalog[0].Automatic != c.want {
			t.Errorf("old=%v current=%v: catalog = %+v", c.old, c.cur, cfg.Catalog)
		}
	}
}
