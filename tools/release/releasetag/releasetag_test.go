package releasetag_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/tools/release/releasetag"
)

const (
	main = "refs/heads/main"
	next = "refs/heads/next"
)

func TestResolveMain(t *testing.T) {
	for _, in := range []string{"v0.30.0", "v1.2.3", "v10.20.30"} {
		for _, attest := range []bool{false, true} {
			got, err := releasetag.Resolve(main, in, []string{"v9.9.9"}, attest)
			if err != nil || got != (releasetag.Result{Tag: in}) {
				t.Errorf("%s attest=%v: got %+v, %v", in, attest, got, err)
			}
		}
	}
	for _, in := range []string{
		"v0.30.0-alpha.1", "v0.31.0-dev.1", "v0.31.0-exp.1", "v1.0.0-gueyp.1",
		"v0.30.0+meta", "0.30.0", "v01.2.3", "v0.30", "v0.31.0-dev", "", " v0.30.0",
	} {
		_, err := releasetag.Resolve(main, in, nil, false)
		if want := "main releases only stable vX.Y.Z, got: " + in; err == nil || err.Error() != want {
			t.Errorf("%q: err = %v, want %q", in, err, want)
		}
	}
}

func TestResolveNext(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		existing []string
		attest   bool
		want     releasetag.Result
		err      string
	}{
		{name: "no tags", input: "v0.31.0-dev", want: releasetag.Result{Tag: "v0.31.0-dev.1", Create: true}},
		{name: "numeric not lexical", input: "v0.31.0-dev", existing: []string{"v0.31.0-dev.1", "v0.31.0-dev.2", "v0.31.0-dev.10"}, want: releasetag.Result{Tag: "v0.31.0-dev.11", Create: true}},
		{name: "exp independent", input: "v0.31.0-exp", existing: []string{"v0.31.0-dev.5", "v0.31.0-exp.2"}, want: releasetag.Result{Tag: "v0.31.0-exp.3", Create: true}},
		{name: "dev ignores exp", input: "v0.31.0-dev", existing: []string{"v0.31.0-exp.9"}, want: releasetag.Result{Tag: "v0.31.0-dev.1", Create: true}},
		{name: "other core ignored", input: "v0.31.0-dev", existing: []string{"v0.32.0-dev.5"}, want: releasetag.Result{Tag: "v0.31.0-dev.1", Create: true}},
		{name: "malformed ignored", input: "v0.31.0-dev", existing: []string{"v0.31.0-dev.07", "v0.31.0-dev.0", "v0.31.0-dev.1.2", "v0.31.0-dev"}, want: releasetag.Result{Tag: "v0.31.0-dev.1", Create: true}},
		{name: "explicit existing", input: "v0.31.0-dev.2", existing: []string{"v0.31.0-dev.2"}, want: releasetag.Result{Tag: "v0.31.0-dev.2"}},
		{name: "explicit missing", input: "v0.31.0-dev.3", existing: []string{"v0.31.0-dev.2"}, err: "v0.31.0-dev.3 does not exist; give vX.Y.Z-dev or vX.Y.Z-exp to number it automatically"},
		{name: "attest full without existing", input: "v0.31.0-exp.4", attest: true, want: releasetag.Result{Tag: "v0.31.0-exp.4"}},
		{name: "attest base", input: "v0.31.0-dev", attest: true, err: "attest_only needs a full tag such as vX.Y.Z-dev.N, got: v0.31.0-dev"},
	}
	for _, in := range []string{
		"v0.31.0", "v0.31.0-alpha.1", "v0.31.0-gueyp.1", "v0.31.0-dev.0", "v0.31.0-dev.01",
		"v0.31.0-dev.1.2", " v0.31.0-dev", "v0.31.0-dev ", "v0.31.0-dev.1+meta", "0.31.0-dev", "v01.31.0-dev", "",
	} {
		tests = append(tests, struct {
			name     string
			input    string
			existing []string
			attest   bool
			want     releasetag.Result
			err      string
		}{name: "refuse " + in, input: in, err: "next releases only vX.Y.Z-dev[.N] or vX.Y.Z-exp[.N], got: " + in})
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := releasetag.Resolve(next, tc.input, tc.existing, tc.attest)
			if tc.err != "" {
				if err == nil || err.Error() != tc.err {
					t.Fatalf("err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func TestResolveRefs(t *testing.T) {
	for _, ref := range []string{"refs/heads/gueyp", "refs/heads/feature", "refs/tags/v0.30.0", "refs/pull/1/merge", ""} {
		for _, attest := range []bool{false, true} {
			_, err := releasetag.Resolve(ref, "v0.30.0", nil, attest)
			if want := "release.yml runs only from main or next, got: " + ref; err == nil || err.Error() != want {
				t.Errorf("%q attest=%v: err = %v, want %q", ref, attest, err, want)
			}
		}
	}
}

func TestParseTagList(t *testing.T) {
	in := "\n" +
		"v0.31.0-dev.1\n" +
		"aaa\trefs/tags/v0.31.0-dev.1\n" +
		"bbb\trefs/tags/v0.31.0-dev.1^{}\n" +
		"ccc\trefs/tags/v0.30.0\n" +
		"\n"
	got := releasetag.ParseTagList(strings.NewReader(in))
	want := []string{"v0.31.0-dev.1", "v0.30.0"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := releasetag.ParseTagList(strings.NewReader("")); len(got) != 0 {
		t.Fatalf("empty input: got %v", got)
	}
}

func TestIdentity(t *testing.T) {
	got := releasetag.Identity("elvisgastelum/agent-config", next)
	want := "https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/next"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestParseTagRefs(t *testing.T) {
	in := "aaa\trefs/tags/v0.30.0\n" +
		"ttt\trefs/tags/v0.31.0-dev.1\n" +
		"ccc\trefs/tags/v0.31.0-dev.1^{}\n" +
		"bbb\trefs/tags/v0.31.0-dev.2\n\n"
	got := releasetag.ParseTagRefs(strings.NewReader(in))
	want := []releasetag.TagRef{
		{Name: "v0.30.0", Commit: "aaa"},
		{Name: "v0.31.0-dev.1", Commit: "ccc"},
		{Name: "v0.31.0-dev.2", Commit: "bbb"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// history is a linear history c1 <- c2 <- c3 <- c4: each commit is an
// ancestor of every later one and of itself.
func history(a, b string) (bool, error) {
	order := map[string]int{"c1": 1, "c2": 2, "c3": 3, "c4": 4}
	ia, oka := order[a]
	ib, okb := order[b]
	if !oka || !okb {
		return false, fmt.Errorf("unknown commit %s or %s", a, b)
	}
	return ia <= ib, nil
}

func TestStale(t *testing.T) {
	refs := []releasetag.TagRef{
		{Name: "v0.30.0", Commit: "c4"},
		{Name: "v0.31.0-dev.1", Commit: "c1"},
		{Name: "v0.31.0-dev.2", Commit: "c3"},
		{Name: "v0.31.0-exp.1", Commit: "c4"},
	}
	tests := []struct {
		name, sha  string
		stale      bool
		wantLatest string
	}{
		// dev.2 already holds a newer commit, so a dispatch on an older
		// commit must not publish dev.3.
		{"older commit", "c2", true, "v0.31.0-dev.2"},
		{"same commit", "c3", true, "v0.31.0-dev.2"},
		{"newer commit", "c4", false, "v0.31.0-dev.2"},
	}
	for _, tt := range tests {
		latest, stale, err := releasetag.Stale("v0.31.0-dev.3", tt.sha, refs, history)
		if err != nil || stale != tt.stale || latest.Name != tt.wantLatest {
			t.Errorf("%s: got %+v stale=%v err=%v, want stale=%v latest %s", tt.name, latest, stale, err, tt.stale, tt.wantLatest)
		}
	}

	// The exp line is its own: c4 is in exp.1 only.
	latest, stale, err := releasetag.Stale("v0.31.0-exp.2", "c4", refs, history)
	if err != nil || !stale || latest.Name != "v0.31.0-exp.1" {
		t.Errorf("exp line: got %+v stale=%v err=%v, want stale in v0.31.0-exp.1", latest, stale, err)
	}
	// The line spans versions: a new version on a commit dev.2 holds is stale.
	latest, stale, err = releasetag.Stale("v0.32.0-dev.1", "c3", refs, history)
	if err != nil || !stale || latest.Name != "v0.31.0-dev.2" {
		t.Errorf("new version: got %+v stale=%v err=%v, want stale in v0.31.0-dev.2", latest, stale, err)
	}
}

func TestStaleLine(t *testing.T) {
	never := func(a, b string) (bool, error) {
		t.Fatalf("isAncestor(%s, %s) called with no tag on the line", a, b)
		return false, nil
	}
	// Only stable and other-channel tags: nothing on the line, never stale.
	refs := []releasetag.TagRef{{Name: "v0.30.0", Commit: "c4"}, {Name: "v0.30.0-exp.1", Commit: "c4"}}
	if _, stale, err := releasetag.Stale("v0.30.0-dev.1", "c1", refs, never); stale || err != nil {
		t.Errorf("no tag on the dev line: stale=%v err=%v", stale, err)
	}
	refs = []releasetag.TagRef{{Name: "v0.30.0", Commit: "c4"}, {Name: "v0.30.0-dev.1", Commit: "c4"}}
	if _, stale, err := releasetag.Stale("v0.30.0-exp.1", "c1", refs, never); stale || err != nil {
		t.Errorf("no tag on the exp line: stale=%v err=%v", stale, err)
	}
	if _, stale, err := releasetag.Stale("v0.30.0-dev.1", "c1", nil, never); stale || err != nil {
		t.Errorf("no tags: stale=%v err=%v", stale, err)
	}

	// The latest tag on the line is the highest version, not the last listed
	// or the highest N.
	refs = []releasetag.TagRef{
		{Name: "v0.31.0-dev.1", Commit: "c3"},
		{Name: "v0.30.0-dev.9", Commit: "c1"},
		{Name: "v0.30.10-dev.1", Commit: "c2"},
	}
	latest, stale, err := releasetag.Stale("v0.31.0-dev.2", "c2", refs, history)
	if err != nil || !stale || latest.Name != "v0.31.0-dev.1" {
		t.Errorf("highest version: got %+v stale=%v err=%v", latest, stale, err)
	}
	latest, stale, err = releasetag.Stale("v0.31.0-dev.2", "c4", refs, history)
	if err != nil || stale || latest.Name != "v0.31.0-dev.1" {
		t.Errorf("newer commit: got %+v stale=%v err=%v, want not stale, latest v0.31.0-dev.1", latest, stale, err)
	}

	// An ancestry check that fails is an error, never a publish.
	if _, stale, err := releasetag.Stale("v0.31.0-dev.2", "c9", refs, history); err == nil || stale {
		t.Errorf("unknown commit: stale=%v err=%v, want an error", stale, err)
	}
	// So is a tag on the line with no commit.
	if _, _, err := releasetag.Stale("v0.31.0-dev.2", "c4", []releasetag.TagRef{{Name: "v0.31.0-dev.1"}}, history); err == nil {
		t.Errorf("tag without a commit: want an error")
	}
	for _, tag := range []string{"not-a-tag", "v0.31.0"} {
		if _, _, err := releasetag.Stale(tag, "c4", refs, history); err == nil {
			t.Errorf("%s: want an error, it has no dev or exp line", tag)
		}
	}
}

// TestStaleAnyTag covers a line already numbered out of order: dev.3 holds
// an older commit than dev.2. A commit dev.2 already contains is still
// stale, and the tag that contains it is the one reported.
func TestStaleAnyTag(t *testing.T) {
	refs := []releasetag.TagRef{
		{Name: "v0.31.0-dev.1", Commit: "c1"},
		{Name: "v0.31.0-dev.2", Commit: "c3"},
		{Name: "v0.31.0-dev.3", Commit: "c2"},
	}
	latest, stale, err := releasetag.Stale("v0.31.0-dev.4", "c3", refs, history)
	if err != nil || !stale || latest.Name != "v0.31.0-dev.2" {
		t.Errorf("got %+v stale=%v err=%v, want stale in v0.31.0-dev.2", latest, stale, err)
	}
	latest, stale, err = releasetag.Stale("v0.31.0-dev.4", "c4", refs, history)
	if err != nil || stale || latest.Name != "v0.31.0-dev.3" {
		t.Errorf("newer commit: got %+v stale=%v err=%v, want not stale, latest v0.31.0-dev.3", latest, stale, err)
	}
}
