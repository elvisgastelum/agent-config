//go:build agi_test_trust_root

package verify

import "github.com/sigstore/sigstore-go/pkg/root"

// TestRootOptions verifies against the trusted_root.json at path, for a test build of agi only: no
// release has the build tag of this file. The virtual Sigstore of the tests issues certificates
// without SCTs, so none is required; every other check stays.
func TestRootOptions(path string) (Options, error) {
	tr, err := root.NewTrustedRootFromPath(path)
	if err != nil {
		return Options{}, err
	}
	return Options{TrustedMaterial: tr, skipSCT: true}, nil
}
