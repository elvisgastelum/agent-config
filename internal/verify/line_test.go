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

// TestDefaultBuildTrustsOnlyMainIdentities never sets the line: it checks the
// build this code makes by default.
func TestDefaultBuildTrustsOnlyMainIdentities(t *testing.T) {
	if got := version.ReleaseLine(); got != version.LineMain {
		t.Fatalf("ReleaseLine() = %q, want %q", got, version.LineMain)
	}
	if got, want := Identities(), []string{IdentityStable, IdentityNext}; !slices.Equal(got, want) {
		t.Fatalf("Identities() = %q, want %q", got, want)
	}
	r := gueypSignedRelease(t)
	if err := VerifyRelease(r.archivePath, r.asset, r.checksums, r.bundle, r.opts); !errors.Is(err, ErrSignature) {
		t.Fatalf("gueyp release: err = %v, want ErrSignature", err)
	}
	main := signedRelease(t, IdentityStable)
	if err := VerifyRelease(main.archivePath, main.asset, main.checksums, main.bundle, main.opts); err != nil {
		t.Fatalf("main release: %v", err)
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

// TestLineIdentityMatrix verifies a release signed by each identity on a
// build of each line: only the build line's own identities verify.
func TestLineIdentityMatrix(t *testing.T) {
	identities := []struct{ name, id string }{
		{"main", IdentityStable},
		{"next", IdentityNext},
		{"gueyp", IdentityGueyp},
		{"archived repo", archivedIdentity},
		{"other branch", "https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/dev"},
	}
	accepted := map[string][]string{
		version.LineMain:  {"main", "next"},
		version.LineGueyp: {"gueyp"},
		"":                {"main", "next"}, // an unstamped build is main
	}
	for line, ok := range accepted {
		for _, id := range identities {
			t.Run(line+"/"+id.name, func(t *testing.T) {
				setLine(t, line)
				r := signedRelease(t, id.id)
				c, err := VerifyChecksums(r.checksums, r.bundle, r.opts)
				if !slices.Contains(ok, id.name) {
					if !errors.Is(err, ErrSignature) {
						t.Fatalf("err = %v, want ErrSignature", err)
					}
					if c.Identity() != "" {
						t.Fatalf("identity = %q on error", c.Identity())
					}
					if err := VerifyRelease(r.archivePath, r.asset, r.checksums, r.bundle, r.opts); !errors.Is(err, ErrSignature) {
						t.Fatalf("VerifyRelease: err = %v, want ErrSignature", err)
					}
					return
				}
				if err != nil {
					t.Fatalf("VerifyChecksums: %v", err)
				}
				if c.Identity() != id.id {
					t.Fatalf("identity = %q, want %q", c.Identity(), id.id)
				}
				if err := VerifyRelease(r.archivePath, r.asset, r.checksums, r.bundle, r.opts); err != nil {
					t.Fatalf("VerifyRelease: %v", err)
				}
			})
		}
	}
}

func TestMainBuildRejectsGueypRelease(t *testing.T) {
	setLine(t, version.LineMain)
	r := gueypSignedRelease(t)
	if _, err := VerifyChecksums(r.checksums, r.bundle, r.opts); !errors.Is(err, ErrSignature) {
		t.Fatalf("err = %v, want ErrSignature", err)
	}
	// Naming the gueyp identity cannot widen a main build's trust.
	o := r.opts
	o.Identities = []string{IdentityGueyp}
	if _, err := VerifyChecksums(r.checksums, r.bundle, o); !errors.Is(err, ErrIdentityNotAllowed) {
		t.Fatalf("gueyp identity requested: err = %v, want ErrIdentityNotAllowed", err)
	}
	main := signedRelease(t, IdentityStable)
	if err := VerifyRelease(main.archivePath, main.asset, main.checksums, main.bundle, main.opts); err != nil {
		t.Fatalf("main release: %v", err)
	}
}

func TestGueypBuildRejectsMainRelease(t *testing.T) {
	setLine(t, version.LineGueyp)
	for _, id := range []string{IdentityStable, IdentityNext} {
		r := signedRelease(t, id)
		if _, err := VerifyChecksums(r.checksums, r.bundle, r.opts); !errors.Is(err, ErrSignature) {
			t.Fatalf("%s: err = %v, want ErrSignature", id, err)
		}
	}
	r := gueypSignedRelease(t)
	if err := VerifyRelease(r.archivePath, r.asset, r.checksums, r.bundle, r.opts); err != nil {
		t.Fatalf("gueyp release: %v", err)
	}
}
