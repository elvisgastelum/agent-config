// Package verify checks a downloaded release archive before anything runs or
// installs it.
//
// Verification has two steps, in this order:
//
//  1. VerifyChecksums checks the Sigstore bundle checksums.txt.sigstore.json
//     (cosign keyless sign-blob of checksums.txt) against a trusted root: the
//     Fulcio certificate chain, its signed certificate timestamp, the
//     transparency log entry and its timestamp, the signature over the exact
//     checksums.txt bytes, and the certificate identity and OIDC issuer. Only
//     on success does it parse checksums.txt and return VerifiedChecksums.
//  2. VerifiedChecksums.VerifyFile (or Verify) streams the archive through
//     SHA-256 and compares it with the entry for the archive's exact asset
//     name.
//
// VerifiedChecksums can only come from VerifyChecksums, so an archive is never
// checked against an unsigned checksums file. Every failure is an error that
// matches one of the Err* sentinels with errors.Is; callers must treat any
// error as "unverified" and never run or install the archive. The constants
// below are the contract documented in docs/verify.md, and a test keeps the
// two in sync.
//
// The caller names the target release line, and only that line's identities
// are trusted: a gueyp-line release never verifies as a main-line one, nor the
// reverse, whatever line the running build is of. An update that stays in its
// line passes version.ReleaseLine(); only an explicit switch passes another
// line. An unknown line is ErrUnknownLine, never the main line.
package verify

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	protobundle "github.com/sigstore/protobuf-specs/gen/pb-go/bundle/v1"
	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	sgverify "github.com/sigstore/sigstore-go/pkg/verify"

	"github.com/elvisgastelum/agent-config/internal/version"
)

// Release asset names and certificate identities. They mirror the "Stable
// constants" table in docs/verify.md; changing any of them is a breaking
// change for every release already published.
const (
	// ChecksumsAsset is the release asset listing the SHA-256 of every archive.
	ChecksumsAsset = "checksums.txt"
	// BundleAsset is the Sigstore bundle signing ChecksumsAsset.
	BundleAsset = "checksums.txt.sigstore.json"
	// Issuer is the OIDC issuer of the signing certificate: GitHub Actions.
	Issuer = "https://token.actions.githubusercontent.com"
	// identityBase is the certificate identity of agent-config's release
	// workflow up to the name of the branch it ran on.
	identityBase = "https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/"
	// IdentityStable is the certificate identity of the main line's stable
	// releases, signed by the release workflow on branch main.
	IdentityStable = identityBase + version.BranchMain
	// IdentityNext is the certificate identity of the main line's
	// development and experimental releases, signed by the release workflow
	// on branch next.
	IdentityNext = identityBase + version.BranchNext
	// IdentityGueyp is the certificate identity of the gueyp line's releases,
	// signed by the release workflow on branch gueyp.
	IdentityGueyp = identityBase + version.BranchGueyp
)

// IdentitiesFor returns the certificate identities a release of line may be
// signed with on any channel, from the lines table of internal/version, and
// none for an unknown line. Each is matched exactly, never as a pattern.
func IdentitiesFor(line string) []string {
	return branchIdentities(version.SignerBranches(line))
}

// ChannelIdentities narrows IdentitiesFor(line) to the identities that may sign
// a release of channel: a stable release of the main line only IdentityStable.
// When the line or the channel is unknown it returns an empty, never nil, list:
// Options.Identities refuses an empty list but reads nil as every identity.
func ChannelIdentities(line, channel string) []string {
	return branchIdentities(version.ChannelSignerBranches(line, channel))
}

func branchIdentities(branches []string) []string {
	ids := make([]string, 0, len(branches))
	for _, b := range branches {
		ids = append(ids, identityBase+b)
	}
	return ids
}

// Identities returns the identities of this build's own release line,
// IdentitiesFor(version.ReleaseLine()).
func Identities() []string {
	return IdentitiesFor(version.ReleaseLine())
}

// Errors returned by this package. Every error matches exactly one of them
// with errors.Is, and every error means the release is unverified.
var (
	// ErrNoTrustedRoot: Options.TrustedMaterial is nil.
	ErrNoTrustedRoot = errors.New("verify: no trusted root")
	// ErrUnknownLine: the target line is not a known release line.
	ErrUnknownLine = errors.New("verify: unknown release line")
	// ErrIdentityNotAllowed: Options.Identities names an identity outside
	// the target line's IdentitiesFor, or is a non-nil empty list.
	ErrIdentityNotAllowed = errors.New("verify: identity not allowed")
	// ErrMissingBundle: the Sigstore bundle is empty.
	ErrMissingBundle = errors.New("verify: missing signature bundle")
	// ErrInvalidBundle: the bundle does not parse as a Sigstore bundle
	// holding a message signature with a certificate.
	ErrInvalidBundle = errors.New("verify: invalid signature bundle")
	// ErrSignature: the bundle does not verify against the trusted root or
	// the checksums bytes, or its certificate identity or issuer is not
	// accepted.
	ErrSignature = errors.New("verify: signature verification failed")
	// ErrMalformedChecksums: the signed checksums file is not a list of
	// "<sha256 hex>  <name>" lines.
	ErrMalformedChecksums = errors.New("verify: malformed checksums file")
	// ErrDuplicateEntry: the checksums file lists a name more than once.
	ErrDuplicateEntry = errors.New("verify: duplicate checksums entry")
	// ErrMissingEntry: the checksums file has no entry for the asset name.
	ErrMissingEntry = errors.New("verify: no checksums entry for asset")
	// ErrChecksumMismatch: the archive's SHA-256 differs from its entry.
	ErrChecksumMismatch = errors.New("verify: checksum mismatch")
	// ErrRead: the archive could not be opened or read.
	ErrRead = errors.New("verify: cannot read archive")
)

// Options configures VerifyChecksums.
type Options struct {
	// TrustedMaterial is the Sigstore trust root (Fulcio CAs, Rekor logs,
	// CT logs, timestamp authorities). Required; use PublicGoodTrustedRoot
	// for releases signed by the Sigstore public-good instance.
	TrustedMaterial root.TrustedMaterial
	// Identities restricts the accepted certificate identities to a subset of
	// the target line's IdentitiesFor, such as ChannelIdentities. Nil accepts
	// all of them. Any other value is ErrIdentityNotAllowed.
	Identities []string

	// skipSCT drops the signed certificate timestamp requirement. Tests only:
	// sigstore-go's virtual Sigstore issues certificates without SCTs.
	skipSCT bool
}

// PublicGoodTrustedRoot returns the Sigstore public-good trusted root,
// updated through TUF from the root embedded in sigstore-go. cacheDir holds
// the TUF cache; empty means sigstore-go's default (~/.sigstore/root). It
// needs network access unless the cache is fresh.
func PublicGoodTrustedRoot(cacheDir string) (*root.TrustedRoot, error) {
	opts := tuf.DefaultOptions()
	if cacheDir != "" {
		opts = opts.WithCachePath(cacheDir)
	}
	tr, err := root.FetchTrustedRootWithOptions(opts)
	if err != nil {
		return nil, fmt.Errorf("%w: fetch Sigstore public-good trusted root: %v", ErrNoTrustedRoot, err)
	}
	return tr, nil
}

// VerifiedChecksums is a checksums file whose Sigstore signature verified.
// Its zero value has no entries, so every lookup fails.
type VerifiedChecksums struct {
	identity string
	entries  map[string][sha256.Size]byte
}

// Identity is the certificate identity that signed the checksums file.
func (c VerifiedChecksums) Identity() string { return c.identity }

// VerifyChecksums verifies bundleJSON (the checksums.txt.sigstore.json asset)
// as a signature over checksums (the checksums.txt asset) of a release of
// line, then parses the checksums. It returns an error unless the bundle
// verifies against opts.TrustedMaterial with Issuer and one of the accepted
// identities of line, and the checksums file is well-formed with no duplicate
// names.
func VerifyChecksums(line string, checksums, bundleJSON []byte, opts Options) (VerifiedChecksums, error) {
	if opts.TrustedMaterial == nil {
		return VerifiedChecksums{}, ErrNoTrustedRoot
	}
	identities, err := acceptedIdentities(line, opts.Identities)
	if err != nil {
		return VerifiedChecksums{}, err
	}
	if len(bytes.TrimSpace(bundleJSON)) == 0 {
		return VerifiedChecksums{}, ErrMissingBundle
	}

	var b bundle.Bundle
	if err := b.UnmarshalJSON(bundleJSON); err != nil {
		return VerifiedChecksums{}, fmt.Errorf("%w: %v", ErrInvalidBundle, err)
	}
	// cosign sign-blob signs the blob itself: a message signature by a
	// Fulcio certificate. Refuse DSSE envelopes and public-key bundles.
	if _, ok := b.Content.(*protobundle.Bundle_MessageSignature); !ok {
		return VerifiedChecksums{}, fmt.Errorf("%w: want a message signature", ErrInvalidBundle)
	}
	vc, err := b.VerificationContent()
	if err != nil {
		return VerifiedChecksums{}, fmt.Errorf("%w: %v", ErrInvalidBundle, err)
	}
	if vc.Certificate() == nil {
		return VerifiedChecksums{}, fmt.Errorf("%w: no signing certificate", ErrInvalidBundle)
	}

	verifierOpts := []sgverify.VerifierOption{
		sgverify.WithTransparencyLog(1),
		sgverify.WithObserverTimestamps(1),
	}
	if !opts.skipSCT {
		verifierOpts = append(verifierOpts, sgverify.WithSignedCertificateTimestamps(1))
	}
	v, err := sgverify.NewVerifier(opts.TrustedMaterial, verifierOpts...)
	if err != nil {
		return VerifiedChecksums{}, fmt.Errorf("%w: %v", ErrSignature, err)
	}

	policyOpts := make([]sgverify.PolicyOption, 0, len(identities))
	for _, id := range identities {
		ci, err := sgverify.NewShortCertificateIdentity(Issuer, "", id, "")
		if err != nil {
			return VerifiedChecksums{}, fmt.Errorf("%w: %v", ErrSignature, err)
		}
		policyOpts = append(policyOpts, sgverify.WithCertificateIdentity(ci))
	}
	res, err := v.Verify(&b, sgverify.NewPolicy(sgverify.WithArtifact(bytes.NewReader(checksums)), policyOpts...))
	if err != nil {
		return VerifiedChecksums{}, fmt.Errorf("%w: %v", ErrSignature, err)
	}
	// Defense in depth: sigstore-go already matched identity and issuer.
	if res == nil || res.Signature == nil || res.Signature.Certificate == nil {
		return VerifiedChecksums{}, fmt.Errorf("%w: no verified certificate", ErrSignature)
	}
	signer := res.Signature.Certificate.SubjectAlternativeName
	if !slices.Contains(identities, signer) || res.Signature.Certificate.Issuer != Issuer {
		return VerifiedChecksums{}, fmt.Errorf("%w: signed by %q from %q", ErrSignature, signer, res.Signature.Certificate.Issuer)
	}

	entries, err := parseChecksums(checksums)
	if err != nil {
		return VerifiedChecksums{}, err
	}
	return VerifiedChecksums{identity: signer, entries: entries}, nil
}

// acceptedIdentities is the set of identities of line to accept: requested when
// it is a subset of them, all of them when requested is nil.
func acceptedIdentities(line string, requested []string) ([]string, error) {
	all := IdentitiesFor(line)
	if len(all) == 0 {
		return nil, fmt.Errorf("%w: %q", ErrUnknownLine, line)
	}
	if requested == nil {
		return all, nil
	}
	if len(requested) == 0 {
		return nil, fmt.Errorf("%w: empty identity list", ErrIdentityNotAllowed)
	}
	for _, id := range requested {
		if !slices.Contains(all, id) {
			return nil, fmt.Errorf("%w: %q", ErrIdentityNotAllowed, id)
		}
	}
	return slices.Clone(requested), nil
}

// parseChecksums parses sha256sum output as GoReleaser writes it: one
// "<64 lowercase hex>  <name>" line per file ("<hex> *<name>" is accepted
// too), LF line endings, an optional final newline, and no blank lines.
func parseChecksums(data []byte) (map[string][sha256.Size]byte, error) {
	text := string(data)
	if text == "" {
		return nil, fmt.Errorf("%w: empty", ErrMalformedChecksums)
	}
	text = strings.TrimSuffix(text, "\n")
	entries := make(map[string][sha256.Size]byte)
	for i, line := range strings.Split(text, "\n") {
		n := i + 1
		if len(line) < 2*sha256.Size+3 {
			return nil, fmt.Errorf("%w: line %d too short", ErrMalformedChecksums, n)
		}
		hexSum, sep, name := line[:2*sha256.Size], line[2*sha256.Size:2*sha256.Size+2], line[2*sha256.Size+2:]
		if sep != "  " && sep != " *" {
			return nil, fmt.Errorf("%w: line %d: want two spaces after the hash", ErrMalformedChecksums, n)
		}
		if strings.ToLower(hexSum) != hexSum {
			return nil, fmt.Errorf("%w: line %d: hash is not lowercase hex", ErrMalformedChecksums, n)
		}
		var sum [sha256.Size]byte
		if _, err := hex.Decode(sum[:], []byte(hexSum)); err != nil {
			return nil, fmt.Errorf("%w: line %d: hash is not hex", ErrMalformedChecksums, n)
		}
		if strings.TrimSpace(name) != name || strings.ContainsAny(name, "/\\\r\x00") {
			return nil, fmt.Errorf("%w: line %d: invalid file name %q", ErrMalformedChecksums, n, name)
		}
		if _, dup := entries[name]; dup {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateEntry, name)
		}
		entries[name] = sum
	}
	return entries, nil
}

// Verify reads r to the end through SHA-256 and checks the digest against the
// entry for assetName, the archive's exact release asset name (for example
// agent-config_0.30.0_linux_amd64.tar.gz). It never buffers the whole archive.
func (c VerifiedChecksums) Verify(assetName string, r io.Reader) error {
	want, ok := c.entries[assetName]
	if !ok {
		return fmt.Errorf("%w: %q", ErrMissingEntry, assetName)
	}
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return fmt.Errorf("%w: %v", ErrRead, err)
	}
	var got [sha256.Size]byte
	copy(got[:], h.Sum(nil))
	if got != want {
		return fmt.Errorf("%w: %s: got %x, want %x", ErrChecksumMismatch, assetName, got, want)
	}
	return nil
}

// VerifyFile is Verify on the file at path, checked under assetName. The
// caller must install from a location nobody else can write to (or from the
// same open file), so the file cannot be swapped after the check.
func (c VerifiedChecksums) VerifyFile(assetName, path string) error {
	if _, ok := c.entries[assetName]; !ok {
		return fmt.Errorf("%w: %q", ErrMissingEntry, assetName)
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrRead, err)
	}
	defer f.Close()
	return c.Verify(assetName, f)
}

// VerifyRelease runs both steps: it verifies checksums against bundleJSON as
// a release of line, then the archive at archivePath against the entry for assetName.
func VerifyRelease(line, archivePath, assetName string, checksums, bundleJSON []byte, opts Options) error {
	c, err := VerifyChecksums(line, checksums, bundleJSON, opts)
	if err != nil {
		return err
	}
	return c.VerifyFile(assetName, archivePath)
}
