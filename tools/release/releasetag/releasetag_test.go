package releasetag_test

import (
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
