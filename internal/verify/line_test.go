package verify

import (
	"errors"
	"slices"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/version"
)

// archivedIdentity signed the pre-releases made before the cutover, on the
// archived agent-config-binary repository. No release line trusts it.
const archivedIdentity = "https://github.com/elvisgastelum/agent-config-binary/.github/workflows/release.yml@refs/heads/main"

// setLine sets this build's release line for one test, as -ldflags does.
func setLine(t *testing.T, line string) {
	t.Helper()
	old := version.Line
	version.Line = line
	t.Cleanup(func() { version.Line = old })
}

func TestIdentitiesFor(t *testing.T) {
	for line, want := range map[string][]string{
		version.LineMain:  {IdentityStable, IdentityNext},
		version.LineGueyp: {IdentityGueyp},
		"":                nil,
		"next":            nil,
	} {
		if got := IdentitiesFor(line); !slices.Equal(got, want) {
			t.Errorf("IdentitiesFor(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestChannelIdentities(t *testing.T) {
	both := []string{IdentityStable, IdentityNext}
	gueyp := []string{IdentityGueyp}
	for _, tc := range []struct {
		line, channel string
		want          []string
	}{
		{version.LineMain, version.ChannelStable, []string{IdentityStable}},
		{version.LineMain, version.ChannelDevelopment, both},
		{version.LineMain, version.ChannelExperimental, both},
		{version.LineMain, "", nil},
		{version.LineMain, "pre", nil},
		{version.LineGueyp, version.ChannelStable, gueyp},
		{version.LineGueyp, version.ChannelDevelopment, gueyp},
		{version.LineGueyp, version.ChannelExperimental, gueyp},
		{"", version.ChannelStable, nil},
		{"next", version.ChannelDevelopment, nil},
	} {
		if got := ChannelIdentities(tc.line, tc.channel); !slices.Equal(got, tc.want) {
			t.Errorf("ChannelIdentities(%q, %q) = %q, want %q", tc.line, tc.channel, got, tc.want)
		}
	}
}

// TestIdentityStrings pins the identities as whole strings: every published
// release is signed with one of them, so they never change.
func TestIdentityStrings(t *testing.T) {
	for got, want := range map[string]string{
		IdentityStable: "https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/main",
		IdentityNext:   "https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/next",
		IdentityGueyp:  "https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/gueyp",
	} {
		if got != want {
			t.Errorf("identity = %q, want %q", got, want)
		}
	}
}

func TestIdentitiesFollowReleaseLine(t *testing.T) {
	for line, want := range map[string]string{
		version.LineMain:  version.LineMain,
		version.LineGueyp: version.LineGueyp,
		"":                version.LineMain,
		"unknown":         version.LineMain,
	} {
		setLine(t, line)
		if got := Identities(); !slices.Equal(got, IdentitiesFor(want)) {
			t.Errorf("line %q: Identities() = %q, want %q", line, got, IdentitiesFor(want))
		}
	}
}

// TestTargetLineMatrix verifies a release signed by each identity as a release
// of each target line, on a build of each line: only the target line's own
// identities verify, and the running line changes nothing. It holds the case of
// a main artifact verified while the running line is gueyp.
func TestTargetLineMatrix(t *testing.T) {
	identities := []struct {
		name, id string
		line     string // the one line that accepts it; empty means none
	}{
		{"main", IdentityStable, version.LineMain},
		{"next", IdentityNext, version.LineMain},
		{"gueyp", IdentityGueyp, version.LineGueyp},
		{"archived repo", archivedIdentity, ""},
		{"other branch", identityBase + "dev", ""},
		{"longer branch", IdentityStable + "tenance", ""},
	}
	for _, id := range identities {
		r := signedRelease(t, id.id)
		for _, running := range version.Lines() {
			for _, target := range version.Lines() {
				t.Run("running "+running+"/target "+target+"/signer "+id.name, func(t *testing.T) {
					setLine(t, running)
					c, err := VerifyChecksums(target, r.checksums, r.bundle, r.opts)
					relErr := VerifyRelease(target, r.archivePath, r.asset, r.checksums, r.bundle, r.opts)
					if id.line != target {
						if !errors.Is(err, ErrSignature) || !errors.Is(relErr, ErrSignature) {
							t.Fatalf("err = %v, VerifyRelease err = %v, want ErrSignature", err, relErr)
						}
						if c.Identity() != "" {
							t.Fatalf("identity = %q on error", c.Identity())
						}
						return
					}
					if err != nil || relErr != nil {
						t.Fatalf("VerifyChecksums: %v, VerifyRelease: %v", err, relErr)
					}
					if c.Identity() != id.id {
						t.Fatalf("identity = %q, want %q", c.Identity(), id.id)
					}
				})
			}
		}
	}
}

// TestIdentitiesCannotWidenTargetLine: Options.Identities narrows the target
// line's identities and never adds another line's, the running line's included.
func TestIdentitiesCannotWidenTargetLine(t *testing.T) {
	for _, tc := range []struct{ running, target, id string }{
		{version.LineMain, version.LineMain, IdentityGueyp},
		{version.LineGueyp, version.LineMain, IdentityGueyp},
		{version.LineGueyp, version.LineGueyp, IdentityStable},
		{version.LineMain, version.LineGueyp, IdentityStable},
		{version.LineMain, version.LineGueyp, IdentityNext},
	} {
		setLine(t, tc.running)
		r := signedRelease(t, tc.id)
		r.opts.Identities = []string{tc.id}
		if _, err := VerifyChecksums(tc.target, r.checksums, r.bundle, r.opts); !errors.Is(err, ErrIdentityNotAllowed) {
			t.Errorf("running %s, target %s, identity %s: err = %v, want ErrIdentityNotAllowed", tc.running, tc.target, tc.id, err)
		}
	}
}

// TestStableRefusesNextSigner: a main-line stable release narrowed to its
// channel's identities is refused when it was signed on next, from any build.
func TestStableRefusesNextSigner(t *testing.T) {
	r := signedRelease(t, IdentityNext)
	for _, running := range version.Lines() {
		setLine(t, running)
		o := r.opts
		o.Identities = ChannelIdentities(version.LineMain, version.ChannelStable)
		if _, err := VerifyChecksums(version.LineMain, r.checksums, r.bundle, o); !errors.Is(err, ErrSignature) {
			t.Errorf("stable on a %s build: err = %v, want ErrSignature", running, err)
		}
		o.Identities = ChannelIdentities(version.LineMain, version.ChannelDevelopment)
		if _, err := VerifyChecksums(version.LineMain, r.checksums, r.bundle, o); err != nil {
			t.Errorf("development on a %s build: %v", running, err)
		}
	}
}

// TestUnknownChannelTrustsNobody: the identities of an unknown channel, such as
// the empty one of an unclassified version, refuse instead of accepting all.
func TestUnknownChannelTrustsNobody(t *testing.T) {
	r := signedRelease(t, IdentityNext)
	for _, channel := range []string{"", "pre", "beta"} {
		r.opts.Identities = ChannelIdentities(version.LineMain, channel)
		if _, err := VerifyChecksums(version.LineMain, r.checksums, r.bundle, r.opts); !errors.Is(err, ErrIdentityNotAllowed) {
			t.Errorf("channel %q: err = %v, want ErrIdentityNotAllowed", channel, err)
		}
	}
}

func TestUnknownTargetLine(t *testing.T) {
	r := signedRelease(t, IdentityStable)
	for _, line := range []string{"", "next", "Main", "main ", "unknown"} {
		for _, ids := range [][]string{nil, {IdentityStable}} {
			o := r.opts
			o.Identities = ids
			if _, err := VerifyChecksums(line, r.checksums, r.bundle, o); !errors.Is(err, ErrUnknownLine) {
				t.Errorf("line %q, identities %q: err = %v, want ErrUnknownLine", line, ids, err)
			}
		}
		if err := VerifyRelease(line, r.archivePath, r.asset, r.checksums, r.bundle, r.opts); !errors.Is(err, ErrUnknownLine) {
			t.Errorf("VerifyRelease line %q: err = %v, want ErrUnknownLine", line, err)
		}
	}
}
