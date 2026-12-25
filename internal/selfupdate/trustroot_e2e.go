//go:build agi_test_trust_root

package selfupdate

import (
	"errors"

	"github.com/elvisgastelum/agent-config/internal/verify"
)

// envTestTrustRoot names the trusted_root.json of the staged test releases.
const envTestTrustRoot = "AGI_TEST_TRUSTED_ROOT"

// defaultTrust reads the root of the locally signed releases that TestStageSignedReleases writes,
// so that a real binary can update between them. The signature, the signer and the checksum are
// checked as in a release build. No release is built with this tag: TestReleasesUseThePublicTrustRoot
// (tools/release) keeps it out of the release files.
func (o Options) defaultTrust() (verify.Options, error) {
	path := o.env().Var(envTestTrustRoot)
	if path == "" {
		return verify.Options{}, errors.New("this test build of agi verifies downloads only against " + envTestTrustRoot + ", which is not set")
	}
	return verify.TestRootOptions(path)
}
