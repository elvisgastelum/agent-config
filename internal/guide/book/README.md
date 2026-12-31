# The guide for people

The pages people read, on a website and in an EPUB. Each page is one Markdown file, so you add or
update a page by changing only its own files. No file lists the pages.

The cards coding agents read are elsewhere, in `internal/guide/workflows` and
`internal/guide/cards`. A workflow or a concept has one of each, with the same name.

## Add or update a page

1. Write `pages/<section>/<name>.md`. The section is one of these:

   | Section | A page for |
   |---|---|
   | `start` | someone new to agi |
   | `workflows` | each entry of `workflows.Index()`, named like it |
   | `items` | each catalog item of any maturity, named by its id |
   | `concepts` | each concept card, named like it |

   The section `commands` is generated: it has no files.
2. Run `go test ./internal/guide/book`. It names each file with a fault, and the file to add when
   an item, a workflow or a concept has no page.

A new item needs a page in the same pull request. A draft is enough:

```markdown
---
title: Status line
summary: See the branch, the model and the context use in Claude Code
order: 130
draft: true
---
```

A draft shows only what agi generates: the description of the catalog and the facts. Its text, its
questions and its diagrams stay out of the guide and are not checked. Remove the line `draft: true`
when the page is ready: then your text takes the place of the description.

When you remove an item, a workflow or a concept, remove its page too.

## The page

- `title`, `summary` and `order` are required. Title and summary are plain text on one line.
- `order` is the place in the section, from 1. Leave gaps, such as 10, 20, 30, so that the next
  page fits between two others. Pages with the same order are sorted by name.
- The name is lower case words joined by hyphens. No other page may have it, except the page of a
  command.
- Start the headings at `##`: the title is heading 1.
- On an item page agi adds the generated facts below your text, under the heading "Facts and how to
  install it": the scope, the runtimes, the commands, the settings, and how to install and remove the
  item. Do not repeat them.
- Tables and fenced code work. Raw HTML is refused, also a comment. Write `<name>` as code.
- Write every agi command as code. A test fails for one that does not exist. Show the output of a
  command in a block that starts with ```` ```output ````: it is not checked. A comment after `# ` in
  a code block counts as prose, where only `agi run ...` and item commands are checked: put any
  other command on a line of its own.

## Links

- To a page: `[Planning](../items/planning.md)`, also from a page of the same section.
  `../commands/<name>.md` works for every command, such as `../commands/install.md` or
  `../commands/plan.md`.
- To a heading: `../items/planning.md#an-example`, or `#an-example` on the same page. Only a heading
  that stands in the file of a page that is no draft can be a target.
- To a website: only with `https://`.

## Diagrams

Put an SVG next to the page, named `<page>.svg` or `<page>.<label>.svg`, and show it with
`![What it shows](<page>.svg)`. The text in `![...]` is plain words without code. A page shows only
its own diagrams. The `svg` element needs `xmlns="http://www.w3.org/2000/svg"` and, directly in it, a
`title` and a `desc` that are not empty.

## Questions

Put them in `<page>.questions.yaml`. The website asks them, the EPUB leaves them out.

```yaml
- question: Which command shows what an install would change?
  answers:
    - text: "`agi install --dry-run`"
      correct: true
      explanation: It prints the plan and changes nothing.
    - text: "`agi status`"
      explanation: It lists what is installed already.
```

Each question has two to four answers, exactly one of them correct, and each answer has an
explanation. The texts are plain text; only a part between backticks is shown as code. Quote a text
that starts with a backtick.

## For the code that renders the guide

- `New(Pages(), generated...)` builds the book. A test passes its own small `fs.FS` in place of
  `Pages()`.
- A `Generated` is Markdown under the same rules. It goes below the text of the page of the same
  section and name, so it starts with a heading; without that page it is a page of its own, a draft
  in every section but `commands`. Its summary opens a page that is marked as a draft.
- `Page.XHTML` is the text below the title. `Book.RewriteLinks` puts in the file names of the
  renderer. Diagrams are named as in the page, so keep them next to it.
- `Check` returns the faults of a whole book, for tests.
