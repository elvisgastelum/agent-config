# Keep the session small and the reasoning sharp

Items: `model-ladder` installs the cheap agents and `agi run delegate`.

## What fills a session

Everything you read stays: whole files, logs, test output, diffs, tracker replies, full dumps of a plan and long pasted briefs. Later steps pay for it again, and the decisions get buried.

Ask before each read: do I need these lines, or only an answer about them? When an answer is enough, send the read out.

## Send out or keep

Send out:

- a question over many files;
- files over about 350 lines that you will not edit;
- logs, test output and large diffs.

Keep:

- the decisions and the judgment;
- the exact lines you are about to edit, read by you;
- a short file you need once.

Keep judgment in the session: root causes, design, and anything touching auth, data, money or concurrency. An agent may gather the evidence for these.

## Who does what

- Reads: `ladder-read-fast`.
- Explores unfamiliar code: `ladder-explorer-fast`.
- Researches outside facts: `ladder-researcher-fast`.
- Edits: `ladder-edit-fast` for pattern work, `ladder-edit-balanced` for new logic in one module.
- Reviews: `ladder-reviewer-balanced` for none and low risk, `ladder-reviewer-deep` for medium and high.

Climb a rung only on `partial`, `escalate` or a failed check. Without an agent tool, use `agi run delegate <read|explore|research|design|ux|edit|review> [--tier <rung>] "<task>"`: it starts on fast, so name the tier for new logic and reviews.

## Ask and read small

- Give every question a scope, an answer shape and a word budget.
- Read a line range, the end of a log, or `git diff --stat`, not the whole thing.
- Query the plan with small selects: `agi run query --plan <id> "SELECT id, title FROM tickets WHERE status <> 'done'"`.

An agent reply is a claim. Before you edit on it, read the exact lines it points at.

## Hand off

- Keep state in the plan store, not in the conversation.
- Hand over ids, not text: the plan id and the ticket id. The next agent reads what it needs, and `agi run find <id>` shows which plan has an id.

A fresh session knows only what you pass on and what the store holds. For a whole epic, the user can run `/brief <epic>` (on Codex `$brief`), which writes a brief for that session. Never start it yourself.

## Example

A test run of a clinic scheduling app fails with 2000 lines of output.

Do not paste it. Save it to a file and ask `ladder-read-fast`:

```
Question: which tests failed, and what is the first error of each?
Scope: tmp/test.log
Answer shape: one line per test: name, file:line, error.
Budget: 150 words.
```

It names one test and an error at `src/slots/overlap.ts:42`. Read lines 30 to 60 there yourself, find the cause and fix it. Then run that one test again.

When the session ends, hand over: "Plan `12-2026/clinic-slots`, ticket `CLS-5H8QV`, overlap test fixed, checks pending."
