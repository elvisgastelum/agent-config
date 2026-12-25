package verify

import (
	"errors"
	"slices"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/version"
)

// This file exists only on the gueyp branch. Unlike line_test.go it never
// sets the line: it checks the build the gueyp branch's code makes by default.

func TestGueypCodeTrustsOnlyGueypIdentity(t *testing.T) {
	if got := version.ReleaseLine(); got != version.LineGueyp {
		t.Fatalf("ReleaseLine() = %q, want %q", got, version.LineGueyp)
	}
	if got := Identities(); !slices.Equal(got, []string{IdentityGueyp}) {
		t.Fatalf("Identities() = %q, want only %q", got, IdentityGueyp)
	}
}

func TestGueypCodeRejectsMainSignedBundle(t *testing.T) {
	for _, id := range []string{IdentityStable, IdentityNext} {
		r := signedRelease(t, id)
		if _, err := VerifyChecksums(version.ReleaseLine(), r.checksums, r.bundle, r.opts); !errors.Is(err, ErrSignature) {
			t.Fatalf("%s: err = %v, want ErrSignature", id, err)
		}
		if err := VerifyRelease(version.ReleaseLine(), r.archivePath, r.asset, r.checksums, r.bundle, r.opts); !errors.Is(err, ErrSignature) {
			t.Fatalf("%s: VerifyRelease err = %v, want ErrSignature", id, err)
		}
		// Naming a main identity cannot widen a gueyp build's trust.
		o := r.opts
		o.Identities = []string{id}
		if _, err := VerifyChecksums(version.ReleaseLine(), r.checksums, r.bundle, o); !errors.Is(err, ErrIdentityNotAllowed) {
			t.Fatalf("%s requested: err = %v, want ErrIdentityNotAllowed", id, err)
		}
	}
	r := gueypSignedRelease(t)
	if err := VerifyRelease(version.ReleaseLine(), r.archivePath, r.asset, r.checksums, r.bundle, r.opts); err != nil {
		t.Fatalf("gueyp release: %v", err)
	}
}
