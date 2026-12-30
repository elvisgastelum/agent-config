# agi run prd check

`agi run prd check` is the mechanical ready gate of a PRD: it reads one file, and the ids of the PRDs beside it, and prints one line per reason the PRD cannot be marked ready. It does not read `products.json`, never changes the file and never opens a network connection. It checks the form of the PRD (see [prd-template.md](prd-template.md)), not whether the rules are good.

```
agi run prd check <file>
```

It takes exactly one file and no flag. Without a failure it prints `<file>: ready` and exits 0.

## Output

One line per failure, in line order, on stdout:

```
<path>:<line>: <message>
```

`<path>` is the argument as given and `<line>` is 1-based in the whole file (frontmatter included). A failure about something absent points at line 1.

## The checks

| check | message |
| --- | --- |
| The file starts with a `---` line. | `no frontmatter: the file must start with a --- line` |
| The frontmatter is valid YAML and closed. | `frontmatter: <error>` |
| No other `.md` file in the same folder has the id of the PRD. Files whose name starts with a dot do not count. | `the id <id> is also the one of <name>; the later PRD takes the next number` |
| `saas_scope` is set. | `saas_scope is not set (all-tenants \| configurable \| single-tenant \| n/a)` |
| `saas_scope` is one of `all-tenants`, `configurable`, `single-tenant`, `n/a`. | `saas_scope "<value>" is not all-tenants, configurable, single-tenant or n/a` |
| The PRD has at least one live rule. | `no live rule: add a "### R1" heading with its name in bold on the next line` |
| Every live rule has an Ejemplo line. | `R4 (#r4): no Ejemplo line` |
| Every live rule heading is bare. | `R4: heading "### R4 — Name" is not bare; its anchor is #r4--name, not #r4 (put the name in bold on the next line)` |
| A `## Fuera de alcance` (or `## Out of scope`) section exists. | `out of scope: no "## Fuera de alcance" section` |
| That section is not empty. | `out of scope: section is empty` |
| No open question blocks a live rule. | `Q1 blocks R3 (#r3)` |
| Every fenced code block is closed. | `code fence opened here is never closed` |

`saas_scope` failures point at the `saas_scope:` line of the frontmatter, or line 1 when the key is missing. A missing frontmatter also reports `saas_scope is not set`.

## Rules

A rule is a level-3 heading `### R<number>`, such as `### R4`. Its body runs until the next heading of level 1 to 3. Headings inside fenced code blocks are ignored (a fence opens on a line that starts with 3 or more backticks or tildes; it closes only on a line of the same character alone, at least as long as the opener, so ```` ```sh ```` does not close a ``` block and ``` does not close a ```` block): a `### R9` there is not a rule and a `# comment` there does not end a rule body. The heading is bare: only `R4`. The name goes in bold on the next line (`**Nombre corto**`).

The anchor of a rule is derived from its heading text the way Hugo and GitHub do: lowercase, letters, digits, `-` and `_` kept, each space a `-`, everything else dropped. A bare `### R4` gives `#r4`, the anchor published URLs and other PRDs rely on. `### R4 — Name` gives `#r4--name`, which breaks those links; that is why a heading that is not bare fails.

**Deprecated.** A rule is deprecated when the first non-blank line of its body contains the word `deprecated`, in any case, for example `**Nombre (deprecated)**`. A deprecated rule is not live: none of the checks apply to it, and an open question that blocks it is ignored.

**Ejemplo line.** A body line whose text, after an optional list marker (`- ` or `* `) and leading `**` or `_`, starts with `Ejemplo`, optionally followed by a number (`Ejemplo 2`), then a colon (bold markers allowed around it), then some text. The case is ignored. `Ejemplo: Dado ...`, `- Ejemplo 2: Dado ...` and `**Ejemplo:** Dado ...` count; `Ejemplo:` with nothing after it does not.

## Sections

An H2 heading is a section; its number prefix (`7. `) and its case are ignored. A section runs until the next heading of level 1 or 2. Headings inside fenced code blocks are ignored here too. A fence left open at the end of the file would hide everything after it, so it fails at the line of its opener.

- **Out of scope**: `Fuera de alcance` or `Out of scope`. It is empty when all its lines are blank, HTML comments, or guide text: a line identical (trimmed) to a non-heading line of the PRD template (`prd-template.md`), such as `Lo que explícitamente no hace esta versión.`; guide text does not count.
- **Open questions**: `Preguntas abiertas` or `Open questions`. A question line names what it blocks after `bloquea:` (or `blocks:`; case is ignored, and `**Bloquea**:` or `bloquea :` also match), up to the next `·` or the end of the line:

  ```
  - Q1 — <pregunta> · bloquea: R3 · responde: <quién>
  ```

  Every `R<number>` after `bloquea:` that is a live rule fails with the question id (the first `Q<number>` of the line, or `question`). References to deprecated or missing rules are ignored.

## Exit codes

| code | when |
| --- | --- |
| 0 | The PRD is ready-eligible. |
| 1 | At least one check failed (the lines are on stdout), or the file cannot be read (`error: ...` on stderr). |
| 2 | Usage: a flag, or no file or more than one: `run prd check needs exactly one PRD file`. |
