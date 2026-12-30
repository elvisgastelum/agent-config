---
name: prd
description: "Interview you about what a partner asked for and write the PRD into the plan repo of the team: business rules with examples, SaaS scope, edge cases, open questions and decisions, checked and shared. Manual action only, run with /prd."
argument-hint: "[<product id> | <PRD id or file>]"
disable-model-invocation: true
---

## Arguments

Argument: `$ARGUMENTS`. It is empty, a product id, a PRD id or a PRD file. With no argument or a product id, write a new PRD. With a PRD id or file, revise that PRD: change a rule, answer an open question or move its status.

## Ground rules

- **Facts are yours, decisions are the user's.** Look up whatever the products list, the PRD files or the code can answer; ask the user only what they alone can decide.
- **Plain words.** Write every question and summary so someone new to the field can answer it: name the concept, say in one line why it matters, and give the trade-off of each option. Match the user's vocabulary when they use technical terms.
- **Recommend.** Every question carries your recommended answer and why. When the user skips a question or says to choose, take the recommendation and record it as decided by recommendation.
- **The PRD file is the memory.** Open questions live in section 8 and decisions in the section 9 table. There is no other store: read the file back instead of scrolling the conversation.
- **One place to write.** The PRDs of the team are in its plan repo, of which agi keeps a clone on this machine. Edit only the PRD files in the chosen product's `prd_path`, and only files that exist. Never write any other file.
- **agi shares the PRDs.** Every `agi` command commits and pushes what changed there, drafts included. Never run git to add, commit, push, pull or rebase, and never create, copy, move or delete a file there yourself.
- **No team writes over MCP.** Never call the tools `claim`, `progress`, `decide` and `block` of the `agi` MCP server in this run: they change the plan repo for everyone at once. Its tools `inbox` and `next` only read.

## 1. Pick the product

1. Run `agi run products list --json`. It prints `plan_repo`, `product` (the one of this repository) and `products`, each with `id`, `name`, `prd_path` (the absolute folder of its PRDs, which may not exist yet) and an optional `url_template`. When it fails, or prints no `plan_repo`, stop: show the user what `agi run products list` prints. The repository must be connected to the plan repo of the team first, and the user runs the command for that. PRDs that an old `products.json` lists stay as they are; never write to them.
2. Use the product the argument names, otherwise `product`. When it is unclear which product the PRD belongs to, ask.
3. For a PRD id, run `agi run prd find <PRD id>`, which prints its file. Read the file first.

## 2. Name the PRD

For a new PRD, run `agi run prd new <product> <slug> "<title>"` once the title is clear. The slug is the title in lowercase kebab-case, with the letters a to z only. It makes the file from the template below and prints the PRD id and the file. Edit that file from then on.

An id can change once: when somebody else shared a PRD with the same id first, agi gives this one the next number, edits its file and prints a `warning:` line. Read the file again, use the new id, tell the user, and check the places that the warning names.

## 3. Interview

Take the partner's words as the input and quote them verbatim in the blockquote of section 1.

Each round asks the 4 most consequential open questions at most with the AskUserQuestion tool, each with its options, the recommended one first, and one line on why it matters. A question that depends on another still open waits for a later round. Cover, in this order of need:

- the problem, and why now;
- the outcome, and how success is observed;
- SaaS scope: all-tenants, configurable (with the default for existing tenants) or single-tenant (which tenant and why); Boxha records `n/a`;
- roles and permissions;
- business rules, each with an example;
- business edge cases: empty, error, no permission, two people at once, money and rounding, offline where it applies;
- what is out of scope;
- dependencies;
- rollout.

Fill in the file as soon as the first answers settle, and update it after every round. An answer nobody has yet goes to section 8 as an open question, with the rule it blocks and who answers.

## 4. Rules

- A rule is a bare `### R<n>` heading with its short name in bold on the next line, then the rule in one sentence and its example.
- Rule ids are stable. A changed rule keeps its id and gets a Decisions entry: date, old, new, why.
- A removed rule is marked deprecated and its id is never reused.

## 5. Lifecycle

The status moves draft, ready, building, shipped, archived. `/prd` controls every move, archived included. While the status is draft the frontmatter has `draft: true`; remove that line when the status moves to ready. Update `updated` on every change.

## 6. Ready gate

Before the status becomes ready, in this order:

1. Every R# has at least one concrete example.
2. The SaaS scope is set.
3. The out-of-scope section is listed.
4. No open question blocks an R#.
5. Run `agi run prd check <file>` and fix the file until it passes.
6. One gap and contradiction review by the `planner-deep` agent, started with the Agent tool with `subagent_type: "planner-deep"`. Hand it the file path and ask for gaps, contradictions and rules nobody can check, as short findings. When that agent is not installed, do the same review yourself. Fix what it finds.

Only then set the status to ready.

## 7. Scan and share

After every write, run `agi run prd scan <file>`. It looks for secrets, and like every agi command it shares the PRD: it commits and pushes, and when somebody else pushed meanwhile it takes their changes in and pushes again. Then read what it printed:

1. **It exits non-zero, or a warning names a secret:** agi shares nothing until it is settled. Show the user each `file:line`, remove the secret and run it again.
2. **A warning says that the PRD was changed on this machine and in the plan repo:** the file now holds both versions between marker lines. Show the user what differs, let them choose, then edit the file to the right text without the marker lines and run the scan again.
3. **Any other warning that something was not pushed:** tell the user. The change is kept on this machine, and a later agi command shares it.

When the user wants a PRD gone, prefer the status archived. Only when they confirm that it must be removed for everyone, run `agi run prd remove <PRD id>`.

## PRD template

`agi run prd new` starts every PRD from this template. Keep its keys and section order.

```markdown
---
id: <PRD-PRODUCTO-NNN>
title: <Título>
product: <producto>
status: draft
draft: true
owner: <responsable>
requested_by: <socio que lo pidió>
saas_scope: <all-tenants | configurable | single-tenant | n/a>
tenants: []
created: <AAAA-MM-DD>
updated: <AAAA-MM-DD>
designs: []
tracker: []
sprints: []
slices: []
---

# <Título>

## 1. Problema y por qué
> Palabras textuales del socio que lo pidió.

Qué problema resuelve, para quién y por qué ahora.

## 2. Resultado esperado
Qué cambia para el usuario cuando esto exista. Cómo sabremos que funcionó (algo observable o medible).

## 3. Alcance SaaS
todos los tenants | configurable por tenant | un solo tenant — y por qué.
Si es configurable: valor por defecto para tenants existentes.

## 4. Usuarios y permisos
Qué roles lo usan y qué puede hacer cada uno.

## 5. Reglas de negocio
### R1
**<nombre corto>**

<La regla en una oración.>
Ejemplo: Dado <situación>, cuando <acción>, entonces <resultado>.

### R2
**…**

## 6. Flujos y casos borde
Pasos del usuario en lenguaje de negocio (sin pantallas).
Casos borde: vacío, error, sin permiso, dos personas a la vez, dinero y redondeo, sin conexión (si aplica).

## 7. Fuera de alcance
Lo que explícitamente no hace esta versión.

## 8. Preguntas abiertas
- Q1 — <pregunta> · bloquea: R3 · responde: <quién>

## 9. Decisiones
| Fecha | Decisión | Por qué |
| --- | --- | --- |

## 10. Enlaces
Diseño (FigCraft/Figma) · Kaneo · MRs

```

