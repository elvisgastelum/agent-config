package verify

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/root"

	"github.com/elvisgastelum/agent-config/internal/version"
)

const publishedDir = "../../testdata/verify/published"

// TestPublishedRelease verifies a real published release against the real
// Sigstore public-good trusted root, with SCTs required. It is the retire-gate
// check (RIG-76). See testdata/verify/published/README.md.
func TestPublishedRelease(t *testing.T) {
	checksumsPath := filepath.Join(publishedDir, ChecksumsAsset)
	checksums, err := os.ReadFile(checksumsPath)
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("no published release snapshot in testdata/verify/published (no release is published yet); see its README.md")
	}
	if err != nil {
		t.Fatal(err)
	}
	bundleJSON, err := os.ReadFile(filepath.Join(publishedDir, BundleAsset))
	if err != nil {
		t.Fatal(err)
	}
	tr, err := root.NewTrustedRootFromPath(filepath.Join(publishedDir, "trusted_root.json"))
	if err != nil {
		t.Fatalf("trusted root: %v", err)
	}
	o := Options{TrustedMaterial: tr}

	c, err := VerifyChecksums(version.LineMain, checksums, bundleJSON, o)
	if err != nil {
		t.Fatalf("VerifyChecksums: %v", err)
	}
	if c.Identity() != IdentityStable {
		t.Errorf("identity = %q, want %q", c.Identity(), IdentityStable)
	}

	if _, err := VerifyChecksums(version.LineMain, checksums, bundleJSON, Options{TrustedMaterial: tr, Identities: []string{IdentityNext}}); !errors.Is(err, ErrSignature) {
		t.Errorf("next-only: err = %v, want ErrSignature", err)
	}
	if _, err := VerifyChecksums(version.LineGueyp, checksums, bundleJSON, o); !errors.Is(err, ErrSignature) {
		t.Errorf("gueyp target: err = %v, want ErrSignature", err)
	}
	if _, err := VerifyChecksums(version.LineMain, flipByte(checksums), bundleJSON, o); !errors.Is(err, ErrSignature) {
		t.Errorf("tampered checksums: err = %v, want ErrSignature", err)
	}

	archives, err := filepath.Glob(filepath.Join(publishedDir, "agent-config_*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) == 0 {
		t.Fatalf("no agent-config_* archive in %s", publishedDir)
	}
	for _, p := range archives {
		name := filepath.Base(p)
		if strings.HasSuffix(name, ".md") {
			continue
		}
		t.Run(name, func(t *testing.T) {
			if err := c.VerifyFile(name, p); err != nil {
				t.Fatalf("VerifyFile: %v", err)
			}
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			tampered := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(tampered, flipByte(data), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := c.VerifyFile(name, tampered); !errors.Is(err, ErrChecksumMismatch) {
				t.Fatalf("tampered: err = %v, want ErrChecksumMismatch", err)
			}
		})
	}
}
