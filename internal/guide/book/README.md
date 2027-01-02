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
- Start the headings at `##`: the title is heading 1. A heading has no link: on the website it is a link
  to itself.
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

## Translations

The folder `pages` is English (en-US). Each other language has the same files, with the same names, in
`translations/<language>`: `pages/start/why.md` is `translations/es-MX/start/why.md` in Spanish. Its questions and
its diagrams are translated files next to it.

```markdown
---
title: Por qué agi
summary: El problema que resuelve agi y los casos en los que no lo necesitas
source: d42f87ffeaa5
---

## Lo que cuesta {#what-it-costs}
```

- `source` names the English page as it was when you translated it. `go test ./internal/guide/book` prints the value
  to write. The place in the section comes from the English page.
- A heading names its English id between `{#` and `}`, so that a link to it works in every language.
- Keep the headings, links, images and diagrams, the questions, and the place of the right answer. The test compares
  them. Headings may stand in another order, as in a glossary.
- Keep code, commands and file names, and the words of agi in a block ```` ```output ````. Translate the comments in
  code, what a person types to an agent, and the names an example invents, such as the title of a ticket.

**You change an English page:** the test then names its translations. Bring each one up to date and write the new
`source`. When you do not speak the language, add `outdated: true` to its front matter instead. Readers then see a
note, on the website with a link to the English page. The next person who updates the translation removes the line.

**You add an English page:** add its translation, or a file with only the mark. Readers then get the English page with
a note and without its questions. A page with `draft: true` needs no file.

```markdown
---
outdated: true
---
```

The pages of the commands and the facts of the items have their translations in one file,
`internal/cli/guide.es-MX.yaml`: pairs of an English text and its translation. `go test ./internal/cli -run Guide`
names a text that has no pair. When you do not speak the language, add the pair with an empty `to`. The text then
stays English, and its page gets the note.

### Spanish

Write the Spanish of Mexico for one reader, with `tú`: short sentences and plain words, never word for word. Say
`computadora`, `archivo`, `carpeta`, and `mostrar` for to list or to print. Write `solo` and `este` without an
accent, and a capital only at the start of a title.

| English | Spanish |
|---|---|
| item, catalog | elemento, catálogo |
| coding agent, helper agent | agente de código, agente auxiliar |
| guard | protección, which `rechaza` a step |
| skill, hook, commit, ticket, brief, sprint, roadmap, prompt, worktree, pull request, token, runtime | the same word: `la skill`, `el hook`, `el ticket`, `el pull request` |
| epic, wave, parallel waves | épica, ola, olas paralelas |
| ladder, rung, model ladder | escalera, peldaño, escalera de modelos |
| planning | la planeación; the item stays `planning` |
| workflow | flujo de trabajo |
| session, thread, log, scope, channel | sesión, hilo, registro, alcance, canal |
| a check, to check | comprobación, comprobar |
| a review, to look over | revisión, revisar |
| done when (of a ticket) | criterio de terminado |
| report, owner (of a ticket), request, partner | informe, responsable, solicitud, socio |
| goal, in progress, side by side, at once | objetivo, en curso, en paralelo, a la vez |
| plan repo | repo de planes |
| to claim a ticket, a claim, to release it, a stale one | apartar un ticket, un apartado, soltarlo, uno abandonado |
| inbox, blocker | bandeja de entrada, bloqueo |
| progress, to track | avance, dar seguimiento |
| setting, option, default | opción de configuración, opción, valor predeterminado |
| repository, branch, main branch, default branch | repositorio, rama, rama principal, rama predeterminada |
| to merge, to push, to commit | fusionar, subir, hacer commit |
| to run a command, an agent runs, to build a ticket | ejecutar, un agente corre, construir |
| headless, to hang | sin interfaz, quedarse congelado |
| dry run | simulación |
| backup, to restore, restore point | respaldo, restaurar, punto de restauración |
| instructions block | bloque de instrucciones |
| See [x]. Next: [x] | Consulta [x]. Sigue con [x] |

### The introduction of the EPUB

Only the EPUB has it, before the contents: `internal/guide/epub/introduction.<language>.xhtml`, one file for each
language, with links to pages as above. It names each section by its title. When you change one language, change the
others too: a test compares only their links.

## For the code that renders the guide

- `New(Pages(), generated...)` builds the English book, and
  `Translate(english, Spanish, Translations(), generated...)` the Spanish one. A test passes its own
  small `fs.FS` in place of the embedded folders.
- `Page.Lang` differs from `Book.Lang` on a page that is not translated yet, and `Page.Outdated` marks
  a translation of an older English page. Tell the reader in both cases.
- A `Generated` is Markdown under the same rules. It goes below the text of the page of the same
  section and name, so it starts with a heading; without that page it is a page of its own, a draft
  in every section but `commands`. Its summary opens a page that is marked as a draft.
- `Page.XHTML` is the text below the title. `Book.RewriteLinks` puts in the file names of the
  renderer. Diagrams are named as in the page, so keep them next to it.
- `Check` returns the faults of a whole book, for tests.
