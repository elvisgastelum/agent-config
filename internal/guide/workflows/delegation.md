# Brief an agent so it can finish the task alone

Items: `model-ladder` installs the ladder agents, their rungs and `agi run delegate`.

## Write the brief

The agent sees nothing of this conversation, so the brief stands alone. One task per brief. Give paths, not pasted text.

- Goal: one sentence.
- Files: the exact files it may read or change.
- Reference: one file to copy from.
- Done when: the checks, with the command to run.
- Report: what to tell you, and in which shape.
- Budget: a word or effort limit.

Check the brief before you send it: could someone who joined today do the task from these lines alone? If not, add the missing file, rule or check.

Ask for a short reply. A long one fills your session again. Ask for paths and results, never for the code it wrote.

## Keep it yourself

Do not delegate:

- lines you are about to edit: read them yourself;
- a short file you need once;
- root causes and design choices;
- anything touching auth, data, money or concurrency.

Send out the gathering if you like, but keep the judgment.

## Rungs

- Start on the cheapest rung: fast for reads and pattern edits, balanced for new logic in one module.
- One attempt per rung.
- Climb when the reply is `partial` or `escalate`, or a check fails. Pass on a summary of the failed attempt.
- Edit on deep only after balanced failed. After deep fails, do it yourself.
- Agents reply `STATUS: done | partial | escalate`.

If you cannot start a ladder agent, use `agi run delegate <read|explore|research|design|ux|edit|review> [--tier <rung>] "<task>"`. It starts on fast, so pass `--tier balanced` for new logic, and `--tier balanced` or `--tier deep` for a review, as the risk says. It prints only the reply and climbs by itself unless you pass `--no-climb`. For edits, add `--verify "<command>"`. Add `--cwd <dir>` to work elsewhere. It refuses to run inside an agent it started.

When you climb, say what failed: the check, its first error and what the last attempt changed. The next agent then avoids the same path.

## Verify and review

- Run `git diff --stat`, and `git status --short` for new files: only the allowed files changed.
- Run the check yourself. A reply of done is not proof.
- Send the diff to a reviewer on the rung the risk calls for: none and low risk `ladder-reviewer-balanced`, medium and high `ladder-reviewer-deep`. Use a fast reviewer only when the user approved it.

## Example

A shop app needs a test for its discount rule.

Bad brief:

```
Add tests for the discount thing we talked about. Make sure it works.
```

The agent has no file, no rule, no check and no limit. It guesses.

Good brief, for `ladder-edit-fast`:

```
Goal: test that orders of 100 or more get 10 percent off.
Files: change only src/cart/discount.test.ts; read src/cart/discount.ts.
Reference: src/cart/shipping.test.ts.
Done when: cases for 99, 100 and 101 pass with `npm test -- discount`.
Report: STATUS, changed paths, the test result line.
Budget: 150 words.
```

Then run `git diff --stat` and the test yourself. The change is tests only, so risk is low: send it to `ladder-reviewer-balanced`.
