//go:build !agi_test_trust_root

package selfupdate

import "github.com/elvisgastelum/agent-config/internal/verify"

// defaultTrust is what a download is verified against when Options names no root: the public-good
// Sigstore. Only a build with the tag agi_test_trust_root, which no release has, uses another root
// (trustroot_e2e.go).
func (o Options) defaultTrust() (verify.Options, error) {
	tr, err := verify.PublicGoodTrustedRoot("")
	if err != nil {
		return verify.Options{}, err
	}
	return verify.Options{TrustedMaterial: tr}, nil
}
