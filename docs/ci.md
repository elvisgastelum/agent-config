# CI

CI runs on a self-hosted GitHub Actions runner in the homelab. Releases run on
a second, dedicated self-hosted runner that no other workflow may use
([The runners](#the-runners)). The repository is public, so GitHub-hosted
runners (`ubuntu-latest`, `macos-latest`, `windows-latest`) are free and the
dispatched workflows may use them.

## What runs

[`.github/workflows/ci.yml`](../.github/workflows/ci.yml) runs on every pull
request, every push to `main`, `next`, `gueyp` or
`integration/docs-homepage-redesign` (temporary, for the guide website redesign
plan; removed when it merges into `main`), and by hand (`gh workflow run ci.yml
--ref <branch>`). Pull requests and pushes run only the job `test`, the
merge gate (RIG-160); nothing is a required check. Job `test`:

- `go vet ./...` and `go test ./...`, the merge gate (what `make test` runs).
  The hook timing test (`TestHookMedianRunTime`, a 30ms median bound) runs in
  a step of its own: beside the other test packages the runner's cores are
  contended and its median drifts past the bound. The step sets
  `AGI_TEST_HOOK_LIMIT: 60ms`, because this runner can exceed 30ms even then;
  everywhere else the bound stays 30ms.
- The browser tests of the guide website (`internal/guide/browsertest`) with a
  pinned Chrome, in steps after the hook timing test
  ([Chrome for the browser tests](#chrome-for-the-browser-tests)).
- A `make install` / `make uninstall` round trip into a temporary `PREFIX`,
  which also runs `agi --version` and `agent-config --version`.
- The pure-Go check and the cross-build of every release target (RIG-158).

`test` runs on `runs-on: [self-hosted, Linux, X64, homelab-lxc]`.
[`tools/release/config_test.go`](../tools/release/config_test.go)
(`TestCIWorkflowSelfHosted`) fails when a `ci.yml` job other than `windows` runs
anywhere else.

No other workflow runs on a pull request or a push. `ci.yml` job `windows`,
`parity.yml`, `install.yml` and `packages.yml` run only when dispatched by hand,
before a release. `guide-site.yml` runs after `release.yml` finished on `main`,
and by hand ([below](#the-guide-site)). `snapshot.yml` and `handoff.yml` were
removed in RIG-160.
`ci.yml`, `release.yml`, `install.yml`, `packages.yml`, `parity.yml` and
`guide-site.yml` are the only workflow files; `tools/release/config_test.go` pins
that set, and that `parity.yml`, `install.yml` and `packages.yml` trigger on
`workflow_dispatch` only. Dispatched jobs run on the homelab runner or on the GitHub-hosted labels
`ubuntu-latest`, `macos-latest` or `windows-latest`. The only jobs that run on
`windows-latest` are `ci.yml` `windows`, `install.yml` `snapshot-windows` and
`published-stable-windows`, and `packages.yml` `scoop` and `scoop-published`; no
other job may (`TestCIWorkflowWindowsJob`).
`release.yml` runs only when dispatched by
hand, and only on the dedicated release runner, `runs-on: [homelab-release]`
(`TestReleaseWorkflowSelfHosted`); no job in any other workflow may name that
label (`TestReleaseRunnerReserved`), so no pull request job can run on the
runner that holds the release signing identity
([Release](release.md#the-release-workflows)).

## Run by hand before a release

Dispatch these on the branch to release, with `gh workflow run <file> --ref
<branch>`:

- `ci.yml`, job `windows` (along with `test`), on GitHub-hosted `windows-latest`,
  with `bash` as the shell: `gh workflow run ci.yml --ref <branch>`. It runs
  only on `workflow_dispatch` (`TestCIWorkflowWindowsJob` pins the label, the
  `if` and the steps; `TestCIWorkflowSelfHosted` pins that it is the only job off
  the homelab runner). It runs:
  - `go vet ./...`;
  - `go test ./...` (RIG-109) except the hook timing test `TestHookMedianRunTime`
    (Linux runs it in a step of its own; it does not run on Windows), including
    the golden replay of `testdata/golden/windows` (`internal/golden`). A test that
    compares against Linux-recorded goldens normalizes path separators and file
    modes on Windows, or skips there with the remaining Windows gap as its reason;
  - the self-update swap test `TestWindowsSwapRunningExe` 20 times (RIG-65);
  - the doctor Windows checks tests `TestDoctorWindows*` in `internal/app`
    (git bash, RIG-107);
  - `TestInstallWindowsExe`, which runs `make install` with `OS=Windows_NT` and
    checks that `agi.exe` and the `.exe` aliases install (RIG-62).

  It then uploads the `golden-windows` artifact (kept 14 days): what `agi`
  produced on Windows, in the golden layout, for re-reviewing the Windows goldens
  in `testdata/golden/windows`. Find the run with `gh run list --workflow ci.yml
  --branch <branch> --event workflow_dispatch --limit 1` and download it with `gh
  run download <run-id> -n golden-windows -D <dir>`.
- `parity.yml`, job `go-test`, on `ubuntu-latest` and `macos-latest`
  (`gh workflow run parity.yml --ref <branch>`), the full Go suite (`go vet ./...`
  and `go test ./...`, the golden replays, content checks, TUI flows and the
  hook, delegate, macfix, selfupdate and start-up re-apply tests) for the Linux +
  macOS parity milestone. It skips the hook timing test, which `ci.yml` measures
  on the homelab runner.
- `install.yml` (`gh workflow run install.yml --ref <branch>`, which defaults to
  `source=snapshot`). Job `snapshot-linux` runs on the homelab runner and installs
  the snapshot served by the local release server pinned with `install.sh --pre
  --version <v>` and the stable rebuild with `install.sh --version <v>`. Job
  `snapshot-macos` runs the same checks on `macos-latest`.
- `install.yml`, job `snapshot-windows`, on `windows-latest` with `pwsh` as the
  default shell. It builds the snapshot and the stable rebuild, builds the release
  server, lints `install.ps1` and `tests/install-windows/` with PSScriptAnalyzer
  1.25.0, and runs `tests/install-windows/unit.ps1` and `e2e.ps1` under `pwsh` and
  under Windows PowerShell 5.1 (RIG-67). `e2e.ps1` starts the release servers
  itself and installs the pre and stable snapshots pinned with `-Version`.
- `install.yml`, jobs `snapshot-linux`, `snapshot-macos` and `snapshot-windows`
  also stage signed main-line releases (`TestStageSignedReleases`, a local trust
  root and a test cosign) and run `tests/install/tagforms.sh` or
  `tests/install-windows/tagforms.ps1`: the tag forms `0.30.1`, `0.31.0-dev.1`
  and `0.31.0-exp.1` install with `--require-signature`, `--version 0.30.0` pins
  an earlier main tag, and a gueyp-signed release is refused. `TestUpdateAndRestore`
  and `TestSwitchLinesAndRestore` then update a real `agi`, move one from the gueyp line to
  the main line and back, and restore each step.
- `packages.yml` (`gh workflow run packages.yml --ref <branch>`, which defaults to
  `source=snapshot`), job `homebrew`, the Homebrew cask install test. It builds an
  unsigned snapshot, serves it from the local release server, points the rendered
  cask at it, runs `brew install --cask` from a throwaway tap, then checks that
  `agi --version` works and that no `com.apple.quarantine` attribute is left on
  the installed `agi` binary.
- `packages.yml`, job `scoop`, on `windows-latest`, the Scoop install test. It
  builds an unsigned snapshot, installs Scoop with the official installer
  (`get.scoop.sh`, `-RunAsAdmin`), then runs `go test ./tests/packages/scoop/ -v
  -count=1 -scoop-install`, which serves `dist/` from the local release server,
  installs the rendered manifest file, runs `agi --version`, checks the launcher
  and `agi.target` (the `current` path), and checks that the launcher exits 2
  without a target.
- `packages.yml`, job `homebrew-published` and job `scoop-published`, the
  published-app tests (`gh workflow run packages.yml --ref <branch> -f
  source=published -f version=<x.y.z>`). `homebrew-published` runs on
  `macos-latest` and `scoop-published` on `windows-latest`; see
  [Install](install.md).

- `guide-site.yml` (`gh workflow run guide-site.yml --ref <branch>`), before a stable
  release: builds the website of the guide and runs EPUBCheck on its EPUBs. It
  publishes nothing ([The guide site](#the-guide-site)).

The TypeScript hand-off steps of `packages.yml`, the `TS_REF` install in CI and
`handoff.yml` (jobs `takeover`, `takeover-windows`, `published-takeover` and
`published-takeover-windows`) were removed in RIG-160. The hand-off Go tests
(`tests/packages/*/handoff_test.go` with `-handoff`, `tests/install/handoff`)
still exist and can be run locally. No `packages.yml` job needs the homelab
runner or a secret.

The `published-pre` job of `install.yml` (the newest published development release or a newer stable, on
`ubuntu-latest` and `macos-latest`) runs by hand:
`gh workflow run install.yml --ref <branch> -f source=published-pre`. The
`published-stable` jobs of `install.yml` (`-f source=published-stable -f
version=<x.y.z>`) and `homebrew-published` of `packages.yml` follow the same
rule. Windows builds from a clone, or installs with Scoop ([windows.md](windows.md)), and
every OS can install from a git clone with `make install`, which needs Go and git
([Build](build.md#make)).

## The guide site

[`guide-site.yml`](../.github/workflows/guide-site.yml) builds the website of the
guide for people and publishes it to GitHub Pages; [Release](release.md#the-guide-site)
says when. Every job runs on `ubuntu-latest`. To check a branch, run it by hand:

```sh
gh workflow run guide-site.yml --ref <branch>
```

That builds the site of the branch and runs EPUBCheck, pinned by version and
SHA-256, on its EPUBs, one per language. It publishes and uploads nothing. GitHub offers a workflow to
run by hand only once its file is on the default branch. The same two checks on your
computer, with Java:

```sh
go run ./tools/guidesite -out <new folder> -version test -date "$(git show -s --format=%cI HEAD)"
java -jar epubcheck.jar <new folder>/agi-guide.epub
java -jar epubcheck.jar <new folder>/agi-guide.es-MX.epub
```

The other trigger is `workflow_run`. It runs the file of `main` with the rights of
`main`, also when the run it follows came from a fork's pull request that carries a
workflow named `release`. So the first job goes on only after a successful
`workflow_dispatch` run on `main` of this repository, and no job uses a file or a
name from that run. The job that builds has only `contents: read`; the job that
publishes has `pages: write` and `id-token: write`, and runs no code of the
repository. `tools/release/guidesite_test.go` pins all of this and runs the scripts
that decide what gets published.

## The runners

| | PR runner | Release runner |
| --- | --- | --- |
| Runs | `ci.yml` job `test` on every pull request and push, and the dispatched `install.yml` job `snapshot-linux` (the macOS jobs run on GitHub-hosted `macos-latest`, and every Windows job (`ci.yml` `windows`, `install.yml` `snapshot-windows`, `packages.yml` `scoop`, and the published Windows jobs) on `windows-latest`, not here) | `release.yml` only |
| Runner name | `gh-runner-agent-config` | `gh-runner-agent-config-release` |
| Labels | `self-hosted`, `Linux`, `X64`, `homelab-lxc` | `homelab-release` only (registered with `--no-default-labels`) |
| Host | Unprivileged LXC container `101` on the Proxmox node `pve-3` | Unprivileged LXC container `116` on the Proxmox node `pve-3` (`192.168.1.53`) |
| OS | Debian 13 (`debian-13-standard_13.6-1_amd64`) | Debian 13 (`debian-13-standard_13.6-1_amd64`) |
| Resources | 4 cores, 8 GiB RAM, 2 GiB swap, 40 GiB rootfs on `local-lvm`; `nesting=1,keyctl=1`; starts at boot | 4 cores (`cpuunits 50`), 4 GiB RAM, 1 GiB swap, 20 GiB rootfs on `local-lvm`; `nesting=1`; starts at boot |
| Network | `192.168.1.101/24` on `vmbr0`, gateway and DNS `192.168.1.254` | `192.168.1.116/24`, gateway and DNS `192.168.1.254`; Proxmox firewall on (`firewall=1`) |
| Runner | actions/runner 2.338.2 (linux-x64) in `/home/runner/actions-runner`, user `runner` | actions/runner 2.338.2 (linux-x64) in `/home/runner/actions-runner`, user `runner` |
| Packages | `git`, `make`, `build-essential`, `curl`, `jq`, `gettext-base`, `unzip`, [Chrome's libraries](#chrome-libraries-on-the-pr-runner) and the runner's own dependencies | `git`, `curl`, `tar`, `jq`, `make`, `gettext-base`, `ca-certificates` and the runner's own dependencies |
| sudo | `runner` has passwordless sudo | none: `sudo` is not installed |
| Service | `actions.runner.elvisgastelum-agent-config-binary.gh-runner-agent-config.service` and `actions.runner.elvisgastelum-agent-config.gh-runner-agent-config.service` | `actions.runner.elvisgastelum-agent-config-binary.gh-runner-agent-config-release.service` and `actions.runner.elvisgastelum-agent-config.gh-runner-agent-config-release.service` |

A repository-level self-hosted runner belongs to exactly one repository, so each
runner is registered on both repositories: `agent-config-binary` now, and
`agent-config`, the target for stable releases. The `agent-config` registration
is a second actions/runner copy in `/home/runner/actions-runner-agent-config` in
the same container, with the same name and labels and its own service
(`actions.runner.elvisgastelum-agent-config.gh-runner-agent-config.service` and
`actions.runner.elvisgastelum-agent-config.gh-runner-agent-config-release.service`).
The `agent-config-binary` registrations stay until that repository is retired.

Go is not installed system-wide on either runner: jobs install the version in
`go.mod` with `actions/setup-go`, and its tool cache persists between runs.

Every other tool a job needs is installed by the workflow, pinned, never from
the container. `release.yml` installs Go (`actions/setup-go`), cosign
(`sigstore/cosign-installer`), GoReleaser (`goreleaser/goreleaser-action`) and
`gh` (a pinned `cli/cli` release archive checked against its SHA-256, unpacked
into `$RUNNER_TEMP`); it uses only `git`, `curl`, `tar`, `sha256sum` and
`envsubst` (Debian's `gettext-base`, which `sigstore/cosign-installer` runs) from
the container. `install.yml` installs Go and GoReleaser the same
way.

## Operating them

Run these from the Proxmox node `pve-3` (`pct enter 101` or `pct enter 116`
opens a shell in the container):

```sh
pct exec 101 -- systemctl status 'actions.runner.*'   # PR runner
pct exec 116 -- systemctl status 'actions.runner.*'   # release runner
pct exec 101 -- systemctl restart 'actions.runner.*'
pct exec 116 -- systemctl restart 'actions.runner.*'
```

`gh api repos/elvisgastelum/agent-config-binary/actions/runners` and
`gh api repos/elvisgastelum/agent-config/actions/runners` show whether each
runner is `online` and its labels on each repository.

To rebuild the PR runner, create a Debian LXC with the resources above, install
the packages, then install the latest
[actions/runner](https://github.com/actions/runner/releases) release as the
`runner` user, register it with a short-lived token, and install the service.
For `agent-config`, the owner first unpacks the same release into
`/home/runner/actions-runner-agent-config`, owned by `runner` (its dependencies
are already installed in the container). Set `repo` and `dir` once per
repository, with `repo=agent-config-binary` or `repo=agent-config`, then run:

```sh
repo=agent-config-binary   # or agent-config
dir=actions-runner         # or actions-runner-agent-config for agent-config
cd ~/$dir
token=$(gh api -X POST repos/elvisgastelum/$repo/actions/runners/registration-token -q .token)
./config.sh --unattended --url https://github.com/elvisgastelum/$repo \
  --token "$token" --name gh-runner-agent-config --labels homelab-lxc --work _work --replace
sudo ./svc.sh install runner && sudo ./svc.sh start
```

To rebuild the release runner, create a Debian LXC with the resources above and
install the packages, but not `sudo`. As root (from `pve-3`), unpack the latest
actions/runner release into `/home/runner/actions-runner`, owned by `runner`,
and install its dependencies. For `agent-config`, unpack the same release into
`/home/runner/actions-runner-agent-config` as well, owned by `runner` (its
dependencies are already installed in the container):

```sh
pct exec 116 -- bash -c 'cd /home/runner/actions-runner && ./bin/installdependencies.sh'
```

Get a short-lived registration token on an admin machine with `gh`, then
register the runner as `runner` with only the release label. Set `repo` and
`dir` once per repository (`repo=agent-config-binary` or `repo=agent-config`,
and `dir=actions-runner` or `dir=actions-runner-agent-config` for
`agent-config`), then run the block:

```sh
repo=agent-config-binary   # or agent-config
dir=actions-runner         # or actions-runner-agent-config for agent-config
token=$(gh api -X POST repos/elvisgastelum/$repo/actions/runners/registration-token -q .token)
# on pve-3, with repo, dir and token set to the same values:
pct exec 116 -- su - runner -c "cd ~/$dir && ./config.sh --unattended \
  --url https://github.com/elvisgastelum/$repo --token $token \
  --name gh-runner-agent-config-release \
  --labels homelab-release --no-default-labels --work _work --replace"
```

`runner` has no sudo, so install and start the service as root, from the same
`dir`:

```sh
pct exec 116 -- bash -c "cd /home/runner/$dir && ./svc.sh install runner && ./svc.sh start"
```

### Chrome libraries on the PR runner

The browser tests of the guide website run a downloaded Chrome on the PR
runner, with its sandbox on. The owner installed its shared libraries once, on
2026-12-31, from the `deb.deps` file of
[Chrome for Testing](https://googlechromelabs.github.io/chrome-for-testing/).
A workflow never installs them, and no test may pass `--no-sandbox`. No container
setting changed for the sandbox: it starts as `runner` with `nesting=1,keyctl=1`.

To install them again, for example on a rebuilt runner, run this on `pve-3`. It
ends with `sandbox-ok` in the page it prints; D-Bus errors before it are
harmless.

```sh
cat <<'SCRIPT' | pct exec 101 -- bash -s
set -eo pipefail
apt-get update </dev/null
apt-get install -y curl jq unzip </dev/null
d=$(mktemp -d); trap 'rm -rf "$d"' EXIT; cd "$d"
url=$(curl -fsSL https://googlechromelabs.github.io/chrome-for-testing/last-known-good-versions-with-downloads.json |
  jq -r '.channels.Stable.downloads.chrome[] | select(.platform=="linux64").url')
curl -fsSLO "$url"
unzip -q chrome-linux64.zip
while read -r p || [ -n "$p" ]; do apt-get satisfy -y --no-install-recommends "$p" </dev/null; done < chrome-linux64/deb.deps
chmod -R a+rX "$d"
su - runner -c "$d/chrome-linux64/chrome --headless --dump-dom 'data:text/html,sandbox-ok'" </dev/null
SCRIPT
```

The packages the first run added:

```
adwaita-icon-theme at-spi2-common dbus-user-session dconf-gsettings-backend
dconf-service fontconfig fontconfig-config fonts-liberation gtk-update-icon-cache
hicolor-icon-theme libasound2-data libasound2t64 libatk-bridge2.0-0t64
libatk1.0-0t64 libatspi2.0-0t64 libavahi-client3 libavahi-common-data
libavahi-common3 libcairo-gobject2 libcairo2 libcloudproviders0 libcolord2
libcups2t64 libdatrie1 libdconf1 libdeflate0 libdrm-amdgpu1 libdrm-common
libdrm-intel1 libdrm2 libepoxy0 libfontconfig1 libfreetype6 libfribidi0 libgbm1
libgdk-pixbuf-2.0-0 libgdk-pixbuf2.0-common libglib2.0-0t64 libgraphite2-3
libgtk-3-0t64 libgtk-3-common libharfbuzz0b libjbig0 libjpeg62-turbo liblcms2-2
liblerc4 libllvm19 libnspr4 libnss3 libpango-1.0-0 libpangocairo-1.0-0
libpangoft2-1.0-0 libpciaccess0 libpixman-1-0 libpng16-16t64 libsensors-config
libsensors5 libsharpyuv0 libthai-data libthai0 libtiff6 libvulkan1
libwayland-client0 libwayland-cursor0 libwayland-egl1 libwayland-server0 libwebp7
libx11-6 libx11-data libx11-xcb1 libxau6 libxcb-dri3-0 libxcb-present0
libxcb-randr0 libxcb-render0 libxcb-shm0 libxcb-sync1 libxcb-xfixes0 libxcb1
libxcomposite1 libxcursor1 libxdamage1 libxdmcp6 libxext6 libxfixes3 libxi6
libxinerama1 libxkbcommon0 libxrandr2 libxrender1 libxshmfence1 libz3-4
mesa-libgallium shared-mime-info xdg-utils xkb-data
```

### Chrome for the browser tests

`ci.yml` job `test` pins Chrome for Testing to version 159.0.8154.112
(`CHROME_VERSION`) and to its SHA-256 (`CHROME_SHA256`). The step "Download
Chrome" downloads the linux64 zip into the job's temporary folder on each run,
and checks it with SHA-256 before it is unpacked. Google publishes no SHA-256 for
the zip, so the value was computed from the download, whose MD5 matched the
`x-goog-hash` header of the storage server.

To update Chrome:

1. Take the version of the `Stable` channel from
   `last-known-good-versions-with-downloads.json` on the Chrome for Testing page.
2. Download the `linux64` zip of that version. Compare its MD5 (base64) with the
   `x-goog-hash` header of the storage server, and run `sha256sum` on it.
3. Change `CHROME_VERSION` and `CHROME_SHA256` in `ci.yml`, and the version in
   this section.
4. Compare `chrome-linux64/deb.deps` in the zip with the libraries installed on
   the runner, and install any that are missing as in the section above.

`AGI_TEST_CHROME` makes Chrome required. It is set only in the step "Browser
tests". Without it, the tests use a Chrome on `PATH` and skip when there is none
or it does not start. That is the case for local runs, `release.yml`,
`parity.yml` and the `windows` job. To run the tests locally:

```sh
AGI_TEST_CHROME=/path/to/chrome go test -count=1 ./internal/guide/browsertest
```

The sandbox stays on. If Chrome's sandbox cannot start, the step fails with
Chrome's own error; no test or workflow may skip it with a flag.

The axe-core script (4.14.1, MPL-2.0) is in
`internal/guide/browsertest/testdata/axe`. Only the tests use it.

### PR runner upkeep

On 2026-12-25 and 2026-12-28 job `test` died in `actions/setup-go` with
`No space left on device`, before any test ran: it was restoring about 3 GB of
Go cache over the module cache the runner already keeps. The jobs on this runner
(`ci.yml` `test`, `install.yml` `snapshot-linux`) now set `cache: false`, but the
module and build caches still grow on it.

When a job fails that way, check the free space on `pve-3`
(`pct exec 101 -- df -h /`). While no run is in progress, clean the caches as
`runner` in container `101`, with the cleanup commands in
[Release runner upkeep](#release-runner-upkeep), then rerun the job.

### Release runner upkeep

From 2026-12-19 00:37Z to about 18:48Z the release runner took no jobs, after a
run tried to restore about 2.5 GB of Go cache over its persistent module cache,
and release runs sat queued with no alert (ACG-83). `release.yml` now sets
`cache: false` on every `actions/setup-go` step, but the module and build caches
still grow on the runner.

Restart: the service commands above (`pct exec 116 -- systemctl status|restart
'actions.runner.*'`), or, as root, `./svc.sh status|stop|start` in
`/home/runner/actions-runner-agent-config` (the `agent-config` registration) or
`/home/runner/actions-runner` (`agent-config-binary`). Then check that the
runner's `status` is `online`:

```sh
gh api repos/elvisgastelum/agent-config/actions/runners -q '.runners[] | {name, status}'
```

Cache cleanup: on the release runner, as `runner`, with the Go that
`actions/setup-go` left in the runner's tool cache (Go is not installed
system-wide; on a default runner the tool cache is `_work/_tool/go` under the
runner directory). Read the cache paths first and clean the ones it prints:

```sh
go env GOMODCACHE GOCACHE   # where the caches are
go clean -modcache          # module cache
go clean -cache             # build cache
```

Run it when no release run is in progress, on a schedule (weekly) or when the
rootfs (20 GiB) passes a disk threshold, and right after a run fails on a cache
restore. The schedule and the threshold live on the host:
`<OPERATOR: cron entry or systemd timer, and disk threshold>` (pending, ACG-83).

Stuck run: a release run is stuck when it stays `queued` longer than
`<OPERATOR: N>` hours (a healthy run starts within minutes), or `in_progress`
past its job timeout (60 minutes for `goreleaser`, 20 for `attest-existing`).
A run `pending` behind another run of the same ref (the `release-<ref>`
concurrency group) is expected; a `queued` run points at the runner. List them
with:

```sh
gh run list --repo elvisgastelum/agent-config --workflow release.yml --status queued
gh run list --repo elvisgastelum/agent-config --workflow release.yml --status in_progress
```

Then check, in order: the runner is `online` (the `runners` API above), its
service is running, and the rootfs has free space (`pct exec 116 -- df -h /`).
Restart the service or clean the caches, and the queued runs start, possibly
out of commit order; a cancelled run is dispatched again
([The release workflows](release.md#the-release-workflows)). The
scheduled check or alert that runs these commands lives outside the repository:
`<OPERATOR: where the check runs and who it alerts>` (pending, ACG-83).

## Public repository risk

The repository is public, so a fork's pull request runs `ci.yml`
(job `test`, the only job a pull request runs) on the PR runner, whose tool cache persists
and whose `runner` user has passwordless sudo. Releases no longer share that
runner: `release.yml` runs only on the release runner, which no pull request
workflow targets, so state a pull request job leaves behind cannot reach a
release run. The release signing identity depends on the workflow file and the
ref it runs from, not on the runner ([Verify](verify.md)).

A fork's pull request can still edit a workflow's `runs-on` to target
`homelab-release`, and `TestReleaseRunnerReserved` only fails after the job
has run. The remaining control is Settings > Actions > General > "Approval for
running fork pull request workflows from contributors" set to "Require approval
for all external contributors" (already set): read a fork's changes before
approving its run, and never approve a fork run whose diff touches
`.github/workflows`. `agent-config` is public too, so the same setting, "Require
approval for all external contributors", must also be set on it.
