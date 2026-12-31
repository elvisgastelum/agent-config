# Convergence checklist

`gueyp` is merged into `main` in part 2 of the epic IPT-1. This page lists every feature of `gueyp`, with the one test or command that proves it on `main`, and the parts that are not merged. Compared: `origin/gueyp` at 7ee609b with the merge base 2b3407b.

## How to use it

- Stories IPT-10 to IPT-19 run the lines that name them on the merge branch `IPT-10/merge-gueyp` before they are done. IPT-20 ticked every line: each proof passed on Linux on the commit that merged into `main`, and RI-7, which needs PowerShell, in the snapshot-windows job of the install.yml run [51571820951](https://github.com/elvisgastelum/agent-config/actions/runs/51571820951). IPT-31 ran every proof again on Linux after both lines released v0.35.0, corrected the proofs whose tests had been renamed or replaced, and added [The two lines](#the-two-lines); RI-7 passed again in the install.yml run [51720224751](https://github.com/elvisgastelum/agent-config/actions/runs/51720224751).
- Run a proof from the repository root in a POSIX shell. A `go test` line that prints `no tests to run` is a failure: the test is gone.
- **To add** means `gueyp` has no test for the line, or its test asserts something that `main` decided differently. The named story adds the test under that name.
- **Kept from `main`** marks behaviour of `main` that the merge must not lose. Its test is on `main`, not on `gueyp`.
- Every other test exists on `gueyp` at the commit above. When a story renames or moves one, it updates the line.

The lines name one test per feature, not all 359 tests that `gueyp` added. This command prints the added tests that are missing from the current checkout:

```sh
tests() { git grep -hoE '^func Test[A-Za-z0-9_]+' "$@" -- '*_test.go' | sort -u; }
tests 2b3407b > /tmp/base; tests 7ee609b > /tmp/gueyp; tests > /tmp/here
comm -13 /tmp/base /tmp/gueyp | comm -23 - /tmp/here
```

After the merge it may print only these, each with its reason on this page:

- `TestGueypCodeIsGueypLine`, `TestStampedLineCannotLeaveGueyp`, `TestGueypCodeTrustsOnlyGueypIdentity`, `TestGueypCodeRejectsMainSignedBundle` (NM-2)
- `TestInstallKeepsGueypLine`, `TestBuildRefusesMainLine` (NM-2, NM-3)
- `TestReleaseWorkflowGueypVerify` (NM-7) and `TestInstallWorkflowGueypTagForms` (RI-8)
- `TestPRDAndSprintAreExperimental` (PRD-3, NM-9)
- `TestManualMigrationBails`, replaced by `TestNoManualMigration` (ST-26)
- `TestLineIdentityMatrix`, `TestMainBuildRejectsGueypRelease` and `TestGueypBuildRejectsMainRelease`, replaced by `TestTargetLineMatrix` (LC-18 to LC-20)
- The tests of what parts 4 and 5 of the epic took away or replaced: the `--figma-*` flags, writing `products.json` and the company remote (PJ-6 to PJ-8, PC-3), the tally from tracker JSON (SP-3 to SP-14), and commits, pushes and the Kaneo section in `/prd` and `/sprint` (PG-10, PG-12, ST-3, ST-5, ST-15, ST-16)

## Features

### products.json

Note: agi no longer writes `products.json`, and the products of a team are in its plan repo. The items below record the earlier contract, or what replaced it when their story is IPT-65 or IPT-71; [products.md](products.md) has the current one.

`products.json` holds where each product keeps its PRDs and where the company keeps its sprint pages. Contract: `docs/products.md` on `gueyp`.

- [x] **PJ-1** A valid `products.json` v1 loads with its products and company.
  - Evidence: `internal/products/products.go`
  - Proof: `go test ./internal/products -run '^TestLoadValid$'`
  - Story: IPT-10
- [x] **PJ-2** A broken file is refused with its exact error: bad JSON, unsupported version, duplicate id, and any unknown key.
  - Evidence: `docs/products.md`, Validation
  - Proof: `go test ./internal/products -run '^TestLoadErrors$'`
  - Story: IPT-10
- [x] **PJ-3** A missing file means no products and no company, and reading creates nothing.
  - Evidence: `docs/products.md`, File location
  - Proof: `go test ./internal/products -run '^TestLoadMissingFileIsEmpty$'`
  - Story: IPT-10
- [x] **PJ-4** The file sits next to `config.json`.
  - Evidence: `docs/products.md`, File location
  - Proof: `go test ./internal/products -run '^TestDefaultPath$'`
  - Story: IPT-10
- [x] **PJ-5** Ids, paths, URL templates and `saas_default` are checked by one set of rules, for the file and for flags.
  - Evidence: `docs/products.md`, Value rules
  - Proof: `go test ./internal/products -run '^TestValidators$'`
  - Story: IPT-10
- [x] **PJ-6** agi no longer writes `products.json`: the products are in `plan-repo.json`, where unset keys are left out and a second run changes nothing.
  - Evidence: `internal/planrepo/movepages.go`
  - Proof: `go test ./internal/planrepo -run '^TestAddProducts$'`
  - Story: IPT-71
- [x] **PJ-7** Moving the products leaves the folder of `products.json` as it was, and a dry run changes nothing at all.
  - Evidence: `docs/plan-repo-moving.md`, Moving old PRDs and sprint pages
  - Proof: `go test ./internal/cli -run '^TestPlanMovePages$'`
  - Story: IPT-71
- [x] **PJ-8** A URL with `&` reaches `plan-repo.json` as is, not escaped.
  - Evidence: `internal/planrepo/movepages.go`
  - Proof: `go test ./internal/planrepo -run '^TestAddProducts$'`
  - Story: IPT-71
- [x] **PJ-9** A product's `prd_remote` loads and is validated; the `prd_remote` cases of PG-1 prove that pushes go only there.
  - Evidence: `docs/products.md`, `products[]`
  - Proof: `go test ./internal/products -run '^TestLoadPRDRemote$'`
  - Story: IPT-10
- [x] **PJ-10** The company `remote` loads and is validated; the company cases of PG-2 prove that pushes go only there.
  - Evidence: `docs/products.md`, `company`
  - Proof: `go test ./internal/products -run '^TestLoadCompanyRemote$'`
  - Story: IPT-10
- [x] **PJ-11** The https, ssh and scp forms of one remote count as the same remote.
  - Evidence: `docs/products.md`, Remote URL comparison
  - Proof: `go test ./internal/products -run '^TestRemoteKey$'`
  - Story: IPT-10
- [x] **PJ-12** A remote with credentials in it, or a local path, is refused.
  - Evidence: `docs/products.md`, Value rules
  - Proof: `go test ./internal/products -run '^TestValidatePRDRemote$'`
  - Story: IPT-10
- [x] **PJ-13** A Windows drive path is never read as a remote host.
  - Evidence: `internal/products/remote.go`
  - Proof: `go test ./internal/products -run '^TestRemoteKeyWindowsDrive$'`
  - Story: IPT-10

### products and company commands

- [x] **PC-1** `agi run products list|add|set|remove` and `agi run company show|set` print, write and fail as documented.
  - Evidence: `docs/products.md`, Commands; `testdata/golden/products`
  - Proof: `go test ./internal/cli -run '^TestProductsGolden$'`
  - Story: IPT-10
- [x] **PC-2** Other commands refuse the products and company flags with a clear message.
  - Evidence: `internal/cli/preflight.go`
  - Proof: `go test ./internal/cli -run '^TestOtherCommandsRefuseTheProductsFlags$'`
  - Story: IPT-10
- [x] **PC-3** `agi run company set` is gone; it exits 2 and names what replaced it.
  - Evidence: `docs/products.md`; `testdata/golden/products`
  - Proof: `go test ./internal/cli -run '^TestProductsGolden$'`
  - Story: IPT-65
- [x] **PC-4** `--remote` is refused on every other command, `agi run fix-claude-code` included.
  - Evidence: `internal/cli/company_remote_test.go`
  - Proof: `go test ./internal/cli -run '^TestCompanyRemoteFlagRefused$'`
  - Story: IPT-65
- [x] **PC-5** `agi run products list --json` prints this machine's `design_root` when it is set.
  - Evidence: `docs/products.md`, agi run products list
  - Proof: `go test ./internal/cli -run '^TestProductsListJSONDesignRoot$'`
  - Story: IPT-10

### prd

`/prd` interviews the user and writes PRDs; `agi run prd` is its mechanical half. Docs: `docs/prd.md`, `docs/prd-check.md`, `docs/prd-scan.md`, `docs/prd-template.md` on `gueyp`.

- [x] **PRD-1** The prd item installs its action and its guard for the user.
  - Evidence: `internal/items/prd`
  - Proof: `go test ./internal/items/prd -run '^TestInstall$'`
  - Story: IPT-18
- [x] **PRD-2** The prd item installs in one repository.
  - Evidence: `internal/items/prd`
  - Proof: `go test ./internal/items/prd -run '^TestInstallProject$'`
  - Story: IPT-18
- [x] **PRD-3** A stable build lists prd and sprint. This replaces the `gueyp` test `TestPRDAndSprintAreExperimental` (`internal/items/all`), which asserts that stable hides them: on `main` both items set no maturity, so they are stable.
  - Evidence: epic decision D942700954954428054
  - Proof: `go test ./internal/items/all -run '^TestPRDAndSprintAreStable$'`
  - Story: IPT-18
- [x] **PRD-4** prd and sprint install and uninstall at user and project scope and leave `agi status` as it was.
  - Evidence: done-when of IPT-18
  - Proof: `go test ./internal/items/all -run '^TestPRDAndSprintUninstallCleanly$'`
  - Story: IPT-18
- [x] **PRD-5** `agi run prd id <product>` prints the next free PRD id.
  - Evidence: `docs/prd.md`, agi run prd id
  - Proof: `go test ./internal/cli -run '^TestPrdID$'`
  - Story: IPT-18
- [x] **PRD-6** A gap in the numbering is never filled, so an id is never reused.
  - Evidence: `docs/prd.md`, agi run prd id
  - Proof: `go test ./internal/prd -run '^TestNextIDGapNotFilled$'`
  - Story: IPT-18
- [x] **PRD-7** Two PRDs with one id are an error that names both files.
  - Evidence: `docs/prd.md`, agi run prd id
  - Proof: `go test ./internal/cli -run '^TestPrdIDDuplicate$'`
  - Story: IPT-18
- [x] **PRD-8** A product whose id starts with another product's id keeps its own numbering.
  - Evidence: `internal/prd/id.go`
  - Proof: `go test ./internal/prd -run '^TestNextIDSkipsLongerPrefixProduct$'`
  - Story: IPT-18
- [x] **PRD-9** `agi run prd find <id|url>` prints the local file of a PRD.
  - Evidence: `docs/prd.md`, agi run prd find
  - Proof: `go test ./internal/cli -run '^TestPrdFind$'`
  - Story: IPT-18
- [x] **PRD-10** A public PRD URL, trailing slash included, resolves to its file.
  - Evidence: `docs/prd.md`, agi run prd find
  - Proof: `go test ./internal/prd -run '^TestFindByURL$'`
  - Story: IPT-18
- [x] **PRD-11** `agi run prd find` finds the file of a URL without the network: a host that does not exist still works.
  - Evidence: `docs/prd.md`
  - Proof: `go test ./internal/prd -run '^TestFindByURLProductPlaceholderNoNetwork$'`
  - Story: IPT-18
- [x] **PRD-12** PRD frontmatter with CRLF line ends still reads.
  - Evidence: `internal/prd/frontmatter.go`
  - Proof: `go test ./internal/prd -run '^TestParseFrontmatterCRLF$'`
  - Story: IPT-18
- [x] **PRD-13** `agi run prd check <file>` passes a ready PRD.
  - Evidence: `docs/prd-check.md`
  - Proof: `go test ./internal/cli -run '^TestPrdCheckReady$'`
  - Story: IPT-18
- [x] **PRD-14** `agi run prd check` names file and line of every reason a PRD is not ready.
  - Evidence: `docs/prd-check.md`, The checks
  - Proof: `go test ./internal/cli -run '^TestPrdCheckFailures$'`
  - Story: IPT-18
- [x] **PRD-15** Text left over from the template counts as empty in `agi run prd check`.
  - Evidence: `docs/prd-check.md`, Sections
  - Proof: `go test ./internal/prd -run '^TestCheckFixtures$/^out-of-scope-guide'`
  - Story: IPT-18
- [x] **PRD-16** `agi run prd scan` finds each kind of secret and exits 1.
  - Evidence: `docs/prd-scan.md`, Patterns
  - Proof: `go test ./internal/cli -run '^TestPrdScanKinds$'`
  - Story: IPT-18
- [x] **PRD-17** `agi run prd scan` never prints the secret it found.
  - Evidence: `docs/prd-scan.md`
  - Proof: `go test ./internal/prd -run '^TestScanNeverIncludesSecret$'`
  - Story: IPT-18
- [x] **PRD-18** Placeholder values such as `<your key>` pass `agi run prd scan`.
  - Evidence: `docs/prd-scan.md`, Placeholder exemption
  - Proof: `go test ./internal/prd -run '^TestScanPlaceholders$'`
  - Story: IPT-18
- [x] **PRD-19** A wrong `agi run prd` call fails with a usage message and exit code 2.
  - Evidence: `internal/cli/prd.go`
  - Proof: `go test ./internal/cli -run '^TestPrdUsageErrors$'`
  - Story: IPT-18

### sprint

`/sprint` plans, reports and closes a sprint; `agi run sprint` is its mechanical half. Docs: `docs/sprint.md` on `gueyp`.

Note: `/sprint` now works on the plan repo, and its tally no longer reads tracker JSON. The items below record the earlier contract, or what replaced it when their story is IPT-70; [sprint.md](sprint.md) has the current one.

- [x] **SP-1** The sprint item installs its action for the user.
  - Evidence: `internal/items/sprint`
  - Proof: `go test ./internal/items/sprint -run '^TestInstall$'`
  - Story: IPT-18
- [x] **SP-2** The sprint item installs in one repository.
  - Evidence: `internal/items/sprint`
  - Proof: `go test ./internal/items/sprint -run '^TestInstallProject$'`
  - Story: IPT-18
- [x] **SP-3** `agi run sprint next` prints the next sprint label and the mean of the last three velocities.
  - Evidence: `docs/sprint.md`
  - Proof: `go test ./internal/cli -run '^TestSprintNextWithCapacity$'`
  - Story: IPT-70
- [x] **SP-4** With fewer than three closed sprints, `agi run sprint next` asks for an estimate.
  - Evidence: `docs/sprint.md`
  - Proof: `go test ./internal/cli -run '^TestSprintFlow$'`
  - Story: IPT-70
- [x] **SP-5** Numbering restarts at 01 each year.
  - Evidence: `docs/sprint.md`, agi run sprint next
  - Proof: `go test ./internal/sprint -run '^TestNext$'`
  - Story: IPT-18
- [x] **SP-6** Only pages before the new label count for capacity.
  - Evidence: `docs/sprint.md`
  - Proof: `go test ./internal/sprint -run '^TestNext$'`
  - Story: IPT-70
- [x] **SP-7** `agi run sprint` in a repository without a plan repo exits 2 and names the command that connects one.
  - Evidence: `docs/sprint.md`
  - Proof: `go test ./internal/cli -run '^TestSprintNotConnected$'`
  - Story: IPT-70
- [x] **SP-8** `agi run sprint tally --json` adds up the points of a sprint from the tickets of the plan repo.
  - Evidence: `docs/sprint.md`; `testdata/golden/sprint/tally`
  - Proof: `go test ./internal/cli -run '^TestSprintFlow$'`
  - Story: IPT-70
- [x] **SP-9** The tickets of cancelled plans are left out, and a plan that agi cannot read in full is named.
  - Evidence: `docs/sprint.md`
  - Proof: `go test ./internal/sprint -run '^TestTally$'`
  - Story: IPT-70
- [x] **SP-10** A ticket that was done after the sprint ended counts as late, not as done.
  - Evidence: `docs/sprint.md`
  - Proof: `go test ./internal/sprint -run '^TestTally$'`
  - Story: IPT-70
- [x] **SP-11** The tally ignores what is on stdin.
  - Evidence: `docs/sprint.md`
  - Proof: `go test ./internal/cli -run '^TestSprintFlow$'`
  - Story: IPT-70
- [x] **SP-12** A sprint label that is not valid fails with the reason and prints nothing on stdout.
  - Evidence: `docs/sprint.md`
  - Proof: `go test ./internal/cli -run '^TestSprintUsageErrors$'`
  - Story: IPT-70
- [x] **SP-13** A tally works without a page of the sprint, and no ticket is late then.
  - Evidence: `docs/sprint.md`
  - Proof: `go test ./internal/sprint -run '^TestTally$'`
  - Story: IPT-70
- [x] **SP-14** The tally gives the same bytes on another day.
  - Evidence: `docs/sprint.md`
  - Proof: `go test ./internal/cli -run '^TestSprintFlow$'`
  - Story: IPT-70
- [x] **SP-15** A sprint page written from the template reads back with its velocity.
  - Evidence: `content/sprint/templates/sprint.md.tmpl`
  - Proof: `go test ./internal/items/sprint -run '^TestPageFrontmatterRoundTrip$'`
  - Story: IPT-18

### prd-guard and sprint-guard

Claude Code hooks that hold a `/prd` or `/sprint` run to its own files. Docs: `docs/prd-guard.md`, `docs/sprint-guard.md` on `gueyp`. The replay tests run every case of `testdata/hooks/prd-guard.json` and `testdata/hooks/sprint-guard.json` through `agi run hook`.

Note: `/prd` and `/sprint` now write only in the plan repo and run no git write. The items below record the earlier boundary, or what replaced it when their story is IPT-65; [prd-guard.md](prd-guard.md) and [sprint-guard.md](sprint-guard.md) have the current one.

- [x] **PG-1** `/prd` can write only inside a PRD checkout that has an `origin`; every other write, every command off its allow-list and every sub-agent that can write is denied with the reason.
  - Evidence: `docs/prd-guard.md`, What it allows
  - Proof: `go test ./internal/cli -run '^TestHookReplaysPRDGuard$'`
  - Story: IPT-13
- [x] **PG-2** `/sprint` can write only the sprint pages, the roadmap and PRD files.
  - Evidence: `docs/sprint-guard.md`, What it allows
  - Proof: `go test ./internal/cli -run '^TestHookReplaysSprintGuard$'`
  - Story: IPT-13
- [x] **PG-3** prd-guard works only while `/prd` is the last action the user typed, and `/compact` does not end it.
  - Evidence: `docs/prd-guard.md`, When it is active
  - Proof: `go test ./internal/hooks/prdguard -run '^TestPRDActive$'`
  - Story: IPT-13
- [x] **PG-4** sprint-guard works only while `/sprint` is the last action the user typed.
  - Evidence: `docs/sprint-guard.md`, When it is active
  - Proof: `go test ./internal/hooks/sprintguard -run '^TestSprintActive$'`
  - Story: IPT-13
- [x] **PG-5** Only a command the user typed counts; a command tag inside other text or a model's Skill call changes nothing.
  - Evidence: `internal/hooks/planningguard/recent.go`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestMostRecentAction$'`
  - Story: IPT-13
- [x] **PG-6** The list of maintenance commands in the prd-guard doc matches the code.
  - Evidence: `docs/prd-guard.md`
  - Proof: `go test ./internal/hooks/prdguard -run '^TestMaintenanceDocumented$'`
  - Story: IPT-13
- [x] **PG-7** The list of maintenance commands in the sprint-guard doc matches the code.
  - Evidence: `docs/sprint-guard.md`
  - Proof: `go test ./internal/hooks/sprintguard -run '^TestMaintenanceDocumented$'`
  - Story: IPT-13
- [x] **PG-8** A PRD push goes only to `origin`, without force or delete.
  - Evidence: `docs/prd-guard.md`, Push rule
  - Proof: `go test ./internal/cli -run '^TestHookReplaysPRDGuard$'`
  - Story: IPT-13
- [x] **PG-9** A sprint push goes only to `origin`, without force or delete.
  - Evidence: `docs/sprint-guard.md`, Push rule
  - Proof: `go test ./internal/cli -run '^TestHookReplaysSprintGuard$'`
  - Story: IPT-13
- [x] **PG-10** A `/prd` run cannot commit, push or pull in the plan repo: agi does that.
  - Evidence: `docs/prd-guard.md`
  - Proof: `go test ./internal/hooks/prdguard -run '^TestGitOnlyReads$'`
  - Story: IPT-65
- [x] **PG-11** A denied push does not show the credential in the URL of `origin`.
  - Evidence: `internal/hooks/planningguard/owners.go`
  - Proof: `go test ./internal/cli -run '^TestHookReplaysPRDGuard$/^prd_remote_mismatch_unsupported_origin'`
  - Story: IPT-13
- [x] **PG-12** A `/prd` run works only on the plan repo that the last commit of a connected repository names.
  - Evidence: `docs/prd-guard.md`
  - Proof: `go test ./internal/hooks/prdguard -run '^TestCommittedPlanRepo$'`
  - Story: IPT-65
- [x] **PG-13** `/prd` cannot write a file into `.git/hooks`.
  - Evidence: `docs/prd-guard.md`, What it allows
  - Proof: `go test ./internal/cli -run '^TestHookReplaysPRDGuard$/^write_into_.git_hooks'`
  - Story: IPT-13
- [x] **PG-14** A git write runs in a call of its own under `/prd`.
  - Evidence: `docs/prd-guard.md`, What it denies
  - Proof: `go test ./internal/cli -run '^TestHookReplaysPRDGuard$/^prd_scan_and_commit_in_one_call'`
  - Story: IPT-13
- [x] **PG-15** A git write runs in a call of its own under `/sprint`.
  - Evidence: `docs/sprint-guard.md`, What it denies
  - Proof: `go test ./internal/cli -run '^TestHookReplaysSprintGuard$/^deny_git_write_sharing_command_with_agent-config'`
  - Story: IPT-13
- [x] **PG-16** The prd item writes the prd-guard hook entry for Claude.
  - Evidence: `internal/items/prd/testdata/claude`
  - Proof: `go test ./internal/items/prd -run '^TestGoldenHook$'`
  - Story: IPT-18
- [x] **PG-17** OpenCode, Codex and Pi get no prd-guard hook.
  - Evidence: `docs/prd-guard.md`
  - Proof: `go test ./internal/items/prd -run '^TestOtherRuntimesHaveNoHook$'`
  - Story: IPT-18
- [x] **PG-18** The sprint item writes the sprint-guard hook entry for Claude.
  - Evidence: `internal/items/sprint/testdata/claude`
  - Proof: `go test ./internal/items/sprint -run '^TestGoldenHook$'`
  - Story: IPT-18
- [x] **PG-19** OpenCode, Codex and Pi get no sprint-guard hook.
  - Evidence: `docs/sprint-guard.md`
  - Proof: `go test ./internal/items/sprint -run '^TestOtherRuntimesHaveNoHook$'`
  - Story: IPT-18

### Guard policy

While `/planning` runs, Bash is held to an allow-list instead of a block-list. Doc: `docs/planning-guard.md` on `gueyp`. The hardening fixes (ACG-51 to ACG-54, ACG-82) are cases of `testdata/hooks/planning-guard-allowlist.json`; the subtest names below come from it.

- [x] **GP-1** Only listed commands run while planning, and writes stay under `.plans/`.
  - Evidence: `docs/planning-guard.md`, Bash allow-list
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAllowListProbes$'`
  - Story: IPT-13
- [x] **GP-2** **Kept from `main`:** `/planning` can still run `agi run query`, `agi run plan new`, `agi run plan import`, `agi run plan export` and `agi run plan progress`, in the plain form of `docs/planning-guard.md`. `agi run plan publish`, an `--out` outside `.plans/` and a `--project` of another checkout stay denied, also after `--version`.
  - Evidence: `internal/hooks/planningguard` on `main`
  - Proof: `go test ./internal/hooks/planningguard -run '^(TestAgiCommands|TestGrammarMatchesShell)$'`
  - Story: IPT-13
- [x] **GP-3** **Kept from `main`:** `agi run query`, `agi run plan new`, `agi run plan export` and `agi run plan progress` pass through `agi run hook planning-guard`; GP-2 alone covers `agi run plan import`.
  - Evidence: `internal/cli/hook_planningguard_test.go` on `main`
  - Proof: `go test ./internal/cli -run '^TestHookPlanningGuardAgiCommands$'`
  - Story: IPT-13
- [x] **GP-4** **Kept from `main`:** the same rules hold for Windows spellings of `agi`.
  - Evidence: `internal/hooks/planningguard` on `main`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAgiCommandsWindows$'`
  - Story: IPT-13
- [x] **GP-5** Commands run by path, wrappers, assignments and names the guard cannot know are refused.
  - Evidence: `internal/hooks/planningguard/allowlist.go`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAllowListCheck$'`
  - Story: IPT-13
- [x] **GP-6** A shell comment is denied, because a quote in it can hide a command.
  - Evidence: `docs/planning-guard.md`; subtests `comment …`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAllowListProbes$/^comment'`
  - Story: IPT-13
- [x] **GP-7** `$'...'` quoting is denied, also when a line continuation splits it.
  - Evidence: `docs/planning-guard.md`; subtests `ansi …`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAllowListProbes$/^ansi'`
  - Story: IPT-13
- [x] **GP-8** zsh subscripts that run code as arithmetic are denied.
  - Evidence: `docs/planning-guard.md`; subtests `subscript …`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAllowListProbes$/^subscript'`
  - Story: IPT-13
- [x] **GP-9** The zsh history modifier `:F`, which runs code as arithmetic, is denied.
  - Evidence: `docs/planning-guard.md`; subtests `modifier …`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAllowListProbes$/^modifier'`
  - Story: IPT-13
- [x] **GP-10** zsh glob qualifiers are denied.
  - Evidence: `docs/planning-guard.md`; subtests `glob …`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAllowListProbes$/^glob'`
  - Story: IPT-13
- [x] **GP-11** `printf` formats that evaluate their arguments are denied.
  - Evidence: `docs/planning-guard.md`; subtests `printf …`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAllowListProbes$/^printf'`
  - Story: IPT-13
- [x] **GP-12** `test` and `[` refuse arithmetic operators and variable operands.
  - Evidence: `docs/planning-guard.md`; subtests `test …` and `[ …`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAllowListProbes$/^(test|\[)'`
  - Story: IPT-13
- [x] **GP-13** `cp` cannot make a link that leads later writes outside `.plans/`.
  - Evidence: `docs/planning-guard.md`; subtests `cp …`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAllowListProbes$/^cp'`
  - Story: IPT-13
- [x] **GP-14** A line continuation cannot hide a path outside `.plans/`.
  - Evidence: `docs/planning-guard.md`; subtests `line_continuation …`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAllowListProbes$/^line_continuation'`
  - Story: IPT-13
- [x] **GP-15** An unquoted carriage return cannot split a path the guard reads as one.
  - Evidence: `docs/planning-guard.md`; subtests `carriage_return …`
  - Proof: `go test ./internal/hooks/planningguard -run '^TestAllowListProbes$/^carriage_return'`
  - Story: IPT-13
- [x] **GP-16** A `/prd` or `/sprint` the user types ends planning-guard, and a later `/planning` turns it back on.
  - Evidence: `docs/planning-guard.md`, When it is active
  - Proof: `go test ./internal/hooks/planningguard -run '^TestPlanningFollowsMostRecentAction$'`
  - Story: IPT-13
- [x] **GP-17** A model's Skill call of prd or sprint during `/planning` leaves planning-guard on.
  - Evidence: `docs/planning-guard.md`, When it is active
  - Proof: `go test ./internal/hooks/planningguard -run '^TestPRDSprintGuardsDuringPlanning$'`
  - Story: IPT-13
- [x] **GP-18** Every inline `git …`, `agent-config …` and `agi …` command in the `/prd`, `/sprint`, `/planning` and planner agent texts passes its own guard, except the exemptions the test lists.
  - Evidence: `internal/cli/hook_action_replay_test.go`
  - Proof: `go test ./internal/cli -run '^TestActionTemplateCommandsPassGuards$'`
  - Story: IPT-13
- [x] **GP-19** brief-guard denies a copy hidden by a comment, by quoting or beside an expansion.
  - Evidence: `internal/hooks/briefguard/briefguard.go`
  - Proof: `go test ./internal/hooks/briefguard -run '^TestHiddenCopyDenied$'`
  - Story: IPT-13

### Lines and channels

A line is `main` or `gueyp`; a channel is stable, development or experimental. Docs: `docs/release.md` (Channels and lines), `docs/install.md` and `docs/verify.md` on `gueyp`.

- [x] **LC-1** A binary knows its release line, and an unknown stamp means `main`.
  - Evidence: `internal/version/version.go`
  - Proof: `go test ./internal/version -run '^TestReleaseLine$'`
  - Story: IPT-12
- [x] **LC-2** A build of `main` reports the main line. `gueyp` removed this test with ACG-32; bring back the one of commit f6b332d.
  - Evidence: `internal/version/version_test.go` at f6b332d
  - Proof (**to add**): `go test ./internal/version -run '^TestDefaultLineIsMain$'`
  - Story: IPT-12
- [x] **LC-3** Every tag form maps to one line and channel, and other forms to none.
  - Evidence: `internal/version/channel.go`
  - Proof: `go test ./internal/version -run '^TestClassify$'`
  - Story: IPT-12
- [x] **LC-4** A build knows its own channel; an untagged build counts as experimental.
  - Evidence: `internal/version/channel.go`
  - Proof: `go test ./internal/version -run '^TestCurrentChannel$'`
  - Story: IPT-12
- [x] **LC-5** The version text does not change with the line.
  - Evidence: `internal/version/version.go`
  - Proof: `go test ./internal/version -run '^TestStringUnaffectedByLine$'`
  - Story: IPT-12
- [x] **LC-6** The install hint names the `install.sh` of the binary's own line.
  - Evidence: `internal/version/install.go`
  - Proof: `go test ./internal/version -run '^TestInstallCommandPerLine$'`
  - Story: IPT-12
- [x] **LC-7** The hook shim and doctor print the install command of the binary's line.
  - Evidence: `internal/hookcmd`
  - Proof: `go test ./internal/hookcmd -run '^TestInstallHintPerLine$'`
  - Story: IPT-12
- [x] **LC-8** An install of unknown origin gets the upgrade command of its line.
  - Evidence: `internal/selfupdate/channel.go`
  - Proof: `go test ./internal/selfupdate -run '^TestUnknownInstallUpgradeCommandPerLine$'`
  - Story: IPT-12
- [x] **LC-9** Self-update picks the newest release of its own line and channel only.
  - Evidence: `internal/selfupdate/source_channel.go`
  - Proof: `go test ./internal/selfupdate -run '^TestResolveByLineAndChannel$'`
  - Story: IPT-12
- [x] **LC-10** The gueyp line follows only gueyp tags.
  - Evidence: `internal/selfupdate/source_channel.go`
  - Proof: `go test ./internal/selfupdate -run '^TestGueypLineFollowsGueypTags$'`
  - Story: IPT-12
- [x] **LC-11** `agi self-update --channel <name>` and `--pre` choose the channel.
  - Evidence: `docs/install.md`; `internal/cli/selfupdate.go`
  - Proof: `go test ./internal/cli -run '^TestSelfUpdateChannelFromFlags$'`
  - Story: IPT-12
- [x] **LC-12** An unknown channel name is refused.
  - Evidence: `internal/selfupdate/selfupdate.go`
  - Proof: `go test ./internal/selfupdate -run '^TestUnknownChannelOption$'`
  - Story: IPT-12
- [x] **LC-13** An install can switch to the experimental channel and stays on it.
  - Evidence: `internal/selfupdate/receipt.go`
  - Proof: `go test ./internal/selfupdate -run '^TestChannelSwitchToExperimental$'`
  - Story: IPT-12
- [x] **LC-14** The receipt written by a new binary still reads in an old one.
  - Evidence: `internal/selfupdate/receipt.go`
  - Proof: `go test ./internal/selfupdate -run '^TestNewReceiptReadByOldParser$'`
  - Story: IPT-12
- [x] **LC-15** A receipt from before channel names still reads.
  - Evidence: `internal/selfupdate/receipt.go`
  - Proof: `go test ./internal/selfupdate -run '^TestOldReceiptReadByNewParser$'`
  - Story: IPT-12
- [x] **LC-16** An untagged development build does not try to update itself.
  - Evidence: `internal/selfupdate/selfupdate.go`
  - Proof: `go test ./internal/selfupdate -run '^TestUntaggedDevelopmentBuildCannotSelfUpdate$'`
  - Story: IPT-12
- [x] **LC-17** Pre-releases come only from agent-config, no longer from the archived repository.
  - Evidence: `internal/selfupdate/source.go`
  - Proof: `go test ./internal/selfupdate -run '^TestDevelopmentIgnoresArchivedRepoAndOtherPrereleases$'`
  - Story: IPT-12
- [x] **LC-18** Each line trusts only its own signers.
  - Evidence: `docs/verify.md`
  - Proof: `go test ./internal/verify -run '^TestTargetLineMatrix$'`
  - Story: IPT-12
- [x] **LC-19** A main build refuses a release signed by gueyp.
  - Evidence: `internal/verify/verify.go`
  - Proof: `go test ./internal/verify -run '^TestTargetLineMatrix$'`
  - Story: IPT-12
- [x] **LC-20** A gueyp-line build refuses a release signed by main.
  - Evidence: `internal/verify/verify.go`
  - Proof: `go test ./internal/verify -run '^TestTargetLineMatrix$'`
  - Story: IPT-12
- [x] **LC-21** Self-update on the main line installs nothing that gueyp signed.
  - Evidence: `internal/selfupdate/selfupdate.go`
  - Proof: `go test ./internal/selfupdate -run '^TestMainLineRejectsGueypIdentity$'`
  - Story: IPT-12
- [x] **LC-22** A pre-release signed on `next` passes on the main line.
  - Evidence: `internal/selfupdate/selfupdate.go`
  - Proof: `go test ./internal/selfupdate -run '^TestRepoReleaseSignedByNextIdentityVerifies$'`
  - Story: IPT-12
- [x] **LC-23** Kept from `main`: a stable release of the main line is installed only when `main` signed it; `next` signs `-dev.N` and `-exp.N` releases only. The code of `gueyp` accepted both signers for every main-line release.
  - Evidence: `internal/selfupdate/selfupdate.go`
  - Proof (**to add**): `go test ./internal/selfupdate -run '^(TestIdentitiesFor|TestStableReleaseSignedByNextIdentityIsRejected)$'`
  - Story: IPT-12
- [x] **LC-24** An update stays on the line of the running build on every channel, even when the receipt names the other line.
  - Evidence: `internal/selfupdate/selfupdate.go`
  - Proof (**to add**): `go test ./internal/selfupdate -run '^TestUpdateStaysInsideTheBuildLine$'`
  - Story: IPT-12

### Release tooling and installers

Some tests here assert the gueyp default on `gueyp`, so IPT-11 changes them with the code: `defaultLine` in `tests/install`, the default line cases of `tests/install-windows/unit.ps1`, and the push trigger, branch list and rollback jobs in `tools/release/config_test.go`.

- [x] **RI-1** `install.sh --channel` picks the newest tag of the script's line and that channel.
  - Evidence: `install.sh`; `docs/install.md`, Release selection
  - Proof: `go test ./tests/install -run '^TestChannelSelection$'`
  - Story: IPT-11
- [x] **RI-2** `install.sh --pre` means the development channel.
  - Evidence: `install.sh`
  - Proof: `go test ./tests/install -run '^TestPreMatchesDevelopment$'`
  - Story: IPT-11
- [x] **RI-3** Bad channel flags stop `install.sh` with a clear message.
  - Evidence: `install.sh`
  - Proof: `go test ./tests/install -run '^TestChannelUsageErrors$'`
  - Story: IPT-11
- [x] **RI-4** When a channel has no release, `install.sh` says so.
  - Evidence: `install.sh`
  - Proof: `go test ./tests/install -run '^TestNoReleaseForChannel$'`
  - Story: IPT-11
- [x] **RI-5** `install.sh` accepts only the signers of its line, and on the main line `next` only for `-dev.N` and `-exp.N`.
  - Evidence: `install.sh`
  - Proof: `go test ./tests/install -run '^TestSignerIdentityByLine$'`
  - Story: IPT-11
- [x] **RI-6** The Go code reads the receipt of `install.sh` with the same channel name, line, version and repository.
  - Evidence: `docs/install.md`, Receipt
  - Proof: `go test ./tests/install -run '^TestReceiptParity$'`
  - Story: IPT-11
- [x] **RI-7** `install.ps1 -Channel` picks tags, checks signers and writes the receipt as `install.sh` does. Needs PowerShell; the `snapshot-windows` job of `install.yml` runs it too. Its default line cases expect gueyp on `gueyp`; IPT-11 changes them to main.
  - Evidence: `tests/install-windows/unit.ps1`
  - Proof: `pwsh -NoProfile -File tests/install-windows/unit.ps1`
  - Story: IPT-11
- [x] **RI-8** CI installs signed main-line tag forms and refuses a gueyp-signed one. On `gueyp` this is `TestInstallWorkflowGueypTagForms`, which asserts gueyp forms; bring back the main version of commit d1b37b2.
  - Evidence: `.github/workflows/install.yml`, `tests/install/tagforms.sh` at d1b37b2
  - Proof (**to add**): `go test ./tools/release -run '^TestInstallWorkflowMainTagForms$'`
  - Story: IPT-11
- [x] **RI-9** A binary from `make install` on `main` is stamped with the main line. On `gueyp`, `LINE` accepts only `gueyp`.
  - Evidence: `Makefile` at f6b332d
  - Proof (**to add**): `go test ./tests/make -run '^TestInstallStampsMainLine$'`
  - Story: IPT-11
- [x] **RI-10** GoReleaser stamps the main line.
  - Evidence: `.goreleaser.yaml`
  - Proof: `go test ./tools/release -run '^TestGoreleaserContract$'`
  - Story: IPT-11
- [x] **RI-11** `main` releases only `vX.Y.Z` tags.
  - Evidence: `tools/release/releasetag`
  - Proof: `go test ./tools/release/releasetag -run '^TestResolveMain$'`
  - Story: IPT-11
- [x] **RI-12** `next` releases only `-dev.N` and `-exp.N` tags and numbers them itself.
  - Evidence: `tools/release/releasetag`
  - Proof: `go test ./tools/release/releasetag -run '^TestResolveNext$'`
  - Story: IPT-11
- [x] **RI-13** The tag tool and the verifier agree on the signer of each branch.
  - Evidence: `tools/release/releasetag`
  - Proof: `go test ./tools/release/releasetag -run '^TestIdentityMatchesVerify$'`
  - Story: IPT-11
- [x] **RI-14** Two releases of one branch never run at once, and a tag is never forced.
  - Evidence: `.github/workflows/release.yml`
  - Proof: `go test ./tools/release -run '^TestReleaseWorkflowConcurrency$'`
  - Story: IPT-11
- [x] **RI-15** A pre-release of a commit that a numbered tag of the same channel already contains is not published again.
  - Evidence: `tools/release/releasetag`
  - Proof: `go test ./tools/release/releasetag -run '^TestStaleAnyTag$'`
  - Story: IPT-11
- [x] **RI-16** The release workflow skips every later step for such a commit.
  - Evidence: `.github/workflows/release.yml`
  - Proof: `go test ./tools/release -run '^TestReleaseWorkflowSkipsStaleCommit$'`
  - Story: IPT-11
- [x] **RI-17** Homebrew and Scoop jobs skip `-dev`, `-exp` and `-gueyp` versions.
  - Evidence: `.github/workflows/packages.yml`
  - Proof: `go test ./tools/release -run '^TestPackagesSkipChannelTags$'`
  - Story: IPT-11
- [x] **RI-18** The release server for tests serves several releases at once.
  - Evidence: `tools/releaseserver`
  - Proof: `go test ./tools/releaseserver -run '^TestMultipleReleases$'`
  - Story: IPT-11
- [x] **RI-19** Installers can be tested against signed releases without the real signer.
  - Evidence: `tools/releaseserver/testcosign`
  - Proof: `go test ./internal/verify -run '^TestStagedReleasesWithTestCosign$'`
  - Story: IPT-11
- [x] **RI-20** The release server for tests serves only the agent-config repository by default.
  - Evidence: `tools/releaseserver`
  - Proof: `go test ./tools/releaseserver -run '^TestDefaultReposIsAgentConfigOnly$'`
  - Story: IPT-11
- [x] **RI-21** CI runs on every push to `main`, `next` and `gueyp` (already on `main`).
  - Evidence: `.github/workflows/ci.yml`
  - Proof: `go test ./tools/release -run '^TestDispatchWorkflowRunners$'`
  - Story: IPT-11
- [x] **RI-22** The persistent release runner restores no Go cache (already on `main` since #151).
  - Evidence: `.github/workflows/release.yml`
  - Proof: `grep -n 'cache: false' .github/workflows/release.yml`
  - Story: IPT-11

### Maturity

Each item is stable, development or experimental, and a build shows the items at its channel or below. Doc: `docs/intentional-differences.md`, Item maturity, on `gueyp`. The mechanism is merged; only the mark on prd and sprint is not. These tests use made-up items, so they hold on `main` unchanged.

- [x] **MA-1** A channel lists the items at its maturity or below.
  - Evidence: `internal/catalog/registry.go`
  - Proof: `go test ./internal/catalog -run '^TestItemsFilterByChannel$'`
  - Story: IPT-10
- [x] **MA-2** An item that sets no maturity is stable.
  - Evidence: `internal/catalog/catalog.go`
  - Proof: `go test ./internal/catalog -run '^TestEffectiveMaturity$'`
  - Story: IPT-10
- [x] **MA-3** An item with an unknown maturity cannot be registered.
  - Evidence: `internal/catalog/registry.go`
  - Proof: `go test ./internal/catalog -run '^TestRegisterPanicsOnUnknownMaturity$'`
  - Story: IPT-10
- [x] **MA-4** A hidden item is still a known item, not one missing from this version.
  - Evidence: `internal/catalog/registry.go`
  - Proof: `go test ./internal/catalog -run '^TestHiddenItemStaysKnown$'`
  - Story: IPT-10
- [x] **MA-5** A hidden item that is installed stays installed.
  - Evidence: `internal/app`
  - Proof: `go test ./internal/app -run '^TestHiddenItemIsNotRetired$'`
  - Story: IPT-10
- [x] **MA-6** Installing a hidden item is refused and names the command that switches channel.
  - Evidence: `internal/app/install.go`
  - Proof: `go test ./internal/cli -run '^TestInstallExperimentalItemOnStableIsRefused$'`
  - Story: IPT-10
- [x] **MA-7** Moving to a lower channel warns about hidden items and keeps them.
  - Evidence: `internal/cli/selfupdate.go`
  - Proof: `go test ./internal/cli -run '^TestSelfUpdateChannelDownWarnsAndKeepsItems$'`
  - Story: IPT-12
- [x] **MA-8** The terminal picker hides an item above the channel, unless it is installed: then it can only be uninstalled.
  - Evidence: `internal/tui/catalog/catalog_test.go`
  - Proof: `go test ./internal/tui/catalog -run '^(TestPickerHidesItemAboveChannel|TestUninstallHiddenItemFromCatalog)$'`
  - Story: IPT-17
- [x] **MA-9** `agi catalog --json` gives each item its `maturity`.
  - Evidence: `docs/json/catalog-status-doctor-config.md`
  - Proof: `go test ./internal/cli -run '^TestCatalogJSONMatchesGolden$'`
  - Story: IPT-19

### Design

`design-source-of-truth` replaces `figma-source-of-truth`. Docs: `docs/intentional-differences.md`, Design source of truth rename, on `gueyp`.

- [x] **DE-1** A saved `figma-source-of-truth` entry loads as `design-source-of-truth`.
  - Evidence: `internal/config/config.go`
  - Proof: `go test ./internal/config -run '^TestFigmaSourceOfTruthRenamed$'`
  - Story: IPT-15
- [x] **DE-2** Installing the renamed item removes the files of the old id.
  - Evidence: `internal/app/install.go`
  - Proof: `go test ./internal/items/design -run '^TestFigmaSourceOfTruthRenamed$'`
  - Story: IPT-15
- [x] **DE-3** The old id still uninstalls the item.
  - Evidence: `internal/cli/uninstall.go`
  - Proof: `go test ./internal/cli -run '^TestUninstallRenamedItemByOldID$'`
  - Story: IPT-15
- [x] **DE-4** Records of the old id can be removed when their project folder is gone.
  - Evidence: `internal/cli/uninstall.go`
  - Proof: `go test ./internal/cli -run '^TestUninstallRenamedItemByOldIDInGoneProject$'`
  - Story: IPT-15
- [x] **DE-5** No figma item is left in the catalog, and design keeps its place.
  - Evidence: `internal/items/all`
  - Proof: `go test ./internal/items/all -run '^TestCatalogOrder$'`
  - Story: IPT-15
- [x] **DE-6** The old `--figma-*` flags are removed in v0.36.0: each is an unknown option, exit 2, and the message names its `--design-*` flag.
  - Evidence: `internal/cli/parseargs.go`
  - Proof: `go test ./internal/cli -run '^TestFigmaFlagsAreUnknown$'`
  - Story: IPT-15
- [x] **DE-7** A command that parses its own arguments treats an old `--figma-*` flag like any unknown flag.
  - Evidence: `internal/cli/parseargs.go`
  - Proof: `go test ./internal/cli -run '^TestFigmaFlagsAreUnknownToOwnArgsCommands$'`
  - Story: IPT-15
- [x] **DE-8** `agi --help` names only the `--design-*` flags.
  - Evidence: `internal/cli/help.go`
  - Proof: `go test ./internal/cli -run '^TestHelpHasNoFigmaFlags$'`
  - Story: IPT-15
- [x] **DE-9** Each machine can set a `design_root` folder that survives a config save.
  - Evidence: `docs/json/catalog-status-doctor-config.md`
  - Proof: `go test ./internal/config -run '^TestDesignRootRoundTrips$'`
  - Story: IPT-10
- [x] **DE-10** `agi config --json` prints the `design_root` the design skill reads.
  - Evidence: `docs/json/catalog-status-doctor-config.md`
  - Proof: `go test ./internal/cli -run '^TestConfigJSONPrintsDesignRoot$'`
  - Story: IPT-10
- [x] **DE-11** Opening a plan store moves every `figma_*` row to the `design_*` tables.
  - Evidence: `internal/items/design/migrate.go`
  - Proof: `go test ./internal/items/design -run '^TestMigrateMovesEveryRowToTheDesignTables$'`
  - Story: IPT-15
- [x] **DE-12** The store is copied before that move.
  - Evidence: `internal/items/design/migrate.go`
  - Proof: `go test ./internal/items/design -run '^TestMigrateBacksUpTheStoreFirst$'`
  - Story: IPT-15
- [x] **DE-13** A failed move leaves the store as it was.
  - Evidence: `internal/items/design/migrate.go`
  - Proof: `go test ./internal/items/design -run '^TestMigrateFailureLeavesTheStoreUnchanged$'`
  - Story: IPT-15
- [x] **DE-14** Two agi processes at once migrate a store one time.
  - Evidence: `internal/items/design/migrate.go`
  - Proof: `go test ./internal/items/design -run '^TestMigrateConcurrentRunsMigrateOnce$'`
  - Story: IPT-15
- [x] **DE-15** Stores that only accept `not_in_figma` are rebuilt to accept `not_in_design` too.
  - Evidence: `internal/items/design/migrate.go`
  - Proof: `go test ./internal/items/design -run '^TestMigrateRebuildsOldOrigins$'`
  - Story: IPT-15
- [x] **DE-16** `agi run query` on an old text plan writes its records under the new names.
  - Evidence: `internal/planstore`
  - Proof: `go test ./internal/planstore -run '^TestQueryTextWriteOnLegacyPlanMovesRecords$'`
  - Story: IPT-10
- [x] **DE-17** `agi run query` on an old SQLite plan migrates it.
  - Evidence: `internal/planstore/query.go`
  - Proof: `go test ./internal/planstore -run '^TestQuerySQLiteMigratesLegacyTables$'`
  - Story: IPT-10
- [x] **DE-18** An old store in a read-only folder can still be read.
  - Evidence: `internal/planstore/query.go`
  - Proof: `go test ./internal/planstore -run '^TestQuerySQLiteReadOnlyLegacyStoreIsReadAsIs$'`
  - Story: IPT-10
- [x] **DE-19** Plan import and export accept the old folder names.
  - Evidence: `internal/planstore/import.go`
  - Proof: `go test ./internal/planstore -run '^TestLegacyDirsImportAndExport$'`
  - Story: IPT-10

### Skill text

What the agents read. Texts that `gueyp` did not change (brief, continue, loop, ladder, t3, commit, macfix) have no line: `main` keeps its own version of them. Of `/planning`, `gueyp` changed only the argument hint and the sections other items add.

- [x] **ST-1** `/prd` text: the review and `agi run prd check` come before the status moves to ready.
  - Evidence: `content/prd/prd.md.tmpl`
  - Proof: `go test ./internal/items/prd -run '^TestActionText$'`
  - Story: IPT-18
- [x] **ST-2** `/prd` text: the whole action, interview included, in each runtime.
  - Evidence: `content/prd/prd.md.tmpl`
  - Proof: `go test ./internal/items/prd -run '^TestGolden$'`
  - Story: IPT-18
- [x] **ST-3** `/prd` text: scan after every write, and leave commit and push to agi.
  - Evidence: `content/prd/prd.md.tmpl`
  - Proof: `go test ./internal/items/prd -run '^TestAgiShares$'`
  - Story: IPT-65
- [x] **ST-4** `/prd` text: never names `--force`.
  - Evidence: `content/prd/prd.md.tmpl`, step 7
  - Proof: `go test ./internal/items/prd -run '^TestNoForce$'`
  - Story: IPT-18
- [x] **ST-5** `/prd` text: a push that lost against another one does not stop the run, because agi pushes again.
  - Evidence: `content/prd/prd.md.tmpl`
  - Proof: `go test ./internal/items/prd -run '^TestAgiShares$'`
  - Story: IPT-65
- [x] **ST-6** The body of the PRD template in the action, below the frontmatter, equals the one in the doc.
  - Evidence: `content/prd/templates/prd.md.tmpl`; `docs/prd-template.md`
  - Proof: `go test ./internal/items/prd -run '^TestTemplate$'`
  - Story: IPT-18
- [x] **ST-7** `/planning` text: a PRD input section when prd is installed.
  - Evidence: `content/prd/planning.md.tmpl`
  - Proof: `go test ./internal/items/prd -run '^TestPlanningGoldenPRD$'`
  - Story: IPT-18
- [x] **ST-8** `/planning` text: a prd item at another scope adds no section.
  - Evidence: `content/prd/planning.md.tmpl`
  - Proof: `go test ./internal/items/prd -run '^TestPlanningPRDOtherScope$'`
  - Story: IPT-18
- [x] **ST-9** `/planning` text: no PRD section without prd.
  - Evidence: `content/prd/planning.md.tmpl`
  - Proof: `go test ./internal/items/prd -run '^TestPlanningWithoutPRD$'`
  - Story: IPT-18
- [x] **ST-10** `/planning` hint names the PRD argument when prd is installed.
  - Evidence: `internal/items/planning/planning.go`
  - Proof: `go test ./internal/items/prd -run '^TestPlanningHintPRD$'`
  - Story: IPT-18
- [x] **ST-11** Design skill text: PRD rules when prd is installed.
  - Evidence: `content/prd/design.md.tmpl`
  - Proof: `go test ./internal/items/prd -run '^TestDesignGoldenPRD$'`
  - Story: IPT-18
- [x] **ST-12** Design skill text: a prd item at another scope adds no rules.
  - Evidence: `content/prd/design.md.tmpl`
  - Proof: `go test ./internal/items/prd -run '^TestDesignPRDOtherScope$'`
  - Story: IPT-18
Note: the `/sprint` text now works on the plan repo and has no Kaneo section. ST-13 to ST-16 record the earlier text.

- [x] **ST-13** `/sprint` text: plan, status and close, PRD files pushed first, stop at the first rejection.
  - Evidence: `content/sprint/sprint.md.tmpl`
  - Proof: `go test ./internal/items/sprint -run '^TestActionText$'`
  - Story: IPT-18
- [x] **ST-14** `/sprint` text: `plan` and `close` stop when `company.remote` is not set, and `status` still runs. The golden files hold the sentence.
  - Evidence: `content/sprint/sprint.md.tmpl`, step 1.2
  - Proof: `go test ./internal/items/sprint -run '^TestGolden$'`
  - Story: IPT-18
- [x] **ST-15** `/sprint` text: no Kaneo section, also with Kaneo as the tracking.
  - Evidence: `content/sprint/sprint.md.tmpl`
  - Proof: `go test ./internal/items/all -run '^TestSprintHasNoKaneoSection$'`
  - Story: IPT-70
- [x] **ST-16** An installed `/sprint` text loses its old Kaneo section with the next apply.
  - Evidence: `internal/items/all/sprint_compose_test.go`
  - Proof: `go test ./internal/items/all -run '^TestSprintReplacesOldKaneoSection$'`
  - Story: IPT-70
- [x] **ST-17** Spanish templates for the sprint page, the roadmap and the partner summary.
  - Evidence: `content/sprint/templates`
  - Proof: `go test ./internal/items/sprint -run '^TestTemplates$'`
  - Story: IPT-18
- [x] **ST-18** kaneo-scribe text: it may read task activity.
  - Evidence: `content/kaneo/scribe.md.tmpl`
  - Proof: `go test ./internal/items/kaneo -run '^TestGolden$'`
  - Story: IPT-14
- [x] **ST-19** Design skill text: one skill with a Figma and a FigCraft adapter.
  - Evidence: `content/design/skill.md.tmpl`
  - Proof: `go test ./internal/items/design -run '^TestSkillAdapters$'`
  - Story: IPT-15
- [x] **ST-20** Design skill text: the design root comes from `agi config --json`.
  - Evidence: `content/design/skill.md.tmpl`
  - Proof: `go test ./internal/items/design -run '^TestSkillNamesTheDesignRoot$'`
  - Story: IPT-15
- [x] **ST-21** Design texts: no machine paths, and the old `figma_` table names only in the compatibility note.
  - Evidence: `content/design`
  - Proof: `go test ./internal/items/design -run '^TestTemplatesToolNeutral$'`
  - Story: IPT-15
- [x] **ST-22** Design texts: neutral labels, with the Figma ones still accepted.
  - Evidence: `content/design`
  - Proof: `go test ./internal/items/design -run '^TestNeutralLabels$'`
  - Story: IPT-15
- [x] **ST-23** Installing design adds its sections to the planning, brief and continue texts, and uninstalling removes them.
  - Evidence: `content/design`
  - Proof: `go test ./internal/items/design -run '^TestInstallRerendersActionsAndUninstallRestoresThem$'`
  - Story: IPT-15
- [x] **ST-24** Design in one repository leaves the user-scope action texts alone.
  - Evidence: `internal/catalog/composer.go`
  - Proof: `go test ./internal/items/design -run '^TestProjectScopeItemLeavesUserActionsAlone$'`
  - Story: IPT-15
- [x] **ST-25** Another item can add a section to the design skill at the same scope.
  - Evidence: `internal/catalog/composer.go`
  - Proof: `go test ./internal/items/design -run '^TestComposerAddsToSkillOnlyAtSameScope$'`
  - Story: IPT-15
- [x] **ST-26** **Kept from `main`:** design texts use `agi run query` and never create tables. No text asks for a manual `sqlite3` migration any more: `TestNoManualMigration` and `TestMigrationTexts` check that.
  - Evidence: `content/design`
  - Proof: `go test ./internal/items/design -run '^TestSectionsUseAgiQueryAndNeverCreateTables$'`
  - Story: IPT-15
- [x] **ST-27** The shared action header has the command name, and an argument hint on Claude but not on Codex.
  - Evidence: `internal/gueypaction`
  - Proof: `go test ./internal/gueypaction -run '^TestActionFrontmatter$'`
  - Story: IPT-18

### Docs and repository checks

- [x] **DR-1** The release docs have the channels, old binaries and rollback sections, and the install and upgrade docs link them.
  - Evidence: `docs/release.md`
  - Proof: `go test ./internal/verify -run '^TestReleaseDocsSections$'`
  - Story: IPT-16
- [x] **DR-2** The prd, sprint, products and guard docs are present.
  - Evidence: `docs` on `gueyp`
  - Proof: `ls docs/products.md docs/prd.md docs/prd-check.md docs/prd-scan.md docs/prd-template.md docs/prd-guard.md docs/sprint.md docs/sprint-guard.md docs/planning-guard.md`
  - Story: IPT-16
- [x] **DR-3** The upkeep of the release runner is documented.
  - Evidence: `docs/ci.md`
  - Proof: `grep -n '^### Release runner upkeep' docs/ci.md`
  - Story: IPT-16
- [x] **DR-4** No tracked file holds a private host name or a real home path.
  - Evidence: `internal/publiccheck`
  - Proof: `go test ./internal/publiccheck -run '^TestTrackedTreeIsPublic$'`
  - Story: IPT-10
- [x] **DR-5** Goldens recorded with the figma names still replay against design.
  - Evidence: `internal/golden/tsrename`
  - Proof: `go test ./internal/golden -run '^TestReplayRealAgi$'`
  - Story: IPT-19
- [x] **DR-6** The local `.atl` folder is ignored by git.
  - Evidence: `.gitignore`
  - Proof: `git check-ignore -q .atl/x`
  - Story: IPT-10

### The two lines

`gueyp` stays its own line and channel with its own branch (IPT-31). An install moves between the lines only when asked.

- [x] **TL-1** The table of lines holds `main` and `gueyp`, each with its own signers.
  - Evidence: `internal/version/lines.go`
  - Proof: `go test ./internal/version -run '^TestLinesTable$'`
  - Story: IPT-31
- [x] **TL-2** The `gueyp` branch exists.
  - Evidence: `docs/release.md`
  - Proof: `git ls-remote --exit-code origin refs/heads/gueyp`
  - Story: IPT-31
- [x] **TL-3** A gueyp build switches to main only with a release that main signed, and a main build to gueyp only with one that gueyp signed.
  - Evidence: `docs/install.md`, The gueyp line
  - Proof: `go test ./internal/selfupdate -run '^TestSwitchTrustsOnlyTheTargetLine$'`
  - Story: IPT-31
- [x] **TL-4** Restore after a line switch brings back the binary, receipt, configuration and records.
  - Evidence: `docs/install.md`, Restore point
  - Proof: `go test ./internal/selfupdate -run '^TestRestoreUndoesALineSwitch$'`
  - Story: IPT-31
- [x] **TL-5** A build from a branch never changes the line of the install.
  - Evidence: `internal/selfupdate/branch.go`
  - Proof: `go test ./internal/selfupdate -run '^TestBranchBuildOfAnotherLine$'`
  - Story: IPT-31
- [x] **TL-6** The three snapshot jobs of `install.yml` move a real gueyp build to main and back: `prd` and `sprint` stay listed and installable, and each restore brings the previous state back (`TestSwitchLinesAndRestore`, which needs the staged releases of those jobs).
  - Evidence: `tests/install/updaterestore_test.go`
  - Proof: `go test ./tools/release -run '^TestInstallWorkflowUpdateAndRestore$'`
  - Story: IPT-31

## Not merged

These parts serve only the gueyp line, or would turn `main` into it (decision D942699229080921878). They stay on the `gueyp` branch. Git takes NM-1 to NM-9 from `gueyp` without a conflict, so the merge has to remove them on purpose. Each command exits 0 when the part is absent.

- [x] **NM-1** The forced gueyp line: `internal/version/line_gueyp.go`, whose `init` makes every build a gueyp build.
  - Proof of absence: `test ! -e internal/version/line_gueyp.go`
  - Story: IPT-12
- [x] **NM-2** The tests that exist only beside it: `line_gueyp_test.go` in `internal/version`, `internal/selfupdate`, `internal/selfupdate/selfupdatetest` and `tests/make`, and `internal/verify/identity_gueyp_test.go`.
  - Proof of absence: `test -z "$(git ls-files '*line_gueyp*' '*identity_gueyp*')"`
  - Story: IPT-12, and IPT-11 for the file in `tests/make`
- [x] **NM-3** `make` accepting only the gueyp line (`LINE ?= gueyp`).
  - Proof of absence: `! grep -n '^LINE ?= gueyp' Makefile`
  - Story: IPT-11
- [x] **NM-4** `install.sh` installing the gueyp line by default.
  - Proof of absence: `! grep -n '^AGI_LINE="gueyp"' install.sh`
  - Story: IPT-11
- [x] **NM-5** `install.ps1` installing the gueyp line by default.
  - Proof of absence: `! grep -n "^.script:AgiLine = 'gueyp'" install.ps1`
  - Story: IPT-11
- [x] **NM-6** Release on push: `release.yml` publishing `vX.Y.Z-gueyp.exp.N` on every push to `gueyp`.
  - Proof of absence: `! grep -nE '^  push:' .github/workflows/release.yml`
  - Story: IPT-11
- [x] **NM-7** The gueyp branch as a release source of the workflow on `main`, with its step "Verify the gueyp signature" and `TestReleaseWorkflowGueypVerify`. The workflow file of the `gueyp` branch keeps them.
  - Proof of absence: `! grep -n 'refs/heads/gueyp' .github/workflows/release.yml`
  - Story: IPT-11
- [x] **NM-8** The `published-gueyp-rollback` jobs of `install.yml`, which test published gueyp releases with the gueyp installers.
  - Proof of absence: `! grep -n 'published-gueyp-rollback' .github/workflows/install.yml`
  - Story: IPT-11
- [x] **NM-9** The experimental mark on prd and sprint.
  - Proof of absence: `! grep -n 'MaturityExperimental' internal/items/prd/item.go internal/items/sprint/item.go`
  - Story: IPT-18
- [x] **NM-10** The docs of the gueyp installers: the gueyp default of the scripts and the `published-gueyp-rollback` runs.
  - Proof of absence: `! grep -n 'published-gueyp-rollback' docs/install.md docs/ci.md docs/release.md`
  - Story: IPT-16
- [x] **NM-11** Docs that describe the forced line and the release on push as rules of this branch.
  - Proof of absence: `! grep -nE 'line_gueyp|on every push to .gueyp.' docs/release.md docs/verify.md docs/ci.md`
  - Story: IPT-16
- [x] **NM-12** The gueyp branch rules in `AGENTS.md` and `CLAUDE.md`: the ACG project, its branch names and release on merge.
  - Proof of absence: `! grep -nE 'ACG|Every merge into .gueyp. publishes' AGENTS.md CLAUDE.md`
  - Story: IPT-16

A later merge of `main` into `gueyp` would delete these parts from `gueyp`, because `main` contains the `gueyp` history and then removes them. Whoever does that merge restores them.

## Stale Windows goldens

Windows goldens that do not match the binary on `main` yet. A ticket that changes what `agi` prints or writes on Windows refreshes them or lists each one here.

None. IPT-46 compared all of `testdata/golden/windows` (`base`, `cli`, `handoff` and `seeded`) with the `golden-windows` artifact of the ci.yml run [52400675758](https://github.com/elvisgastelum/agent-config/actions/runs/52400675758), made from commit 6d4b0057 with every `agi run` rename in it: they are the same byte for byte. That includes the ones the renames updated by script (help, bad flags, hook entries, ladder and planning).
