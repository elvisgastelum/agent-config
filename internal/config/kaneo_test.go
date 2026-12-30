package config

import (
	"strconv"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// A saved kaneo entry loads as the track item, and Kaneo becomes the tracking of a user who saved none.
func TestKaneoEntryBecomesTrack(t *testing.T) {
	const kaneo = `{"item":"kaneo","runtimes":["claude","pi"],"settings":{"url":"https://k.io"}}`
	for _, c := range []struct {
		name, src, tracking, from string
		runtimes                  int
		unreadable                bool
	}{
		{name: "alone", src: `{"catalog":[` + kaneo + `]}`, tracking: "kaneo", runtimes: 2},
		{name: "beside plan settings of another kind", src: `{"catalog":[` + kaneo + `],"plans":{"kaneo":{"project":"RIG"}}}`, tracking: "kaneo", runtimes: 2},
		{name: "beside another tracking", src: `{"catalog":[` + kaneo + `],"plans":{"tracking":"git"}}`, tracking: "git", from: "kaneo", runtimes: 2},
		{name: "beside a tracking of a later version", src: `{"catalog":[` + kaneo + `],"plans":{"tracking":"later"}}`, tracking: "later", from: "kaneo", runtimes: 2, unreadable: true},
		{name: "before a track entry", src: `{"catalog":[` + kaneo + `,{"item":"track","runtimes":["claude","codex"]}],"plans":{"tracking":"local"}}`, tracking: "local", from: "kaneo", runtimes: 3},
		{name: "after a track entry", src: `{"catalog":[{"item":"track","runtimes":["claude","codex"]},` + kaneo + `],"plans":{"tracking":"kaneo"}}`, tracking: "kaneo", runtimes: 3},
		{name: "in a project", src: `{"catalog":[{"item":"kaneo","project":` + strconv.Quote(t.TempDir()) + `,"runtimes":["claude"],"settings":{"url":"https://k.io"}}]}`, from: "kaneo", runtimes: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := Parse([]byte(c.src), DefaultOptions())
			if err != nil {
				t.Fatal(err)
			}
			for range 2 { // as it loads, and as it was saved and loads again
				if len(cfg.Catalog) != 1 || (cfg.PlansErr != nil) != c.unreadable {
					t.Fatalf("catalog %+v, plans error %v", cfg.Catalog, cfg.PlansErr)
				}
				e := cfg.Catalog[0]
				url, _ := e.Settings.Get("url")
				if e.Item != TrackItem || e.MigratedFrom != c.from || len(e.Runtimes) != c.runtimes || url != "https://k.io" || cfg.Plans.Tracking != c.tracking {
					t.Errorf("entry %+v, tracking %q", e, cfg.Plans.Tracking)
				}
				text := cfg.Marshal()
				if got := strings.Contains(string(text), `"migratedFrom": "kaneo"`); got != (c.from != "") {
					t.Errorf("saved with the mark: %v\n%s", got, text)
				}
				if cfg, err = Parse(text, DefaultOptions()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// Only a track entry can have been the kaneo item: the member stays an unknown one anywhere else.
func TestMigratedFromElsewhere(t *testing.T) {
	cfg, err := Parse([]byte(`{"catalog":[{"item":"commit","runtimes":["claude"],"migratedFrom":"kaneo"},{"item":"track","runtimes":["claude"],"migratedFrom":"later"}]}`), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range cfg.Catalog {
		if e.MigratedFrom != "" || len(e.Runtimes) != 1 || e.Runtimes[0] != tiers.Claude {
			t.Errorf("entry %+v", e)
		}
	}
	if text := string(cfg.Marshal()); !strings.Contains(text, `"migratedFrom": "later"`) || cfg.Plans.Tracking != "" {
		t.Errorf("saved %s", text)
	}
}
