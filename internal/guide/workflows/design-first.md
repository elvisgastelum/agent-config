# Build what the design shows and ask for the rest

Items: `design-source-of-truth` makes the design the base of decisions and checks.

## The design decides

- The design (Figma or FigCraft) holds flows, screens, states and copy. Read it before you decide or build.
- Only read it. Never change a design or call a tool that writes it. Put what it should fix in your report.
- When design and code disagree, the design wins by default, but ask the user and record the answer.
- Never invent what the design does not show.

## Get the exact links

- Get the exact node link of each screen before any decision. A link to a whole file is not enough: ask for the frame.
- Figma form: `figma.com/design/<fileKey>/<name>?node-id=12-3`. FigCraft form: `figcraft:<path>#<node>`.
- Read only those nodes, never a whole page or file.
- With two versions of a screen, ask which is current.
- If the design cannot be read, say so. Never guess from a link or a frame name.

## Ask what is missing

- When the design lacks the empty, loading, error or success state of a screen, ask for it.
- Ask one question for each state, with its node and your recommended answer.
- A state can also not apply. Record that.

## Trace and compare

- Trace every requirement to a node, or mark it "not in the design" with who decided it.
- Before building, read the nodes again. If one changed or is gone, stop and ask: take the change or keep the old one.
- After building, compare the result with the design. Record each gap: fix it, ask the user, or defer it to a ticket.

## Modes

Each track (design-led, frontend, backend, other) has a mode, set at install with flags such as `--design-frontend`.

- required: each check blocks until it passes or the user waives it with a reason.
- suggested: ask once. With no design, write down why and go on. Still trace and check what was given.
- off: no checks.
- Defaults: design-led is required, frontend and backend suggested, other off.
- A run may tighten a mode with `design=required`. Only the user loosens one.

## Example

The user says: "Build the orders list."

1. Ask for the frame. They send `figma.com/design/<fileKey>/shop?node-id=12-3`.
2. Read that node only. It shows only the success state, so ask about the other three, one question each: "What shows with no orders at `12-3`? I recommend the text No orders yet."
3. Trace:

| Requirement | Node |
| --- | --- |
| list orders by date | `12-3` |
| empty state text | not in the design, decided by the user |
| loading and error states | not in the design, decided by the user |

4. Read `12-3` again, then build.
5. Compare. The row spacing differs, so record the gap and fix it.
