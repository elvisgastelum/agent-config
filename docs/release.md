# Release

GoReleaser builds every release from [`.goreleaser.yaml`](../.goreleaser.yaml),
started by [`.github/workflows/release.yml`](../.github/workflows/release.yml).
[`tools/release/config_test.go`](../tools/release/config_test.go) checks the
parts of this contract that other tooling relies on (targets, version ldflag,
archive and checksum names, `prerelease: auto`, `skip_upload: auto`, the
cosign signing and attestation setup, the release workflow's manual trigger,
branch refusal and concurrency and its dedicated runner, the package manager skips for pre-releases, and the runners of the CI, snapshot and install workflows), so `go test ./...` fails if they drift.

## Releases today

CI runs on the self-hosted homelab runner, and `release.yml` runs on its own
dedicated release runner. Every release is published and signed on
agent-config: stable releases from `main`, and `-dev.N` and `-exp.N`
pre-releases from `next` (see [Channels and lines](#channels-and-lines)). The
pre-cutover pre-releases, the first being `v0.30.0-alpha.1` (see
[Release runs](#release-runs)), stay on the archived agent-config-binary.
Stable releases also update the Homebrew cask and the Scoop manifest (see
[Package managers](#package-managers)). To build from source
instead, install a clone of a tag with `make`:

```sh
git clone https://github.com/elvisgastelum/agent-config
cd agent-config
git checkout <tag or main>
make install
```

The version comes from the git tag, as GoReleaser's `{{ .Version }}` would give
it: a clean tag such as `v0.30.0-alpha.1` builds as `0.30.0-alpha.1`, and commits
after the tag build as `0.30.0-alpha.1+3.gabc1234`. A clone with no tags builds as
`0.30.0-dev`, so run `git fetch --tags` first. The targets and variables are in
[build.md](build.md#make), and the install is in [install.md](install.md).

`release.yml` runs only when dispatched by hand
([below](#the-release-workflows)). Pull requests run only the `ci.yml` job
`test`; `install.yml`, `packages.yml`, `parity.yml` and the `ci.yml` job
`windows` are dispatched by hand before a release (RIG-160). Changes to release files are gated locally by
[`tools/release/config_test.go`](../tools/release/config_test.go) and the snapshot
check below.

## The release workflows

There are four release workflows: `release.yml`, `install.yml`, `packages.yml`
and `parity.yml`, next to `ci.yml`. The repository is public, so GitHub-hosted
runners (`ubuntu-latest`, `macos-latest`, `windows-latest`) are free, and
`install.yml`, `packages.yml` and `parity.yml` jobs may use them. `release.yml`
is manual-only by design, so a release is always a deliberate dispatch. Before a
release, dispatch the others by hand on the branch to release. Pull requests and
pushes run only `ci.yml` job `test` (RIG-160); `snapshot.yml` and `handoff.yml`
were removed. `guide-site.yml` publishes [the guide site](#the-guide-site) after a
stable release.

| Workflow | Runs | Runner |
|---|---|---|
| `ci.yml`, job `test` | on every pull request and every push to `main`, `next` and `gueyp`, and by hand | homelab |
| `ci.yml`, job `windows` | by hand only: `gh workflow run ci.yml --ref <branch>` | GitHub-hosted (`windows-latest`) |
| `install.yml`, job `snapshot-linux` | by hand only: `gh workflow run install.yml --ref <branch>` | homelab |
| `install.yml`, job `snapshot-macos` | by hand only (same command) | GitHub-hosted (`macos-latest`) |
| `install.yml`, job `snapshot-windows` | by hand only (same command) | GitHub-hosted (`windows-latest`) |
| `install.yml`, jobs `published-pre`, `published-stable` | by hand only: `-f source=published-pre`, or `-f source=published-stable -f version=<x.y.z>` | GitHub-hosted |
| `release.yml` | by hand only | homelab release runner (`homelab-release`) |
| `packages.yml`, job `homebrew` | by hand only: `gh workflow run packages.yml --ref <branch>` | GitHub-hosted (`macos-latest`) |
| `packages.yml`, job `scoop` | by hand only (same command) | GitHub-hosted (`windows-latest`) |
| `packages.yml`, jobs `homebrew-published`, `scoop-published` | by hand only: `-f source=published -f version=<x.y.z>` | GitHub-hosted |
| `parity.yml`, job `go-test` | by hand only: `gh workflow run parity.yml --ref <branch>` | GitHub-hosted (`ubuntu-latest`, `macos-latest`) |
| `guide-site.yml` | after `release.yml` finished on `main`, and by hand: `gh workflow run guide-site.yml --ref <branch>`, which publishes nothing without `-f deploy=true` | GitHub-hosted (`ubuntu-latest`) |

`release.yml` is manual-only: it has a single trigger, `workflow_dispatch`, with
no push, pull request, schedule, tag or release triggers. `install.yml`,
`packages.yml` and `parity.yml` trigger on `workflow_dispatch` only, with a
30-minute job timeout. `install.yml` runs `snapshot-linux` on the homelab
runner, which runs the `tests/install` harness and installs the real snapshot
with `install.sh --pre --version <v>` and, from a stable-versioned rebuild, with
`install.sh --version <v>` (no channel picks a snapshot version;
[docs/install.md, "Tests"](install.md#tests)), and `snapshot-macos` on
GitHub-hosted `macos-latest`, which installs the snapshot the same way.
`published-pre`, which installs the newest published development release (or a
newer stable) on `ubuntu-latest` and `macos-latest` with `--require-signature`, runs with
`gh workflow run install.yml --ref <branch> -f source=published-pre`.
`packages.yml` has two snapshot jobs. `homebrew` runs on GitHub-hosted
`macos-latest`: it builds an unsigned
snapshot, serves it from [`tools/releaseserver`](../tools/releaseserver), points
the rendered Homebrew cask at it, installs it with `brew install --cask` from a
throwaway local tap, then checks that `agi --version` works and that no
`com.apple.quarantine` attribute is left on the installed `agi` binary. `scoop` runs on GitHub-hosted `windows-latest`: it builds an unsigned snapshot,
installs Scoop with the official installer, then runs the opt-in Scoop install
test ([Scoop](#scoop)), which installs the rendered manifest from the local
release server. `packages.yml` no longer runs the TypeScript hand-off (RIG-160).
No job needs the homelab runner or a secret.

[`ci.yml`](../.github/workflows/ci.yml) is Linux CI
on the self-hosted homelab runner. Its job `test` runs
`go vet ./...` and `go test ./...` (the hook timing test in a step of its own), a `make install` /
`make uninstall` round trip, the pure-Go check and the cross-build of every
release target on every pull request and every push to `main`, `next` and `gueyp`.
Job `windows` runs only by hand.
[CI](ci.md) describes the runner. `golden-pin.yml`, `handoff.yml` and
`snapshot.yml` stay removed, and
[`tools/release/config_test.go`](../tools/release/config_test.go) fails on any
other workflow than `ci.yml`, `release.yml`, `install.yml`, `packages.yml`,
`parity.yml` and `guide-site.yml` (whose triggers and jobs `guidesite_test.go` next to
it pins), on any trigger but `workflow_dispatch` in `release.yml`,
`install.yml`, `packages.yml` and `parity.yml`, on a `ci.yml` that does not
trigger on `pull_request`, `push` and `workflow_dispatch` with only the jobs
`test` and `windows`, on a `ci.yml` `test` job that does not run on the homelab
runner, on a `ci.yml` `windows` job whose `if` is not
`github.event_name == 'workflow_dispatch'` or whose action SHAs differ from
`parity.yml`'s, on `install.yml` snapshot jobs and `packages.yml` `homebrew`
and `scoop` jobs whose `if` is not `inputs.source == 'snapshot'`, on a
`source` or `version` input missing from `install.yml` or `packages.yml`, on a
`packages.yml` that uses `setup-node` or a hand-off step, on a `packages.yml`
`homebrew` job that does
not run on `macos-latest`, on a
`packages.yml` `scoop` job that does not run on `windows-latest` (with the
`ci.yml` `windows` job and the `install.yml` `snapshot-windows` job, the only
`windows-latest` jobs), on an
`install.yml` `snapshot-macos` job that does not run on `macos-latest`, on a
`published-pre` job that runs on anything but `workflow_dispatch`, on the
`install.yml` `snapshot-linux` job that does not run on the homelab
runner, on a job of `install.yml` or `packages.yml` that runs on
neither the homelab runner nor the GitHub-hosted labels `ubuntu-latest`,
`macos-latest` and `windows-latest` (a `matrix.os` made only of those counts), on a `release.yml` job
that does not run on exactly `[homelab-release]`, on a `release.yml` job that does
not refuse every ref but `main` and `next` before running any action or does not
resolve its tag with `tools/release/releasetag`, on a `release.yml` concurrency
other than one never-cancelled group per ref, on a `packages.yml` published job
that does not skip `-dev`, `-exp` and `-gueyp` versions, and on any other
workflow that names `homelab-release`.

`release.yml` runs only from `main` or `next`. Its first step refuses every
other ref before any other action runs.
[`tools/release/releasetag`](../tools/release/releasetag) then decides which tags
each branch may release:

- `main` releases only stable `vX.Y.Z`, and the tag must already exist on the
  remote:

  ```sh
  git tag v0.34.0 && git push origin v0.34.0
  gh workflow run release.yml --ref main -f tag=v0.34.0
  ```

- `next` releases only `vX.Y.Z-dev.N` (development) and `vX.Y.Z-exp.N`
  (experimental). `gh workflow run release.yml --ref next -f tag=v0.34.0-dev`
  numbers the tag: N is one more than the highest existing N for that version
  and channel among the remote's tags (read with `git ls-remote`), starting at
  1. Dev and exp are numbered separately. The run creates the tag on the
  dispatched commit and pushes it without force, so the push fails if the tag
  already exists. An existing `vX.Y.Z-dev.N` or `vX.Y.Z-exp.N` may be given in
  full to release it as is. The tag is pushed before the tests and GoReleaser
  run, so if a later step fails the tag stays without a release; dispatch again
  with that full tag (`-f tag=v0.34.0-dev.3`) to release it, or the next
  base-form dispatch takes the following N.

The gueyp line is released from the `gueyp` branch by that branch's own copy of
`release.yml`; the workflow on `main` and `next` does not release it. How it
numbers and publishes is documented in `docs/release.md` on that branch.

Each branch has one release run at a time (`concurrency: release-${{ github.ref }}`,
never cancelled). A run that waits for another one numbers its tag after the
running one has pushed its tag. GitHub keeps only one waiting run per group, so a
third dispatch while one waits cancels the waiting one; dispatch it again.

A release never publishes a commit older than the last tag on its line (the
numbered tags of the same channel, across versions: `-dev` or `-exp`). Queued
runs can execute out of commit order: on 2026-12-19, after the release runner
came back, the gueyp line published `v0.30.0-gueyp.exp.2` on the newer commit
`8a01028` and then `v0.30.0-gueyp.exp.3` on the older `eb7604e`, so
`agi self-update` took the older code as newest. So when a run numbers a new
tag, step "Resolve the tag" passes `-sha "$GITHUB_SHA"` to
`tools/release/releasetag`, which reads the line's tags and their commits from
`git ls-remote --tags` and asks `git merge-base --is-ancestor` whether any of
them, highest version first, already contains the run's commit. Every tag is
checked, not only the highest, because tags can already be out of order.
If one does (an older commit, or the same one), the resolver prints
`skip=true` and `latest=<that tag>`, the run logs a "Release skipped" notice
naming the tag, and every later step is skipped: nothing is tagged, built or
published, and the run succeeds. A newer commit gets the next N as before. The
line spans versions, so on `next` a `v0.35.0-dev` dispatch on the commit that
already holds `v0.34.0-dev.N` is skipped too: tag a newer commit for the new
version. The first checkout fetches the full history (`fetch-depth: 0`) for
this check; if git cannot answer (a commit missing from the clone), the run
fails rather than publish.
Releasing an existing full tag (a retry or `attest_only`) is not checked.

The signing identity is `release.yml@refs/heads/main` for stable tags and
`release.yml@refs/heads/next` for dev and exp tags. `attest_only` verifies with
the identity of the branch it runs from, so attest a stable tag from `main` and
a dev or exp tag from `next`.

The repository must be public. agent-config-binary was made public before the first
dispatch ([Release runs](#release-runs)), with the
fork pull request approval setting in [CI](ci.md#public-repository-risk) on: GitHub stores artifact attestations only for public repositories (or
private ones on GitHub Enterprise Cloud), so the "Require a public repository"
gate stays and the workflow refuses to start on a private repository rather
than publish a release it cannot attest. Only tags whose `.goreleaser.yaml` has the `signs:` block (tags
cut after RIG-55 merged) are releasable; the workflow refuses older ones. It
resolves the tag with `tools/release/releasetag` (see above), takes the release
notes from the `CHANGELOG.md` of the commit it releases
([Release notes](#release-notes)), creates the tag when it numbered one, checks out that tag, runs `go vet ./...` and `go test ./...`
(with 25 minutes for each package, and without the hook timing test, which `ci.yml` runs on every pull request and push: beside a run
of `ci.yml` on the same host, both limits were too short for v0.38.0), then
`goreleaser release --clean --release-notes <file>`, which signs `checksums.txt`
with cosign. It then
attests the archives and uploads the attestation bundle with `gh`. It runs on
the dedicated self-hosted release runner (label `homelab-release`,
[CI](ci.md#the-runners)); cosign and the attestation sign with the job's GitHub
OIDC token, which self-hosted runners get too, so the signing identity
(`release.yml@refs/heads/main` for stable, `release.yml@refs/heads/next` for dev and exp) depends on the workflow file and ref, not on
the runner. No other workflow may name that runner's label, so no pull request
job in the repository's workflows runs on the runner that holds the release
signing identity. A fork's pull request could still edit `runs-on` to reach it,
so never approve a fork run whose diff touches `.github/workflows` ([CI](ci.md#public-repository-risk)). See [verify.md](verify.md).

`main` and `next` release by hand only, never on a push. To turn automatic
releases on for every tag, swap the `on:` block for a tag push
trigger (the steps are described in the comment at the top of the file):

```yaml
on:
  push:
    tags:
      - "v*"
```

### Release notes

The GitHub release body is a `CHANGELOG.md` section, for a stable tag its own: the lines under
`## v0.32.0` or `## v0.31.1 (2026-12-21)` up to the next `## ` heading, with
blank edges trimmed. It replaces GoReleaser's git-log changelog (`changelog:` in
`.goreleaser.yaml` is then skipped).

A stable tag needs its own `## <tag>` section. A `-dev.N` or `-exp.N` tag
without its own section uses `## Unreleased`. The run fails when that section is
missing, empty or duplicated, before a numbered tag is created. The heading must
match the tag exactly, so `v0.3` never takes `## v0.32.0`. Write the section of
a stable tag (with its upgrade notes) and commit it before tagging. The attest-only path builds nothing and does not read
`CHANGELOG.md`. `TestReleaseNotesFromChangelog` in `tools/release/notes_test.go`
runs the step against the real `CHANGELOG.md`.

### Attesting a published release

`release.yml` takes a boolean `attest_only` input. With `-f attest_only=true`
and `-f tag=<tag>`, the goreleaser job is skipped and job `attest-existing` runs
on the release runner from the branch it is dispatched from (`main` for a stable
tag, `next` for a dev or exp tag). `-f tag` must be the full tag, such as
`v0.34.0-dev.2`, not `v0.34.0-dev`. It downloads the release's archives,
`checksums.txt` and `checksums.txt.sigstore.json`, verifies the `checksums.txt`
cosign signature (the identity of that branch: `release.yml@refs/heads/main` or
`release.yml@refs/heads/next`) and the archive
SHA-256s, refuses if the release already has `attestation.sigstore.json`, runs
`actions/attest` on the downloaded `checksums.txt`, and uploads
`attestation.sigstore.json` without `--clobber`. It builds and publishes nothing
else.

```sh
gh workflow run release.yml -R elvisgastelum/agent-config --ref main -f tag=v0.30.0 -f attest_only=true
```

The attestation records the attest-only run and `main`'s HEAD at dispatch, not
the run that built the release. It is not build provenance of the original run:
it vouches for a `checksums.txt` whose cosign signature was verified, and for
archives that match it.

### The guide site

The guide for people is online at <https://elvisgastelum.github.io/agent-config/>.
[`guide-site.yml`](../.github/workflows/guide-site.yml) publishes it from the tag of
the latest stable release: the published release with the highest `vX.Y.Z`. The site
shows that version and has the files that `agi guide --serve` of that release shows.
`tools/guidesite` writes them.

A stable release needs no extra step. `release.yml` releases with `GITHUB_TOKEN`,
whose release events start no other workflow, so `guide-site.yml` starts when a run
of `release.yml` on `main` ends. What happens then:

| The run of `release.yml` | The site |
| --- | --- |
| made a stable release from `main` | is published |
| was dispatched with `attest_only=true` | stays as it is |
| failed, also after the release was out | stays as it is; publish it by hand |
| ran on `next` (dev and exp releases) | stays as it is; `guide-site.yml` does not start |

The site is a run of its own. When it fails, the release is out and stays unchanged,
and the site keeps its last version. When the cause is gone, publish it by hand,
which works only from `main` and builds the tag of the latest stable release again:

```sh
gh workflow run guide-site.yml -R elvisgastelum/agent-config --ref main -f deploy=true
```

A fault in the tag itself, such as an error that EPUBCheck finds, needs a new stable
release. To find it earlier, [check the branch](ci.md#the-guide-site) before you tag.

Nothing is published when:

- the latest stable release has no `tools/guidesite`, as every release up to v0.37.0.
  After a release the run ends with a notice that says so; by hand it fails. The
  first stable release that has the folder publishes the site;
- EPUBCheck finds an error in one of the EPUBs;
- a newer stable release came out while the site was built, or before an old run was
  started again. That run fails, so an older version never replaces a newer one.

#### GitHub Pages settings

GitHub Pages is on for this repository, with **GitHub Actions** as its source, and
the environment `github-pages` lets only the branch `main` deploy. That is why the
workflow runs on `main` and checks out the tag it builds. A fork starts without
Pages. Its owner turns it on once:

1. Settings > Pages > Build and deployment > Source: **GitHub Actions**, or
   `gh api -X POST repos/<owner>/<repo>/pages -f build_type=workflow`.
2. Settings > Environments > `github-pages` > Deployment branches and tags: only
   `main`.
3. Actions: turn the workflows of the fork on.
4. A fork has no releases of its own at first, and the site needs a stable one. After
   a release that `release.yml` of the fork did not make, run the command above with
   `-R <owner>/<repo>`.

To check the source, which must be `workflow`:

```sh
gh api repos/elvisgastelum/agent-config/pages --jq .build_type
```

## Snapshot check before merging

Pull requests no longer build a snapshot in CI (`snapshot.yml` was removed in
RIG-160). To check a change to the build or release files before pushing it,
run the build locally, or dispatch `install.yml` (below):

```sh
goreleaser check
goreleaser release --snapshot --clean --skip=sign   # writes ./dist (git-ignored)
```

Without GoReleaser installed, `go run github.com/goreleaser/goreleaser/v2@latest`
works in place of `goreleaser`. Every snapshot is versioned
`0.30.0-0.snapshot+<short commit>`, for example `0.30.0-0.snapshot+63b082f`:
above `0.30.0-0`, so its records never count as TypeScript-era, and below
every real release, so self-update always offers a release over it.

[`.github/workflows/install.yml`](../.github/workflows/install.yml) builds the
same snapshot and tests the installers against it through the local release
server. It runs by hand with `gh workflow run install.yml --ref <branch>`.

## Local release server

Installer, package and hand-off tests run against the snapshot of the change
itself, not the last published release. The local release server,
[`tools/releaseserver`](../tools/releaseserver), serves the top-level release
assets of a dist directory in the GitHub Releases layout: the archives,
`checksums.txt`, and the sigstore bundles if present. Nothing else in the
directory is served.

It listens on a loopback IP only: `127.0.0.1` on an ephemeral port by default,
and non-loopback addresses are refused. By default it serves the release under
`elvisgastelum/agent-config`, which publishes every Go release after the
cutover; `-repo` (repeatable) serves it under other repositories instead. One
base URL stands in for both `https://github.com` and `https://api.github.com`:

| Endpoint | Returns |
| --- | --- |
| `GET /<owner>/<repo>/releases/download/<tag>/<asset>` | Asset bytes |
| `GET /<owner>/<repo>/releases/latest/download/<asset>` | Asset bytes of the latest release (the first that is not a pre-release) |
| `GET /repos/<owner>/<repo>/releases` | JSON list of the releases in `-dir` order, paged by `per_page` (30 by default, at most 100) and `page` as on GitHub |
| `GET /repos/<owner>/<repo>/releases/latest` | JSON of the first release that is not a pre-release; 404 when there is none |
| `GET /repos/<owner>/<repo>/releases/tags/<tag>` | JSON release with that tag |

Snapshot versions are pre-releases, so `/releases/latest` answers 404, as on
GitHub, unless the server runs with `-stable`. Everything else is a 404.

`-dir` may repeat: each directory is one release, listed newest first, and
`/releases/latest` is the first one that is not a pre-release.

### CLI

```sh
go run ./tools/releaseserver/cmd/releaseserver -dir dist
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-dir` | `dist` | GoReleaser dist directory to serve, one release each; repeatable, newest first |
| `-addr` | `127.0.0.1:0` | Loopback host:port to listen on; port 0 picks a free one |
| `-repo` | `elvisgastelum/agent-config` | `owner/name` to serve, repeatable |
| `-tag` | `v<version>` | Release tag; by default read from the archive names. Only with a single `-dir` |
| `-stable` | off | Publish every release as stable, so `/releases/latest` serves it |
| `-url-file` | none | Also write the bare base URL to this file once listening |

On start it prints `AGI_RELEASE_BASE_URL=http://127.0.0.1:<port>` on stdout,
then serves until SIGINT or SIGTERM. For background use, pass `-url-file` and
wait for the file, as the "Start release server" step in `install.yml` does:

```sh
go run ./tools/releaseserver/cmd/releaseserver -dir dist -url-file "$RUNNER_TEMP/release-url" > "$RUNNER_TEMP/releaseserver.log" 2>&1 &
for _ in $(seq 1 60); do
  [ -s "$RUNNER_TEMP/release-url" ] && break
  sleep 1
done
echo "AGI_RELEASE_BASE_URL=$(cat "$RUNNER_TEMP/release-url")"
```

Install and package jobs (RIG-56, the `packages.yml` job for RIG-57) start the
server with this same step. A job that starts it, when dispatched by hand, runs
on the self-hosted homelab runner (the
`install.yml` `snapshot-linux` job), or on GitHub-hosted `macos-latest` (the
`install.yml` `snapshot-macos` job and the `packages.yml` `homebrew` job).

### Go API

Tests start the server with `releaseserver.StartT`, which closes it when the
test ends:

```go
srv := releaseserver.StartT(t, releaseserver.Options{Dir: dist})
```

`StartT` returns a `*Server` with `.URL` (the base URL), `.Release` (the tag,
version, pre-release flag and assets) and `.DownloadURL(repo, asset)`. Outside
tests, `releaseserver.Start` returns the same `*Server` and `Close` stops it.
`releaseserver.EnvBaseURL` is the variable name, `AGI_RELEASE_BASE_URL`.

### AGI_RELEASE_BASE_URL is test-only

`install.sh` (RIG-56) and self-update (RIG-51) replace `https://github.com` and
`https://api.github.com` with the value of `AGI_RELEASE_BASE_URL` when it is
set. Production never sets it. Checksum verification stays on with it set.
The install script and its options are in [install.md](install.md).

Snapshot tests run with cosign and `gh` off `PATH`, so they exercise the
checksum-only path, which prints a warning, since snapshots carry no signature.
The signature paths are tested against published pre-releases instead.

## Versions

The tag is `v` plus semver. GoReleaser's `{{ .Version }}` is the tag without
the `v`, and the build injects it with

```text
-X github.com/elvisgastelum/agent-config/internal/version.Version={{ .Version }}
```

so `agi --version` prints bare semver (`0.30.0-alpha.1`, `0.30.0`). Builds use
`CGO_ENABLED=0`, `-trimpath` and `-s -w`. Go releases start at `0.30.0`.
From `main`, releases are stable `X.Y.Z`. From `next`, releases are
`X.Y.Z-dev.N` and `X.Y.Z-exp.N`. The `gueyp` branch releases
`X.Y.Z-gueyp.exp.N` on its own line. Before the
cutover, pre-releases were `0.30.0-alpha.N` and `0.30.0-beta.N` (history, see
[Release runs](#release-runs)). Versions below `0.30.0-0` are the TypeScript era
(0.26.x).

## Channels and lines

Every build belongs to one release line, `version.Line` in
[`internal/version`](../internal/version): `main` or `gueyp`. `.goreleaser.yaml`
builds with `-X github.com/elvisgastelum/agent-config/internal/version.Line=main`,
and an empty or unknown value reads as `main`, so every build of `main` and
`next`, `make install` included, is a main-line build. The `gueyp` branch builds
the gueyp line. Each line has three channels,
each with its own tag form (`classifyTag` in
[`internal/selfupdate/source_channel.go`](../internal/selfupdate/source_channel.go)):

| Line | Channel | Tag form | Released from | Signer identity (`release.yml@…`) |
| --- | --- | --- | --- | --- |
| `main` | `stable` | `vX.Y.Z` | `main` | `refs/heads/main` |
| `main` | `development` | `vX.Y.Z-dev.N` | `next` | `refs/heads/next` |
| `main` | `experimental` | `vX.Y.Z-exp.N` | `next` | `refs/heads/next` |
| `gueyp` | `stable` | `vX.Y.Z-gueyp.N` | not released | `refs/heads/gueyp` |
| `gueyp` | `development` | `vX.Y.Z-gueyp.dev.N` | not released | `refs/heads/gueyp` |
| `gueyp` | `experimental` | `vX.Y.Z-gueyp.exp.N` | `gueyp` | `refs/heads/gueyp` |

- Each channel follows the newest tag of its own form on its own line.
  `development` and `experimental` also take a newer stable tag of the same
  line, so a follower is not left behind once the stable ships; development
  never takes an `-exp` tag and experimental never a `-dev` tag. Lines never
  mix: without `--line`, a main build never picks a `-gueyp` tag and a gueyp
  build never picks a main tag. Any other form (`-alpha`, `-beta`, `-rc`, a marker without a
  counter, build metadata) belongs to no channel.
- A build trusts only the signer identities of its own line
  (`verify.IdentitiesFor`, [verify.md](verify.md)): a main build accepts
  a stable release only from `release.yml` on `main`, and the `next` signer only
  for `-dev.N` and `-exp.N` releases. A gueyp build accepts only `release.yml` on
  `gueyp`. Automatic updates stay in the build's line on every channel; only
  `agi self-update --line` or the app's Channel tab crosses it, and then it accepts only the signers of
  the target line. The archived agent-config-binary identity is no longer trusted.
- Only the experimental form of the gueyp line is released, by the workflow of
  the `gueyp` branch.
- A build whose version is not a release (the untagged `0.30.0-dev`, a
  GoReleaser snapshot) refuses to update to a release and names the install
  command instead. With an install receipt, `--branch` and `--restore` still work.

Which installer carries what:

| Installer | Main stable | Main development and experimental | Gueyp line |
| --- | --- | --- | --- |
| `install.sh`, `install.ps1` | default (`--channel stable`) | `--channel development` (`--pre`, `-Pre`), `--channel experimental` | only the scripts of the `gueyp` branch |
| `agi self-update` | `--channel stable` (`--stable`) | `--channel development` (`--pre`), `--channel experimental` | from a gueyp build, or `--line gueyp --channel experimental` from main v0.36.0 or later |
| Homebrew cask, Scoop | yes | no | no |

Package managers get main stable releases only: every GoReleaser publisher
sets `skip_upload: auto`, and the published jobs of `packages.yml` skip
`-dev`, `-exp` and `-gueyp` versions ([Package managers](#package-managers)).
Channels, the receipt and the install options are in
[install.md](install.md#release-selection).

### Item maturity

Every catalog item has a maturity: `stable`, `development` or `experimental`.
An item that sets none is `stable`, and every current item is, `prd` and
`sprint` included. A channel shows the items at its maturity or below, in the
order stable < development < experimental. A build whose version is not a
release (a plain `make install` between tags, a snapshot) counts as
experimental.

- `agi catalog`, the TUI and the item list of an install error show only the
  items of the channel. `agi catalog --json` adds `maturity` to each. The text of `agi catalog`
  also lists an installed item above the channel, with its uninstall command.
  The TUI's Catalog and Uninstall screens also list an installed item above the
  channel, with its maturity, so that it can be removed.
- Installing an item above the channel exits 2 and names the command that
  switches channel (`agi self-update --channel <maturity>`). Uninstalling it
  stays allowed.
- An installed item stays installed when the channel hides it. A self-update
  that switches or updates onto such a channel warns about each one
  ([install.md](install.md#receipt)).

## Release assets

Every release (pre-release or stable) carries exactly these assets, where
`<version>` is the bare semver (no `v`):

| Asset | Contents |
| --- | --- |
| `agent-config_<version>_linux_amd64.tar.gz` | `agi`, `LICENSE`, `README.md`, `inter-OFL.txt`, `jetbrains-mono-OFL.txt` |
| `agent-config_<version>_linux_arm64.tar.gz` | `agi`, `LICENSE`, `README.md`, `inter-OFL.txt`, `jetbrains-mono-OFL.txt` |
| `agent-config_<version>_darwin_amd64.tar.gz` | `agi`, `LICENSE`, `README.md`, `inter-OFL.txt`, `jetbrains-mono-OFL.txt` |
| `agent-config_<version>_darwin_arm64.tar.gz` | `agi`, `LICENSE`, `README.md`, `inter-OFL.txt`, `jetbrains-mono-OFL.txt` |
| `agent-config_<version>_windows_amd64.zip` | `agi.exe`, `agi-hook-shim.exe`, `LICENSE`, `README.md`, `inter-OFL.txt`, `jetbrains-mono-OFL.txt` |
| `agent-config_<version>_windows_arm64.zip` | `agi.exe`, `agi-hook-shim.exe`, `LICENSE`, `README.md`, `inter-OFL.txt`, `jetbrains-mono-OFL.txt` |
| `checksums.txt` | SHA-256 of each archive above |
| `checksums.txt.sigstore.json` | Sigstore bundle: keyless cosign signature of `checksums.txt` |
| `attestation.sigstore.json` | Sigstore bundle: build provenance attestation for every archive |

- OS names are Go's `GOOS` (`linux`, `darwin`, `windows`) and arch names are
  Go's `GOARCH` (`amd64`, `arm64`), unmapped.
- Files sit at the archive root (no wrapping directory). The Windows zips also
  ship `agi-hook-shim.exe`, the hook launcher that install channels copy to the
  hook shim path ([windows.md](windows.md)).
- `checksums.txt` has the fixed name (no version in it) and one line per
  archive in `sha256sum` format: `<64 hex digits><two spaces><asset name>`.
  `sha256sum --check --ignore-missing checksums.txt` verifies a download.
- Download URLs follow the GitHub pattern
  `https://github.com/<owner>/<repo>/releases/download/v<version>/<asset>`.

Signing and attestations are described in [verify.md](verify.md). The local
release server ([RIG-59](#local-release-server)), install.sh (RIG-56) and release verification
(RIG-52) build on these names; a change here is a breaking change for them.

## Where releases and tags land

The release repository is the repository the workflow runs in: the config sets
no `release.github` owner or name, so GoReleaser takes it from the checkout's
git remote. Every release is therefore published on agent-config: stable from
`main`, `-dev.N` and `-exp.N` pre-releases from `next`. Before the cutover
merge, the same file published the alpha and beta pre-releases on the now
archived agent-config-binary. `prerelease: auto` marks a release as
a GitHub pre-release when its tag has a semver pre-release part.

| Tags | Repository | Notes |
| --- | --- | --- |
| `v0.30.0-alpha.N`, `v0.30.0-beta.N` (Go pre-releases before the cutover) | `elvisgastelum/agent-config-binary` only | Never pushed to agent-config, and never moved: they stay there after the repository is archived. |
| `v0.26.x` (TypeScript) | `elvisgastelum/agent-config` | On TS commits; expected and left as is. |
| `v0.30.0` and later (Go stable) | `elvisgastelum/agent-config` main | The first, `v0.30.0`, is tagged on agent-config main right after the cutover merge. |
| Go pre-releases after the cutover (`-dev.N`, `-exp.N`) | `elvisgastelum/agent-config` next | GitHub pre-releases on the same repository as stable, published by the same `release.yml`. |

Before the cutover merge, nothing was tagged or published on agent-config:
after a pre-cutover pre-release, this listed only `v0.26.x` tags:

```sh
git ls-remote --tags https://github.com/elvisgastelum/agent-config
```

Because the pre-cutover alpha and beta tags stay on agent-config-binary, no Go
tag ever points at a TypeScript commit, and the merge brings no tag
collisions. Stable releases always live on agent-config, so the stable
download and update URL never changes.

### The pre-release channel after the cutover

Decided on 2026-12-11 (RIG-115):

1. After the cutover, Go pre-releases are published as GitHub pre-releases on
   elvisgastelum/agent-config, the repository that also holds stable releases.
   agent-config-binary is archived and takes no new release.
2. The install one-liners point at
   `https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh`
   (and `install.ps1`); the repository is merged into, not renamed.
3. agent-config-binary's existing pre-releases stay downloadable, so an install
   made before the cutover with `--pre` keeps updating.
4. agent-config-binary's tags and releases are not moved.

`agi self-update` (`internal/selfupdate`) lists releases only on agent-config
(`selfupdate.Repo`), never on agent-config-binary, and verifies them against
the identities of its build's line (`verify.IdentitiesFor`, [verify.md](verify.md)).

`install.sh` and `install.ps1` list only agent-config (`AGI_REPO`,
`$script:AgiRepo`) too, and pick a release by the main line's tag forms and the
channel (`--channel`/`-Channel`; `--pre`/`-Pre` is `development`), with the same
rule as `agi self-update` ([install.md](install.md#release-selection)). They
never read agent-config-binary, and they verify every release, a pinned one
included, against the main-line identities only (`release.yml` on `main`, or on
`next` for `-dev.N` and `-exp.N`, [verify.md](verify.md)). The archived pre-releases therefore no longer
install through the scripts; an install made before the cutover with `--pre`
moves to agent-config by reinstalling with the one-liner.

The receipt's `repo` only records where the installed binary came from; the
channel decides where updates come from. A receipt written before the cutover
(`"channel": "pre"`, `"repo": "elvisgastelum/agent-config-binary"`) moves onto
agent-config at the first release there that its channel takes, and the receipt
is rewritten with the new `repo`. agent-config-binary must stay readable
(archived, not deleted) for as long as binaries released before the cutover,
which list only agent-config-binary for pre-releases, are still installed.

### Old 0.30.x binaries on the pre channel

A binary released before this scheme (`v0.30.0` to `v0.33.0`, and any build of
`main` before the channels and lines change) knows only the channels `stable` and `pre`. Its
resolver (`internal/selfupdate/source.go` at `v0.33.0`) gives `pre` the newest
Go release on agent-config of any form, pre-releases included, or the newest
agent-config-binary release when that one is newer. It does not tell `-dev`
from `-exp`: semver orders `-exp.N` above `-dev.N` of the same `X.Y.Z`, so once
`next` publishes, the newest release it sees can be an `-exp` build.

It verifies that release only against `release.yml` on `main`
(`identityFor` at `v0.33.0`). `-dev` and `-exp` releases are signed by
`release.yml` on `next`, so `agi self-update` on an old binary picks the newest
pre-release, fails with `verification failed`, and replaces nothing. It never
installs the `-exp` build; it stays on its version until one of these:

1. The newest release on agent-config is a stable `vX.Y.Z` (signed on `main`):
   the old binary updates to it, and the receipt keeps `"channel": "pre"`.
2. The user reinstalls with `install.sh --channel development` (or `--pre`,
   `install.ps1 -Pre`).
3. The user runs `agi self-update --stable` on the old binary: it records the
   `stable` channel and updates to the newest stable once one is newer than
   the installed version, leaving the pre-release channels.

From then on (cases 1 and 2) the new binary follows `development`: a
receipt with `"channel": "pre"` and no `channel_name` reads as `development`,
and a reinstall writes `"channel_name": "development"`. It
follows `vX.Y.Z-dev.N` and newer stables, never `-exp`, until the user runs
`agi self-update --channel experimental`. A `stable` receipt is not affected:
the old resolver never offers a pre-release to it.

## Release runs

| Tag | Date | Commit | Run | Result |
| --- | --- | --- | --- | --- |
| `v0.30.0-alpha.1` | 2026-12-09 | `b032a32` (main after RIG-100) | [48390276328](https://github.com/elvisgastelum/agent-config-binary/actions/runs/48390276328) | [Pre-release](https://github.com/elvisgastelum/agent-config-binary/releases/tag/v0.30.0-alpha.1) |
| `v0.30.0-beta.1` | 2026-12-10 | `ac279ab` (main after RIG-73) | [48656502417](https://github.com/elvisgastelum/agent-config-binary/actions/runs/48656502417) | [Pre-release](https://github.com/elvisgastelum/agent-config-binary/releases/tag/v0.30.0-beta.1) |
| `v0.30.0-beta.2` | 2026-12-11 | `8ec6d6c` (main after RIG-115 and RIG-114) | [48857092799](https://github.com/elvisgastelum/agent-config-binary/actions/runs/48857092799) | [Pre-release](https://github.com/elvisgastelum/agent-config-binary/releases/tag/v0.30.0-beta.2) |
| `v0.30.0` | 2026-12-11 | `7e7ec3e` (the merge of agent-config-binary main `9b67059` into agent-config main, RIG-76) | [48895935281](https://github.com/elvisgastelum/agent-config/actions/runs/48895935281) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.30.0) (run failed at the AUR step (since dropped) after publishing; attested by run 49368084941) |
| `v0.31.0` | 2026-12-21 | `7f94e25` (main after #150, the v0.31.0 release notes) | [50735826345](https://github.com/elvisgastelum/agent-config/actions/runs/50735826345) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.31.0) (the first run, 50729092528, failed in the setup-go cache restore before publishing; run 50735826345, dispatched from main `7aa35c9` after #151 turned that cache off, failed at the AUR step after publishing; attested by run 50737675175) |
| `v0.31.1` | 2026-12-21 | `7841444` (main after #154, the v0.31.1 release) | [50785484108](https://github.com/elvisgastelum/agent-config/actions/runs/50785484108) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.31.1) |
| `v0.32.0` | 2026-12-22 | `e94259e` (main after #170, the v0.32.0 epic) | [51184667472](https://github.com/elvisgastelum/agent-config/actions/runs/51184667472) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.32.0) |
| `v0.33.0` | 2026-12-24 | `a13f593` (main after #179, the v0.33.0 notes) | [51493063239](https://github.com/elvisgastelum/agent-config/actions/runs/51493063239) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.33.0) |
| `v0.34.0` | 2026-12-24 | `123785e` (main after #181, the merge of gueyp into main) | [51594984770](https://github.com/elvisgastelum/agent-config/actions/runs/51594984770) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.34.0) |
| `v0.35.0` | 2026-12-25 | `9acf98b` (main after #208, the v0.35.0 release) | [51728238003](https://github.com/elvisgastelum/agent-config/actions/runs/51728238003) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.35.0) |
| `v0.36.0` | 2026-12-28 | `46036cf` (main after #229, the v0.36.0 release) | [52406475684](https://github.com/elvisgastelum/agent-config/actions/runs/52406475684) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.36.0) |
| `v0.37.0` | 2026-12-31 | `73a1c6e` (main after #311, the v0.37.0 checks) | [52919527916](https://github.com/elvisgastelum/agent-config/actions/runs/52919527916) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.37.0) |
| `v0.37.1` | 2026-12-31 | `d13dea2` (main after #316, the v0.37.1 notes) | [53029357817](https://github.com/elvisgastelum/agent-config/actions/runs/53029357817) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.37.1); the first one that published the [guide site](#the-guide-site) ([53031661385](https://github.com/elvisgastelum/agent-config/actions/runs/53031661385)) |
| `v0.38.0` | 2027-01-01 | `b691554` (main after #323, the v0.38.0 notes) | [53086409863](https://github.com/elvisgastelum/agent-config/actions/runs/53086409863) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.38.0) (runs [53071395142](https://github.com/elvisgastelum/agent-config/actions/runs/53071395142), [53074228881](https://github.com/elvisgastelum/agent-config/actions/runs/53074228881) and [53080150936](https://github.com/elvisgastelum/agent-config/actions/runs/53080150936) stopped in their tests on a busy host before publishing; #329 gave the tests more time) |
| `v0.39.0` | 2027-01-01 | `566878b` (main after #333, the v0.39.0 notes) | [53099301888](https://github.com/elvisgastelum/agent-config/actions/runs/53099301888) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.39.0); the [guide site](#the-guide-site) run ([53101503123](https://github.com/elvisgastelum/agent-config/actions/runs/53101503123)), `install.yml` ([53101587307](https://github.com/elvisgastelum/agent-config/actions/runs/53101587307)) and `packages.yml` ([53101589990](https://github.com/elvisgastelum/agent-config/actions/runs/53101589990)) checked the published release |
| `v0.40.0` | 2027-01-01 | `d5115b3` (main after #355, the v0.40.0 notes) | [53239701555](https://github.com/elvisgastelum/agent-config/actions/runs/53239701555) | [Release](https://github.com/elvisgastelum/agent-config/releases/tag/v0.40.0); the [guide site](#the-guide-site) run ([53241270431](https://github.com/elvisgastelum/agent-config/actions/runs/53241270431)), `install.yml` ([53241559857](https://github.com/elvisgastelum/agent-config/actions/runs/53241559857)) and `packages.yml` ([53241562773](https://github.com/elvisgastelum/agent-config/actions/runs/53241562773)) checked the published release |

`v0.30.0-alpha.1` was first tagged on `021d633`, never released from there, and
moved to `b032a32` before the first dispatch (RIG-95). The run took 9 minutes on
the release runner (`homelab-release`) and published the six archives
(linux, darwin and windows on amd64 and arm64), `checksums.txt`,
`checksums.txt.sigstore.json` and `attestation.sigstore.json` as a GitHub
pre-release. GoReleaser skipped the Homebrew cask (`prerelease detected with
'auto' upload`); agent-config got no tag or
release. It was verified with:

```sh
sha256sum --check --strict checksums.txt          # all six archives OK
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity https://github.com/elvisgastelum/agent-config-binary/.github/workflows/release.yml@refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt                                   # Verified OK
gh attestation verify <archive> -R elvisgastelum/agent-config-binary \
  --signer-workflow elvisgastelum/agent-config-binary/.github/workflows/release.yml
                                                  # all six, SLSA provenance v1
sh install.sh --pre --require-signature --bin-dir <dir>
<dir>/agi --version                               # 0.30.0-alpha.1
```

`v0.30.0-beta.1` is the Linux and macOS parity milestone (RIG-73, see the
changelog). Its run took 5 minutes and published the same nine assets.

`v0.30.0-beta.2` is the last pre-release on agent-config-binary before it is
archived (RIG-117). It is tagged on main after RIG-115, so it carries the
channel rule in
[The pre-release channel after the cutover](#the-pre-release-channel-after-the-cutover):
earlier binaries list only agent-config-binary for pre-releases, and this one
also lists agent-config. The run took 10 minutes and published the same nine
assets, and agent-config again got no tag or release. It was verified with a
`--pre` install of `v0.30.0-beta.1` in a scratch `HOME` (the beta.1
`install.sh`, `--version 0.30.0-beta.1`):

```sh
<dir>/agi self-update --pre --yes                 # beta.1 -> beta.2, signature verified
<dir>/agi --version                               # 0.30.0-beta.2
```

Against a stub releases API (`AGI_RELEASE_BASE_URL`) that lists a newer
`v0.30.0-beta.3` pre-release on agent-config only, `agi self-update --pre
--dry-run --json` picks agent-config-binary's `v0.30.0-beta.2` from the
beta.1 binary and agent-config's `v0.30.0-beta.3` from the beta.2 binary.

`v0.30.0` is the first stable Go release. It was tagged on 2026-12-11
on the merge commit `7e7ec3e` on agent-config main and dispatched with `gh
workflow run release.yml -f tag=v0.30.0` from main (run 48895935281, release
runner `homelab-release`). The run published the six archives, `checksums.txt`
and `checksums.txt.sigstore.json` (eight assets at that point; `attestation.sigstore.json` was added later) and the GitHub release,
then failed in the GoReleaser step at the AUR publisher (since dropped);
the attest step after it was skipped.

The attestation was added afterwards by an attest-only run of the same workflow
on 2026-12-14, run
[49368084941](https://github.com/elvisgastelum/agent-config/actions/runs/49368084941).
It verified the `checksums.txt` cosign signature and the archive checksums
first, then attested and uploaded `attestation.sigstore.json`; the attestation
records that run, not the build run (see
[Attesting a published release](#attesting-a-published-release)). The Known
limits note (Windows take-over and rollback gaps, RIG-113) was appended to the
release notes. It was verified on 2026-12-14 with:

```sh
sha256sum --check --strict checksums.txt          # all six archives OK
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt                                   # Verified OK
gh attestation verify <archive> -R elvisgastelum/agent-config \
  --signer-workflow elvisgastelum/agent-config/.github/workflows/release.yml
                                                  # all six archives pass
gh attestation verify <archive> -R elvisgastelum/agent-config \
  --bundle attestation.sigstore.json \
  --signer-workflow elvisgastelum/agent-config/.github/workflows/release.yml
                                                  # passes for one archive
git ls-remote --tags https://github.com/elvisgastelum/agent-config.git
                                                  # v0.26.0 and v0.30.0 only
```

The tag list on agent-config is `v0.26.0` and `v0.30.0` only: the TypeScript
0.26.x history keeps its `v0.26.x` tag, and all Go pre-release tags
(`v0.30.0-alpha.N`, `v0.30.0-beta.N`) stay on the archived agent-config-binary.

The install tests of the published release are in
[Published v0.30.0 install tests](#published-v0300-install-tests-rig-120):
`install.sh` on Linux and macOS, `install.ps1` on Windows, Homebrew, Scoop and
the TypeScript 0.26 take-over all pass.

The `windows` job of `ci.yml` ran on pull requests then (it runs only when
dispatched by hand since RIG-160), so no run exists on the tag itself. It passed in run
[49385949201](https://github.com/elvisgastelum/agent-config/actions/runs/49385949201/job/151996907448)
on the head of PR #19 (`e194327`, merged as `8e59112`), and the Go code outside
tests is identical at `v0.30.0` and `8e59112` (`git diff 7e7ec3e 8e59112 --
'*.go' ':!*_test.go'` is empty), so that run covers the released code on
Windows.

## Package managers

Pre-releases go to GitHub Releases only (agent-config-binary before the cutover,
agent-config after it), never to a package manager. Package managers get stable
releases only: GoReleaser's `skip_upload: auto` skips pre-releases, and the
published jobs in `packages.yml` skip versions with `-dev`, `-exp` or `-gueyp`.

### Homebrew

The Homebrew cask is `agent-config` in `elvisgastelum/homebrew-tap`, configured
under `homebrew_casks:` in [`.goreleaser.yaml`](../.goreleaser.yaml) with
`skip_upload: auto`. Only stable tags (`v0.30.0`) publish it; pre-releases
(`v0.30.0-alpha.N`) never touch the tap. The cask installs `agi`, and a
post-install hook removes the quarantine attribute, since Homebrew no longer has
`--no-quarantine`. Users run:

```sh
brew install --cask elvisgastelum/tap/agent-config
```

This matches `internal/selfupdate/channel.go`.

What is tested where: the snapshot cask is checked by the `homebrew` job of `packages.yml`, which runs
only when dispatched by hand
(`gh workflow run packages.yml --ref <branch>`). The offline Go checks run
with `go test ./tests/packages/... ./tools/release/...`. The published cask was
install-tested on 0.30.0 under RIG-120 ([Published v0.30.0 install tests](#published-v0300-install-tests-rig-120)).

### Scoop

The Scoop manifest is `agent-config.json` in the bucket repo
`elvisgastelum/scoop-bucket` (at the repo root), configured under `scoops:` in
[`.goreleaser.yaml`](../.goreleaser.yaml) with `skip_upload: auto`. Only stable
tags publish it; for a pre-release the manifest is rendered to
`dist/scoop/agent-config.json` but nothing is pushed. The owner created
`elvisgastelum/scoop-bucket` as a public repository before v0.30.0 published it
(`scoop bucket add` clones it without credentials) with a default branch (an
initial commit, such as a README), and only then created the
`SCOOP_BUCKET_TOKEN` secret ([Tokens and secrets](#tokens-and-secrets)), since a
fine-grained token can only be scoped to an existing repository. The
manifest points at the `windows_amd64` (`64bit`) and `windows_arm64` zips on the
GitHub release with their sha256 hashes, and shims `agi.exe` and
`agi-hook-shim.exe` (GoReleaser lists every binary in the zip). GoReleaser cannot
emit Scoop `bin` aliases, so `agent-config` and `model-ladder` are not shimmed.
Its `post_install` installs the hook launcher ([windows.md](windows.md#scoop)).
Users run:

```powershell
scoop bucket add elvisgastelum https://github.com/elvisgastelum/scoop-bucket
scoop install elvisgastelum/agent-config
scoop update agent-config
```

`agi self-update` detects Scoop from the `scoop\apps` path and prints the
update command (`internal/selfupdate/channel.go`).

What is tested where: GoReleaser renders `dist/scoop/agent-config.json` on every
run, including `--snapshot --skip=sign`. `TestGoreleaserContract` and
`TestGoreleaserScoop` in `tools/release/config_test.go` check the config. The
`scoop` job of `packages.yml` runs by hand (`gh workflow run packages.yml --ref <branch>`) on
GitHub-hosted `windows-latest`: it installs Scoop (`get.scoop.sh`, `-RunAsAdmin`)
and runs `go test ./tests/packages/scoop/ -v -count=1 -scoop-install`, which
serves `dist/` from the local release server, installs the rendered manifest
file, runs `agi --version`, checks the launcher and `agi.target` (the `current`
path), and checks that the launcher exits 2 without a target. Installing from the
published bucket on stable 0.30.0 (`scoop bucket add`, `scoop install
elvisgastelum/agent-config`, `agi --version`, the launcher and target check) ran
under RIG-120 ([Published v0.30.0 install tests](#published-v0300-install-tests-rig-120)).

### Publishers

Every publisher must set `skip_upload: auto`, so GoReleaser skips them for
pre-releases and only stable releases reach them. The config test fails on any
publisher without it.

## Tokens and secrets

No token or key is stored in the repository.

| Secret | Set by | Used for |
| --- | --- | --- |
| `GITHUB_TOKEN` | GitHub, automatically per run | Creating the release and uploading assets on the workflow's own repository (the workflow grants `contents: write`), and `gh release upload` of the attestation bundle. |
| `GitHub OIDC token` | GitHub, per run (`id-token: write`) | Keyless cosign signing and the attestation, and the deploy of [the guide site](#the-guide-site); nothing stored. |
| `HOMEBREW_TAP_TOKEN` | Owner, as a repository secret on `elvisgastelum/agent-config`; needed only for stable releases, since pre-releases never read it | Goreleaser step in `release.yml` pushing the cask to `elvisgastelum/homebrew-tap`. A fine-grained token with Contents read/write on `elvisgastelum/homebrew-tap` only; used only by stable releases. |
| `SCOOP_BUCKET_TOKEN` | Owner, as a repository secret on `elvisgastelum/agent-config`; needed only for stable releases, since pre-releases never read it | Goreleaser step in `release.yml` pushing the manifest to `elvisgastelum/scoop-bucket`. A fine-grained token with Contents read/write on `elvisgastelum/scoop-bucket` only; read only when a stable release publishes. |

### Stable release prerequisites on agent-config

| Requirement | Why | Check (read-only) |
| --- | --- | --- |
| Repository is public | `release.yml` step "Require a public repository" fails otherwise | `gh api repos/elvisgastelum/agent-config --jq .visibility` |
| Runner `gh-runner-agent-config` with label `homelab-lxc` online | `ci.yml` and `install.yml` job `snapshot-linux` | `gh api repos/elvisgastelum/agent-config/actions/runners` |
| Runner `gh-runner-agent-config-release` with only the label `homelab-release` online | `release.yml` | `gh api repos/elvisgastelum/agent-config/actions/runners` |
| Secrets `HOMEBREW_TAP_TOKEN` and `SCOOP_BUCKET_TOKEN` set | The GoReleaser step in `release.yml`; needed for stable releases only (pre-releases skip every publisher) | `gh secret list -R elvisgastelum/agent-config` (names only) |
| `elvisgastelum/homebrew-tap` is public | The cask is pushed there and users tap it without credentials | `gh repo view elvisgastelum/homebrew-tap` |
| `elvisgastelum/scoop-bucket` is public with a default branch | The manifest is pushed there and `scoop bucket add` clones it without credentials | `gh repo view elvisgastelum/scoop-bucket` |
| GitHub Pages on, with GitHub Actions as its source | Only [the guide site](#the-guide-site); a release works without it | `gh api repos/elvisgastelum/agent-config/pages --jq .build_type` prints `workflow` |
| Fork PR approval set to "Require approval for all external contributors" | A fork's pull request must not run on the self-hosted runners unreviewed ([CI](ci.md#public-repository-risk)) | Settings > Actions > General |

These are owner-only steps (runners in [CI](ci.md#operating-them)); none of them
are done by an agent, and secret values are never written to the repository or a
ticket.

## Rollback

A bad release is never deleted. Releases are signed and attested, installs and
receipts name them, and `install.sh --version` and `install.ps1 -Version`
download a pinned tag from the release, so deleting one breaks every pinned
install. Roll back by publishing a higher version built from a revert:

1. Revert the bad change on the branch that released it (`main` for stable,
   `next` for `-dev` and `-exp`).
2. Release the next version of the same channel: the next patch version from
   `main` (for example `v0.34.1` after `v0.34.0`, tagged on the revert first,
   as every `main` release), or
   `vX.Y.Z-dev` or `vX.Y.Z-exp` from `next`, which `tools/release/releasetag`
   numbers with the next counter.
3. Every follower of the channel then updates to it: each channel follows its
   newest tag, so `agi self-update` and the install scripts move past the bad
   release.

Until the fix ships, a user who came to the bad release with `agi self-update` from
v0.35.0 or later runs `agi self-update --restore`, which needs no download
([Restore point](install.md#restore-point)). Anyone else pins an earlier tag:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh -s -- --version <earlier version>
```

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.ps1))) -Version <earlier version>
```

The pinned install is still verified against the main line's identities, and
the verification line names the identity it checked. The receipt records the
pinned tag's channel, and `agi self-update` offers the newest release of that
channel again, the bad one included, so wait for the fixed release before
running it. The gueyp line is pinned the same way with the installers of the
`gueyp` branch, which trust only that branch's identity.

The snapshot jobs of `install.yml` test the pin with `--version 0.30.0` while a
newer tag is staged ([Install](install.md#tests)). Package manager users install
the earlier version the way their package manager allows; only stable releases
reach them.

## Cutover runbook

> Historical record. The cutover was executed on 2026-12-11 and `v0.30.0` was
> tagged. The rehearsal workflow `.github/workflows/cutover.yml` and
> `scripts/cutover/merge-rehearsal.sh` were removed after it (RIG-76); the
> script remains in git history at tag `v0.30.0` and commit `9b67059` (#108) if
> the steps are ever needed again.

The one-time merge of this repository into `elvisgastelum/agent-config` and the
stable `v0.30.0` (RIG-76). No script pushes: the owner runs these steps by
hand, in order, in one shell, and stops at the first check that fails.

- agent-config has **no branch protection** on `main` (owner decision): the
  push in step 6 lands directly and nothing else gates it.
- The repository is merged into, not renamed: the install one-liners stay
  `https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh`
  (and `install.ps1`). install.sh sends the GitHub token only on the release
  listing request (RIG-73); with no rename there is no redirect, so that
  concern does not apply.
- RIG-113 (Windows take-over gaps) does not block `v0.30.0`; it goes in the
  release notes as a known limit (step 7).
- Tag policy: agent-config carries only `v0.26.x` and `v0.30.0`+ tags. No
  agent-config-binary tag (`v0.30.0-alpha.N`, `v0.30.0-beta.N`) is ever
  pushed there.

Needs `git`, `gh` logged in as the owner, `cosign`, and Node 22.13+ (the
rehearsal installed TypeScript 0.26).

### 1. Gate: goldens green on Linux, macOS and Windows

`release.yml` tests on Linux only and no check is required on `main`
(RIG-116), so confirm that the agent-config-binary `main` commit being merged
passed on every OS:

```sh
BIN=elvisgastelum/agent-config-binary
BIN_SHA="$(git ls-remote "https://github.com/$BIN.git" refs/heads/main | cut -f1)"
gh run list -R "$BIN" --workflow ci.yml --branch main --commit "$BIN_SHA" \
  --json workflowName,event,status,conclusion,url
PR="$(gh api "repos/$BIN/commits/$BIN_SHA/pulls" --jq '.[0].number')"
gh pr checks "$PR" -R "$BIN"
```

The ci.yml push run must be `completed` / `success` (job `test`: Linux,
homelab). `gh pr checks` must show every check as `pass`, including `test` and
`windows` (ci.yml: Linux and the Windows goldens), `go-test (ubuntu-latest)`
and `go-test (macos-latest)` (parity.yml: the golden replays on Linux and
macOS) and `rehearsal (ubuntu-latest)` and `rehearsal (macos-latest)`
(cutover.yml, `STRICT=1`, since removed). The pull request must have been up to date with
`main` when it merged; otherwise stop and rerun its checks.

### 2. Clone agent-config and check its tags

```sh
cd "$(mktemp -d)"
git clone https://github.com/elvisgastelum/agent-config.git agent-config
cd agent-config
git config push.followTags false
TS_SHA="$(git rev-parse main)"
git ls-remote --tags origin | awk '{print $2}' |
  grep -Ev '^refs/tags/v0\.26\.[0-9]+(\^\{\})?$' && echo "STOP: stray tag" || echo ok
```

### 3. Fetch agent-config-binary main without tags

```sh
git remote add binary "https://github.com/$BIN.git"
git config remote.binary.tagOpt --no-tags
git fetch --no-tags binary main
test "$(git rev-parse binary/main)" = "$BIN_SHA" && echo ok
git tag -l | grep -Ev '^v0\.26\.[0-9]+$' && echo "STOP: stray local tag" || echo ok
```

### 4. Merge as the rehearsal did

Go wins every conflict, and the TypeScript-only `assets/statusline.sh` and
every Node file (the `is_node` patterns of `scripts/cutover/merge-rehearsal.sh`, since removed)
are removed:

```sh
git checkout main
git merge --allow-unrelated-histories --no-commit --no-ff -X theirs binary/main || true
git rm -q -f --ignore-unmatch -- assets/statusline.sh
git ls-files -z |
  grep -zE '(^|/)(package\.json|package-lock\.json|npm-shrinkwrap\.json|yarn\.lock|\.npmrc|\.nvmrc|\.node-version|pnpm-[^/]*\.(json|yaml)|tsconfig[^/]*\.(json|yaml)|vite\.config\.[^/]*|vitest\.config\.[^/]*|[^/]*\.(ts|mts|cts|tsx|mjs|cjs))$|(^|/)(dist|node_modules)/' |
  xargs -0 -r git rm -q -f --
test -z "$(git ls-files -u)" && echo ok
git commit -m "chore(cutover): merge agent-config-binary into agent-config (RIG-76)"
MERGE_SHA="$(git rev-parse HEAD)"
```

### 5. Rehearse with STRICT=1 and compare

The rehearsal (the script, since removed) redid the merge from the same two commits in a scratch
directory, pushed only to a local bare repository, and checked the tags, that no
Node file was left, the TypeScript 0.26 self-update rollback and the v0.26.0
one-liner. The real merge had to have its tree and parents:

```sh
RH="$(mktemp -d)"
STRICT=1 KEEP_WORK=1 WORK_DIR="$RH" GO_REPO="$PWD" GO_REF=refs/remotes/binary/main \
  scripts/cutover/merge-rehearsal.sh
test "$(git rev-parse 'HEAD^{tree}')" = "$(git -C "$RH/merged" rev-parse 'HEAD^{tree}')" && echo "ok: same tree"
test "$(git rev-parse HEAD^1) $(git rev-parse HEAD^2)" = "$TS_SHA $BIN_SHA" && echo "ok: parents"
```

The rehearsal had to end with `ok: cutover rehearsal passed`.

### 6. Push main, then tag v0.30.0 on the merge commit

```sh
git push --no-follow-tags origin main
git ls-remote --tags origin | awk '{print $2}' |
  grep -Ev '^refs/tags/v0\.26\.[0-9]+(\^\{\})?$' && echo "STOP: stray tag" || echo ok
git tag -a v0.30.0 -m v0.30.0 "$MERGE_SHA"
git push origin refs/tags/v0.30.0
git ls-remote --tags origin | awk '{print $2}' |
  grep -Ev '^refs/tags/(v0\.26\.[0-9]+|v0\.30\.0)(\^\{\})?$' && echo "STOP: stray tag" || echo ok
test "$(git ls-remote origin 'refs/tags/v0.30.0^{}' | cut -f1)" = "$MERGE_SHA" && echo ok
```

### 7. Release

Confirm the
[stable release prerequisites](#stable-release-prerequisites-on-agent-config),
then dispatch from `main` and follow the run:

```sh
AC=elvisgastelum/agent-config
gh run list -R "$AC" --workflow ci.yml --branch main --commit "$MERGE_SHA" --json status,conclusion,url
BEFORE="$(date -u -d '-1 minute' +%Y-%m-%dT%H:%M:%SZ)"
gh workflow run release.yml -R "$AC" --ref main -f tag=v0.30.0
RUN=""
for _ in $(seq 1 24); do
  sleep 5
  RUN="$(gh run list -R "$AC" --workflow release.yml --event workflow_dispatch --limit 1 \
    --json databaseId,createdAt --jq ".[] | select(.createdAt >= \"$BEFORE\") | .databaseId")"
  [ -n "$RUN" ] && break
done
[ -n "$RUN" ] && echo "run $RUN" || echo "STOP: no release run found"
gh run watch "$RUN" -R "$AC" --exit-status
gh release view v0.30.0 -R "$AC" --json body --jq .body > notes.md
printf '\n## Known limits\n\n- Windows: taking over a TypeScript install and rolling back have gaps (RIG-113); see https://github.com/elvisgastelum/agent-config/blob/main/docs/windows.md#known-limits\n' >> notes.md
gh release edit v0.30.0 -R "$AC" --notes-file notes.md
```

If the attest step did not run (for v0.30.0 the AUR step, since dropped, failed first), run the
attest-only dispatch in [Attesting a published release](#attesting-a-published-release).
Never re-dispatch the full release for a published tag.

### 8. Post-release checks (RIG-120)

```sh
D="$(mktemp -d)" && cd "$D"
gh release download v0.30.0 -R "$AC" -p 'agent-config_*' -p 'checksums.txt*' -p 'attestation.sigstore.json'
sha256sum --check --strict checksums.txt
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
for a in agent-config_*; do
  gh attestation verify "$a" -R "$AC" --signer-workflow "$AC/.github/workflows/release.yml"
done
# Sandboxed on purpose: with the owner's PATH, install.sh would take over the
# owner's own TypeScript install instead of installing into $D.
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh |
  env -i HOME="$D/home" PATH="$(dirname "$(command -v cosign)"):/usr/bin:/bin" \
  sh -s -- --require-signature --bin-dir "$D/home/.local/bin"
"$D/home/.local/bin/agi" --version
git ls-remote --tags "https://github.com/$AC.git"
```

`agi --version` prints `0.30.0`, and the tags are `v0.26.x` and `v0.30.0`
only. Then check that the Homebrew cask and the Scoop manifest
([Package managers](#package-managers)) show 0.30.0, record the run
in [Release runs](#release-runs), and archive (never delete)
agent-config-binary. The install tests of the published release are recorded
below.

#### Published v0.30.0 install tests (RIG-120)

The manual workflows were dispatched from branch `RIG-120/install-test-stable`
at commit `67d4017` on 2026-12-14, against the published v0.30.0: no snapshot,
no local release server, and no `--pre`. Each job asserts that `agi --version`
equals `0.30.0` exactly. The TypeScript take-over rows below came from
`handoff.yml` and the hand-off steps of `packages.yml`, both removed in RIG-160.
To run the install and package tests again:

```sh
gh workflow run install.yml -R elvisgastelum/agent-config -f source=published-stable -f version=0.30.0
gh workflow run packages.yml -R elvisgastelum/agent-config -f source=published -f version=0.30.0
```

| Channel | OS / shell | Result | Run |
| --- | --- | --- | --- |
| `install.sh` stable, signature required | `ubuntu-latest` | pass | [49383187133](https://github.com/elvisgastelum/agent-config/actions/runs/49383187133) |
| `install.sh` stable, signature required | `macos-latest` | pass | same run |
| `install.ps1` stable, signature required | `windows-latest`, PowerShell 7 and Windows PowerShell 5.1 | pass | same run |
| `install.sh`, sandboxed on a developer machine (Linux aarch64, cosign verified `checksums.txt`) | local | pass: installed 0.30.0 | n/a |
| Homebrew cask `elvisgastelum/tap/agent-config` | `macos-latest` | pass (install + `agi --version` + TypeScript 0.26 take-over) | [49383198759](https://github.com/elvisgastelum/agent-config/actions/runs/49383198759) |
| Scoop `elvisgastelum/agent-config` from the bucket `elvisgastelum/scoop-bucket` | `windows-latest` | pass (install + `agi --version` + TypeScript 0.26 take-over) | same run |
| TypeScript 0.26 take-over by `install.sh` stable | `ubuntu-latest`, `macos-latest` | pass | [49383193464](https://github.com/elvisgastelum/agent-config/actions/runs/49383193464) |
| TypeScript 0.26 take-over by `install.ps1` stable | `windows-latest` (pwsh 7 and PowerShell 5.1) | pass | same run |

The macOS Homebrew check was merged under RIG-72 without ever running on a
runner. It now runs against the stable release (the Homebrew row above). The
forced-failure rollback scenario stays on the snapshot ([install.md](install.md),
Tests). The macOS jobs sometimes sit without a runner and are cancelled after
15 minutes; re-run them.
