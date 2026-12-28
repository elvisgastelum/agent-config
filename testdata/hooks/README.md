# Hook fixtures

Recorded by `go run ./tools/golden hooks` from agent-config v0.26.0 (commit edadfb8a5bab3cdbbe2af7d5ebb13b7e3b9f75f8) with node v26.14.0: each TS hook test file ran unmodified under the tools/golden/hookrec shim, which logged every call it made into assets/*.mjs and replayed every plain-JSON `decide` input as a real hook run (stdin in, stdout, stderr and exit code out); the status line cases ran `bash` on the recorded statusline.sh. Frozen: do not edit (the one exception is the hand mapping below).

The commands in the fixtures were mapped by hand to the `agi run` names (IPT-46), without a recorder: the recorded answers did not change except for the messages. Each Go-only guard suite keeps `old name:` cases, which show how an old name is judged. The `test` fields and `_blobs` keep what TypeScript 0.26 wrote.

## Layout

- `source.json`: the TS tag and commit, the node version, the sha256 of every assets/ file, the status line script and the case count of every suite.
- `<suite>.json` for read-guard, commit-guard, brief-guard, planning-guard, shell-split: one case per call or hook spawn the TS test made, in order, with the test name, the asserting line (`src`) and its statement (`assert`).
- `statusline.json`: status line JSON inputs and what the recorded statusline.sh printed for each.
- `_trees/<sha256>.json`: the sandbox file tree a case ran in, pruned to the paths the case names, their parents and everything under them; `_blobs/<sha256>`: file contents. Every case with a hook run was rerun against its pruned tree and matched (or keeps the whole tree); trees of calls without a hook run (non-decide helpers, decide with function arguments) are pruned the same way but not replay-checked.

Paths inside the sandbox are written as `{sandbox}` and the TS checkout as `{ts}`. Recorded environments leave PATH out: it was the recorder's own (node and git for the hooks; jq, git, basename and cat for the status line).

Load them with package `internal/hookfixtures`.

The recorder (`tools/golden hooks` and its `tools/golden/hookrec` shim) was removed at the cutover (RIG-76): these fixtures are frozen and are no longer re-recorded.
