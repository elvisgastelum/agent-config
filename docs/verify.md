# Verify a release

`checksums.txt` detects a corrupted download. It cannot detect tampering,
because whoever replaces an archive can replace the checksum too. Two more
proofs cover that: a Sigstore signature on `checksums.txt` and a GitHub build
provenance attestation for every archive. Both are keyless: no signing key and
no secret exists anywhere. Signing uses the GitHub OIDC token of the workflow
run. See [release.md](release.md) for the release flow.

## Stable constants

These names are a contract. `internal/verify` (RIG-52) and `install.sh`
(RIG-56) rely on them, so changing any of them is a breaking change.

| Constant | Value |
| --- | --- |
| Checksums signature bundle asset | `checksums.txt.sigstore.json`: cosign keyless `sign-blob` of `checksums.txt`, Sigstore bundle format |
| Attestation bundle asset | `attestation.sigstore.json`: SLSA build provenance, one attestation whose subjects are every archive in `checksums.txt`; also stored in GitHub's attestation store |
| OIDC issuer | `https://token.actions.githubusercontent.com` |
| Certificate identity, main line: stable releases, from branch `main` | `https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/main` |
| Certificate identity, main line: development and experimental releases (`-dev.N`, `-exp.N`), from branch `next` | `https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/next` |
| Certificate identity, gueyp line: every release, from branch `gueyp` | `https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/gueyp` |

For a release attested after publication (v0.30.0), the attestation comes from an attest-only run (`attest_only`) of the same workflow ([Attesting a published release](release.md#attesting-a-published-release)), and it records that run.

Accept only the identity for the kind of release you verify, by exact match,
with that issuer (`install.sh` and `install.ps1` pass an anchored regular
expression that matches nothing else):

- A stable main-line release (`X.Y.Z`) is accepted only from `release.yml` on
  `refs/heads/main`.
- The `refs/heads/next` identity is valid only for `-dev.N` and `-exp.N`
  pre-releases of the main line. A stable release signed on `next` is refused.
- A gueyp-line release is accepted only from `refs/heads/gueyp`, and only when
  the caller asks for the gueyp line: a gueyp-line build updating itself, or the
  installers of the `gueyp` branch.

In Go the caller names the target line, and the download is checked against
that line's identities whatever line the running build is of. No line accepts
another line's identity, and an unknown line is an error, never the main line.

A build reports the main line unless it is stamped `gueyp` (`version.Line`, see
`internal/version`), so every build of `main` and `next` is a main-line build.
On the `gueyp` branch, `internal/version/line_gueyp.go` sets the line to `gueyp`
whatever is stamped, so every build of its code is a gueyp-line build and, on a
plain update, accepts only the `gueyp` identity.
`agi self-update` passes the build's own line, so updates stay in it on every
channel. `agi self-update --line <line>` passes the line it switches to: the
running build's own signers are then not accepted. A build made by
`agi self-update --branch` has no signature and is recorded as `unsigned`; going
back to a release is verified as above ([install.md](install.md#branch-builds)).

Pre-releases made before the cutover (`0.30.0-alpha.N`, `0.30.0-beta.N`) were
signed by the archived `elvisgastelum/agent-config-binary` repository's
`release.yml`. `internal/verify` (and so `agi self-update`) trusts that
identity on no line, so those bundles no longer verify there, and
`agi self-update` no longer lists or installs releases of the archived
repository. `install.sh` and `install.ps1` do the same: they list only
`elvisgastelum/agent-config` and accept only the identities of their own line (`gueyp`
for the scripts of the `gueyp` branch), which they pass to cosign and `gh` as an anchored regular expression. To check one by hand, download it from
`elvisgastelum/agent-config-binary` and give cosign that repository's identity,
`https://github.com/elvisgastelum/agent-config-binary/.github/workflows/release.yml@refs/heads/main`.

## Why the identity ends in @refs/heads/<branch>

The workflow runs by hand from `main` and `next` (`workflow_dispatch`, a deliberate choice)
and on every push to `gueyp`. The
certificate identity is the workflow file at the ref the workflow ran from ("Use workflow from", or
`gh workflow run --ref`). It is not the tag the workflow checks out and
releases. Each release branch signs with its own identity: `main` for the main
line's stable releases, `next` for its development and experimental releases,
and `gueyp` for the gueyp line, whose releases come from that branch's own copy
of `release.yml`. On `main` and `next` the workflow releases stable tags from
`main` and `-dev.N`/`-exp.N` tags from `next`, so a development or experimental
release carries the `next` identity.

The certificate therefore binds a release to this repository's `release.yml`
on one branch. Its commit extension is the head of that branch at dispatch
time, which is not necessarily the tagged commit.

## If tag triggers are re-enabled

The identity becomes
`https://github.com/<owner>/<repo>/.github/workflows/release.yml@refs/tags/v<version>`,
one per tag. Then:

- Verifiers must switch to that exact per-version identity, built from the
  version being verified.
- This file, `internal/verify` and `install.sh` change in the same PR.
- Releases signed before the switch keep their branch identity, so verifiers
  must keep accepting it for older versions.

## Verify a release

Releases live on `elvisgastelum/agent-config`. The example verifies a main-line
stable release; for another release use the identity of the branch it was
released from (`@refs/heads/next` or `@refs/heads/gueyp`).
cosign v3 or later is needed (the bundle is written by cosign v3.1.5).

```sh
VERSION=0.30.0 # the release to verify
gh release download "v$VERSION" -R elvisgastelum/agent-config -p 'agent-config_*' -p 'checksums.txt*' -p 'attestation.sigstore.json'
cosign verify-blob \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
sha256sum --check --ignore-missing checksums.txt
gh attestation verify agent-config_${VERSION}_linux_amd64.tar.gz \
  --repo elvisgastelum/agent-config \
  --cert-identity https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/main \
  --cert-oidc-issuer https://token.actions.githubusercontent.com
# without the attestation API, with the bundle from the release
# (Sigstore's trust root is still fetched):
gh attestation verify agent-config_${VERSION}_linux_amd64.tar.gz \
  --bundle attestation.sigstore.json \
  --repo elvisgastelum/agent-config \
  --cert-identity https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/main
```

Order matters: verify the signature on `checksums.txt` first, then check the
archive's hash against it. On macOS, use `shasum -a 256 -c --ignore-missing
checksums.txt` in place of `sha256sum`.

## In Go: internal/verify

`agi self-update` verifies a download natively with
[sigstore-go](https://github.com/sigstore/sigstore-go) (pinned in `go.mod`),
with no `cosign` or `gh` binary. The constants in the table above are Go
constants in `internal/verify/verify.go` (`BundleAsset`, `Issuer`,
`IdentityStable`, `IdentityNext`, `IdentityGueyp`). `verify.IdentitiesFor(line)`
maps a release line to its identities, and `verify.ChannelIdentities(line,
channel)` narrows them to the ones that sign a channel.
`internal/verify/docs_test.go` fails if this table and the code disagree.

The lines table in `internal/version/lines.go` is the source of each line's
version forms, channels and signing branches. In Go, a new line is one entry
there plus its release workflow. `install.sh` and `install.ps1` keep their own
copy, and the table above lists the identities: tests fail until both match the
Go table.

```go
tr, err := verify.PublicGoodTrustedRoot("")         // TUF-updated Sigstore public-good root
sums, err := verify.VerifyChecksums(version.LineMain, checksumsTxt, bundleJSON, verify.Options{TrustedMaterial: tr})
err = sums.VerifyFile("agent-config_0.30.0_linux_amd64.tar.gz", downloadedPath)
// or both steps at once: verify.VerifyRelease(line, path, assetName, checksumsTxt, bundleJSON, opts)
```

The policy, all of it required:

- The bundle holds a message signature over the exact `checksums.txt` bytes
  (what `cosign sign-blob` writes); DSSE envelopes and key-signed bundles are
  refused.
- The certificate chains to a Fulcio CA in the trusted root, carries a signed
  certificate timestamp from a trusted CT log, and its issuer and identity
  match `Issuer` and one of the target line's identities exactly. For a stable
  main-line release, `agi self-update` accepts only `IdentityStable`.
  `Options.Identities` can narrow them, never widen them: naming another
  line's identity is `ErrIdentityNotAllowed`. A target line outside the table
  is `ErrUnknownLine`.
- The signature is in a trusted transparency log, and a log or timestamp
  authority time falls inside the certificate's validity.
- `checksums.txt` is strict sha256sum output: lowercase hex, two spaces (or
  ` *`), one entry per name, no blank lines; any deviation fails.
- The archive is hashed with streaming SHA-256 and checked against the entry
  for its exact asset name.

`VerifiedChecksums` can only come from `VerifyChecksums`, so an archive is
never checked against an unsigned list. Every error matches one `verify.Err*`
sentinel with `errors.Is`, and any error means unverified: do not run or
install the archive.

cosign v3 compatibility: cosign v3 `sign-blob` writes a
`application/vnd.dev.sigstore.bundle.v0.3+json` bundle with a message
signature, a `hashedrekord` 0.0.1 log entry with an inclusion proof, and an
RFC 3161 timestamp. sigstore-go v1.4.1 verifies that format. It was checked
offline against GoReleaser v2.20.5's published `checksums.txt.sigstore.json`,
with SCTs required, and the check fails once `checksums.txt` is tampered.

### Tests

The tests never touch the network and hold no keys. `internal/verify` builds
signed fixtures in memory with sigstore-go's virtual Sigstore
(`pkg/testing/ca`: a throwaway Fulcio CA, Rekor log, CT log and timestamp
authority) and serves them through the local release server
(`tools/releaseserver`). The virtual CA issues certificates without SCTs, so
only the tests drop that requirement, through an unexported option.
`TestPublishedRelease` checks a real published release against the real
trusted root once its files are in `testdata/verify/published` (see the README
there for how to fetch them).

## Signing runs only in the workflow

Signing needs the GitHub OIDC token, so `goreleaser release --snapshot` and
`goreleaser check` run locally do not sign. Skip the signing step in a local
snapshot:

```sh
goreleaser release --snapshot --clean --skip=sign
```
