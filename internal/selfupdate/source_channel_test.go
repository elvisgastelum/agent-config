package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/version"
)

func TestParseChannel(t *testing.T) {
	for in, want := range map[string]string{
		"stable": ChannelStable, "development": ChannelDevelopment,
		"pre": ChannelDevelopment, "experimental": ChannelExperimental,
	} {
		got, err := ParseChannel(in)
		if err != nil || got != want {
			t.Errorf("ParseChannel(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "Stable", "beta"} {
		_, err := ParseChannel(in)
		if err == nil || !strings.Contains(err.Error(), "unknown channel") || !strings.Contains(err.Error(), "stable, development or experimental") {
			t.Errorf("ParseChannel(%q) err = %v", in, err)
		}
	}
}

func TestClassifyTag(t *testing.T) {
	M, G := version.LineMain, version.LineGueyp
	tests := []struct {
		v       string
		line    string
		channel string
		ok      bool
	}{
		{"0.30.0", M, ChannelStable, true},
		{"0.31.0-dev.2", M, ChannelDevelopment, true},
		{"0.31.0-exp.10", M, ChannelExperimental, true},
		{"0.31.0-gueyp.3", G, ChannelStable, true},
		{"0.31.0-gueyp.dev.3", G, ChannelDevelopment, true},
		{"0.31.0-gueyp.exp.3", G, ChannelExperimental, true},
		{"0.31.0-alpha.1", "", "", false},
		{"0.31.0-beta.1", "", "", false},
		{"0.31.0-rc.1", "", "", false},
		{"0.31.0-dev", "", "", false},
		{"0.31.0-exp", "", "", false},
		{"0.31.0-dev.x", "", "", false},
		{"0.31.0-dev.1.2", "", "", false},
		{"0.31.0-gueyp", "", "", false},
		{"0.31.0-gueyp.dev", "", "", false},
		{"0.31.0-gueyp.x.1", "", "", false},
		{"0.31.0-gueyp.1.2", "", "", false},
		{"0.31.0-other.1", "", "", false},
		{"0.31.0-dev.1+abc", "", "", false},
		{"v0.30.0", "", "", false},
		{"garbage", "", "", false},
	}
	for _, tc := range tests {
		line, channel, ok := classifyTag(tc.v)
		if line != tc.line || channel != tc.channel || ok != tc.ok {
			t.Errorf("classifyTag(%q) = %q, %q, %v; want %q, %q, %v", tc.v, line, channel, ok, tc.line, tc.channel, tc.ok)
		}
	}
}

func TestIsReleaseVersion(t *testing.T) {
	for v, want := range map[string]bool{
		"0.30.0":                true,
		"0.31.0-dev.2":          true,
		"0.31.0-alpha.1":        true,
		"0.31.0-gueyp.exp.3":    true,
		"0.30.0-dev":            false,
		"0.30.0-0.snapshot+abc": false,
		"0.30.0+abc":            false,
		"0.31.0-dev.2+abc":      false,
		"garbage":               false,
		"":                      false,
	} {
		if got := isReleaseVersion(v); got != want {
			t.Errorf("isReleaseVersion(%q) = %v, want %v", v, got, want)
		}
	}
}

func listingServer(t *testing.T, tags []string) *source {
	t.Helper()
	type rel struct {
		TagName string `json:"tag_name"`
		Draft   bool   `json:"draft"`
	}
	var list []rel
	for _, tag := range tags {
		list = append(list, rel{TagName: "v" + tag})
	}
	body, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/"+Repo+"/releases" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	s, err := newSource(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestResolveByLineAndChannel(t *testing.T) {
	M, G := version.LineMain, version.LineGueyp
	mixed := []string{"0.30.0", "0.31.0-dev.1", "0.31.0-dev.2", "0.31.0-exp.5", "0.32.0-gueyp.exp.1", "0.33.0-gueyp.1", "0.34.0-rc.1"}
	tests := []struct {
		name    string
		tags    []string
		line    string
		channel string
		want    string
	}{
		{"main stable", mixed, M, ChannelStable, "0.30.0"},
		{"main development", mixed, M, ChannelDevelopment, "0.31.0-dev.2"},
		{"main pre", mixed, M, ChannelPre, "0.31.0-dev.2"},
		{"main experimental", mixed, M, ChannelExperimental, "0.31.0-exp.5"},
		{"gueyp stable", mixed, G, ChannelStable, "0.33.0-gueyp.1"},
		{"gueyp development takes newer stable", mixed, G, ChannelDevelopment, "0.33.0-gueyp.1"},
		{"gueyp experimental takes newer stable", mixed, G, ChannelExperimental, "0.33.0-gueyp.1"},
		{"gueyp experimental newest", []string{"0.33.0-gueyp.1", "0.34.0-gueyp.exp.2", "0.34.0-gueyp.exp.1"}, G, ChannelExperimental, "0.34.0-gueyp.exp.2"},
		{"gueyp development newest", []string{"0.33.0-gueyp.1", "0.34.0-gueyp.dev.1"}, G, ChannelDevelopment, "0.34.0-gueyp.dev.1"},
		{"gueyp development ignores exp", []string{"0.33.0-gueyp.1", "0.34.0-gueyp.exp.1"}, G, ChannelDevelopment, "0.33.0-gueyp.1"},
		{"newer stable beats dev", []string{"0.31.0-dev.2", "0.32.0", "0.31.0-exp.1"}, M, ChannelDevelopment, "0.32.0"},
		{"newer stable beats exp", []string{"0.31.0-dev.2", "0.32.0", "0.31.0-exp.1"}, M, ChannelExperimental, "0.32.0"},
		{"dev numbers compare numerically", []string{"0.31.0-dev.9", "0.31.0-dev.10", "0.31.0-dev.2"}, M, ChannelDevelopment, "0.31.0-dev.10"},
		{"development ignores exp", []string{"0.30.0", "0.31.0-exp.9"}, M, ChannelDevelopment, "0.30.0"},
		{"experimental ignores dev", []string{"0.30.0", "0.31.0-dev.9"}, M, ChannelExperimental, "0.30.0"},
		{"main never picks gueyp", []string{"0.30.0", "0.40.0-gueyp.1", "0.41.0-gueyp.dev.1", "0.42.0-gueyp.exp.1"}, M, ChannelExperimental, "0.30.0"},
		{"gueyp never picks main", []string{"0.40.0", "0.41.0-dev.1", "0.42.0-exp.1", "0.30.0-gueyp.1"}, G, ChannelExperimental, "0.30.0-gueyp.1"},
		{"gueyp development takes stable over dev of same version", []string{"0.31.0-gueyp.dev.3", "0.31.0-gueyp.1"}, G, ChannelDevelopment, "0.31.0-gueyp.1"},
		{"gueyp experimental takes stable over exp of same version", []string{"0.31.0-gueyp.exp.3", "0.31.0-gueyp.1"}, G, ChannelExperimental, "0.31.0-gueyp.1"},
		{"legacy tags ignored", []string{"0.30.0", "0.31.0-alpha.1", "0.31.0-rc.1"}, M, ChannelDevelopment, "0.30.0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := listingServer(t, tc.tags)
			ver, repo, err := s.resolve(context.Background(), tc.line, tc.channel)
			if err != nil || ver != tc.want || repo != Repo {
				t.Fatalf("resolve = %q, %q, %v; want %q from %s", ver, repo, err, tc.want, Repo)
			}
		})
	}
}

func TestResolveErrors(t *testing.T) {
	ctx := context.Background()
	s := listingServer(t, []string{"0.31.0-dev.1", "0.32.0-rc.1"})
	if _, _, err := s.resolve(ctx, version.LineMain, ChannelStable); !errors.Is(err, errNoStable) {
		t.Errorf("main stable with only pre-releases: err = %v", err)
	}
	s = listingServer(t, []string{"0.30.0", "0.31.0-dev.1"})
	_, _, err := s.resolve(ctx, version.LineGueyp, ChannelDevelopment)
	if err == nil || !strings.Contains(err.Error(), "no development agi release for the gueyp line exists yet in "+Repo) {
		t.Errorf("gueyp development with only main tags: err = %v", err)
	}
	if _, _, err := s.resolve(ctx, version.LineGueyp, ChannelStable); err == nil || errors.Is(err, errNoStable) {
		t.Errorf("gueyp stable with no gueyp tags: err = %v", err)
	}
	if _, _, err := s.resolve(ctx, version.LineMain, "beta"); err == nil || !strings.Contains(err.Error(), "unknown channel") {
		t.Errorf("unknown channel: err = %v", err)
	}
	if _, _, err := s.resolve(ctx, "other", ChannelStable); err == nil || !strings.Contains(err.Error(), `unknown release line "other"`) {
		t.Errorf("unknown line: err = %v", err)
	}
}

func TestCompareRelease(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"0.31.0", "0.31.0-dev.2", 1},
		{"0.31.0-dev.2", "0.31.0", -1},
		{"0.31.0-dev.10", "0.31.0-dev.9", 1},
		{"0.31.0-dev.1", "0.31.0-dev.1", 0},
		{"0.32.0-dev.1", "0.31.0", 1},
		{"0.31.0-gueyp.1", "0.31.0-gueyp.dev.3", 1},
		{"0.31.0-gueyp.dev.3", "0.31.0-gueyp.1", -1},
		{"0.31.0-gueyp.1", "0.31.0-gueyp.exp.1", 1},
		{"0.32.0-gueyp.dev.1", "0.31.0-gueyp.1", 1},
		{"0.31.0-gueyp.dev.2", "0.31.0-gueyp.dev.10", -1},
		{"0.31.0-gueyp.2", "0.31.0-gueyp.1", 1},
		// Different lines and unclassified tags compare as plain semver.
		{"0.31.0", "0.31.0-gueyp.1", 1},
		{"0.31.0-rc.1", "0.31.0-beta.1", 1},
		// Unparseable is never newer.
		{"garbage", "0.31.0", 0},
		{"0.31.0", "garbage", 0},
	}
	for _, tc := range tests {
		if got := compareRelease(tc.a, tc.b); got != tc.want {
			t.Errorf("compareRelease(%q, %q) = %d; want %d", tc.a, tc.b, got, tc.want)
		}
	}
}
