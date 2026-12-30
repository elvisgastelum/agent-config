# products.json and the products and company commands

`products.json` tells agent-config where each product keeps its PRDs and where the company keeps its sprint pages and roadmap. The `/prd`, `/sprint` and `/planning` actions read it; `agi run products` and `agi run company` write it. This page is the v1 contract: the file format, its validation rules with their exact error text, the commands, their output and exit codes.

These commands are Go-only. TypeScript agent-config 0.26 has no counterpart, so no golden recorded from it covers them; see [Goldens](#goldens) and [intentional-differences.md](intentional-differences.md).

agent-config knows only paths and URL templates. It knows nothing about the publisher that serves the pages or about the tracker.

## File location

```
$XDG_CONFIG_HOME/agent-config/products.json
```

When `XDG_CONFIG_HOME` is unset it is `~/.config/agent-config/products.json`, next to `config.json`, on every platform (the same rule as `config.json`, see `internal/paths`). There is no environment variable or flag to point at another file.

It is a separate file from `config.json` on purpose: `config.json` keeps the TypeScript 0.26 shape that `agi config --json` prints, and this data has no TypeScript counterpart.

A missing file means no products and no company. Read commands treat it as empty and create nothing; the first write command creates the file and its folder.

## Schema v1

```json
{
  "version": 1,
  "products": [
    {
      "id": "boxha",
      "name": "Boxha Boox",
      "prd_path": "/Users/me/Development/boxha-prds",
      "prd_remote": "git@gitlab.com:gueyp/boxha/prds.git",
      "url_template": "https://docs.example.ts.net/boxha/{slug}",
      "saas_default": "n/a"
    },
    {
      "id": "yoomi",
      "name": "Yoomi",
      "prd_path": "/Users/me/Development/yoomi-prds",
      "prd_remote": "https://gitlab.com/gueyp/yoomi/prds",
      "url_template": "https://docs.example.ts.net/yoomi/{slug}"
    }
  ],
  "company": {
    "path": "/Users/me/Development/company",
    "url_template": "https://docs.example.ts.net/company/{slug}",
    "remote": "git@gitlab.com:gueyp/company.git"
  }
}
```

### Top level

| key | type | required | meaning |
| --- | --- | --- | --- |
| `version` | integer | yes | Format version. Always `1` in this spec. |
| `products` | array | yes | One object per product. May be empty. |
| `company` | object | no | Company-level locations. Absent until `agi run company set` runs. |

### `products[]`

| key | type | required | meaning |
| --- | --- | --- | --- |
| `id` | string | yes | Product ID. It is the PRD frontmatter `product` value and the `{product}` placeholder. |
| `name` | string | no | Display name. Commands show `id` when it is absent. |
| `prd_path` | string | yes | Absolute path of the local checkout folder where `/prd` reads and writes this product's PRDs. |
| `prd_remote` | string | no | URL of the git remote the PRD checkout may push to. Absent means `/prd` cannot push this product's PRDs: the prd-guard hook denies `git push` (see [prd-guard.md](prd-guard.md)). |
| `url_template` | string | no | Public URL of one PRD. Absent means the product's PRDs have no public URL and actions cite paths only. |
| `saas_default` | string | no | The `saas_scope` value `/prd` pre-fills on a new PRD of this product. Absent means `/prd` asks for it in the interview. |

`saas_default` is one of `all-tenants`, `configurable`, `single-tenant` or `n/a`, the same enum as the PRD frontmatter `saas_scope`. For the products in use today: Yoomi, a multi-tenant SaaS, has no fixed default, so `saas_default` stays absent and `/prd` asks; Boxha records `n/a` (user decision 2026-12-14). It is only a pre-fill: the PRD's own `saas_scope` is what the ready gate checks.

`prd_remote` is optional and `version` stays `1`: a `products.json` written before the key existed loads unchanged. Products have it as `prd_remote` and `company` carries its own [`remote`](#company) with the same accepted forms and the same no-credentials rule. `prd_remote` is one of the accepted forms under [Remote URL comparison](#remote-url-comparison), and it must not carry credentials (see the value rules), so the file never holds a token.

### `company`

| key | type | required | meaning |
| --- | --- | --- | --- |
| `path` | string | yes | Absolute path of the local checkout of the company repository, where `/sprint` reads and writes the sprint pages and the roadmap. |
| `url_template` | string | no | Public URL of one sprint page or the roadmap. Absent means no public URL. |
| `remote` | string | no | URL of the git remote the company checkout may push to. Absent means `/sprint` cannot push company pages; the [sprint guard](sprint-guard.md) compares pushes against it. One of the accepted forms under [Remote URL comparison](#remote-url-comparison), with no credentials. |

The file names inside `prd_path` and `company.path` (`<slug>.md`, `sprint-YYYY-NN.md`, the roadmap's name) belong to the `/prd` and `/sprint` actions, not to this file.

### URL templates

A template is a URL with placeholders in braces. It renders by plain substitution:

- `{product}`: the product `id`. Allowed only in `products[].url_template`.
- `{slug}`: the page's file name without `.md`, lowercase (`PRD-YOOMI-007.md` renders as `prd-yoomi-007`). Every template must contain it at least once.

No other placeholder is allowed, and the rest of the template is copied as is. A rule anchor is appended after rendering by the action (`…/prd-yoomi-007#r4`), not written in the template.

### Remote URL comparison

`prd_remote` and `company.remote` (same rules) are checked against a checkout's `origin` by comparing keys, not strings. The key of a URL is `host/path`, from these rules (`RemoteKey` in `internal/products/remote.go`):

- Accepted forms: `https://[userinfo@]host[:port]/path`, `ssh://[user@]host[:port]/path` and the scp-like `[user@]host:path`. `http`, `git` and `file` URLs and local paths have no key and are refused.
- A one-letter host (a Windows drive such as `C:/x`) is refused: git reads it as a local path.
- The userinfo and the port are dropped and the host is lowercased. The path keeps its case, loses its surrounding slashes and loses one trailing `.git`.
- An empty path, an empty, `.` or `..` segment, whitespace, a control character, `?`, `#` or `\` anywhere is refused.

Two URLs are equal when their keys are equal, so `https://gitlab.com/gueyp/yoomi/prds` equals `git@gitlab.com:gueyp/yoomi/prds.git`. A URL without a key equals nothing, not even itself.

### Written form

Every write command rewrites the whole file: two-space indented JSON with a trailing newline, keys in the order of the tables above, `products` sorted by `id`, and optional keys left out when unset (never written as `null` or `""`). The file is written to a temporary file in the same folder and renamed over the old one, so a failed write leaves the old file intact. Read commands never rewrite the file.

## Validation

Every command loads and validates the whole file first, read commands included. Write commands validate the result again before writing it, so a command never writes a file that the next command would refuse.

A value is invalid by the same rules whether it comes from the file or from a flag. Only the subject of the message differs:

- From the file, the message starts with the file path and names the key: `<path>: products[1].saas_default …`. The index is the position in the file as read, counted from 0. Exit code 1.
- From a flag, it names the flag: `--saas-default …`. Exit code 2.
- From the `<id>` argument of `add`, `set` or `remove`, the subject is `id`: `id "Yoomi" is not a valid product id; …`. Exit code 2.

`<subject>` below stands for any of these forms. The messages below are the error text; the CLI prints them the usual way (`report` in `internal/cli/root.go`): `error: ` before the text on stderr, and for exit code 2 the line `Run agent-config --help for usage.` and then `Read the guide: agi guide products` after it (for `run company` the page is `company`). For example, the full stderr of an exit-1 case is

```
error: /home/me/.config/agent-config/products.json: unsupported version 2; this agent-config reads version 1
```

and of an exit-2 case

```
error: --saas-default "global" is invalid; allowed: all-tenants, configurable, single-tenant, n/a
Run agent-config --help for usage.
Read the guide: agi guide products
```

### File-level rules

| rule | message |
| --- | --- |
| The file is not valid JSON. | `<path>: invalid JSON: <parser message>` |
| The top level is not an object. | `<path>: the top level must be an object` |
| `version` is missing. | `<path>: missing "version"; this agent-config reads version 1` |
| `version` is not the integer `1` (another number, a string, a fraction). | `<path>: unsupported version <value>; this agent-config reads version 1`, where `<value>` is the raw JSON text of the value: `2`, `1.5`, `"1"` (with its quotes) |
| `products` is missing or not an array. | `<path>: "products" must be an array` |
| A product or `company` is not an object. | `<path>: products[<i>] must be an object` / `<path>: "company" must be an object` |
| An unknown key appears anywhere. | `<path>: unknown key "<key>" in <where>` where `<where>` is `the top level`, `products[<i>]` or `company` |
| A known key has the wrong JSON type. | `<path>: <key path> must be a string` |
| Two products share an `id`. | `<path>: duplicate product id "<id>"` |

Unknown keys are errors, not ignored: a typo such as `prd_dir` would otherwise silently drop the PRD location. New keys come with a new `version`.

The version check runs right after JSON parsing and the top-level object check, before every other check, so a newer file always reports its version rather than its unknown keys.

### Value rules

| rule | message |
| --- | --- |
| `id` is 1 to 32 characters of lowercase letters, digits and hyphens, starting with a letter and not ending with a hyphen. | `<subject> "<value>" is not a valid product id; use 1-32 lowercase letters, digits and hyphens, starting with a letter, not ending with a hyphen` |
| `prd_path` / `company.path` is present and not empty. | `<subject> is missing` |
| `prd_path` / `company.path` is absolute on the host OS (Go's `filepath.IsAbs`: `/…` on Linux and macOS, `C:\…` or `\\server\…` on Windows). | `<subject> "<value>" must be an absolute path` |
| `name` is not empty when present. | `<subject> must not be empty` |
| `prd_remote` is one of the accepted forms of [Remote URL comparison](#remote-url-comparison). | `<subject> "<value>" is not a git remote URL; use https://host/path, ssh://user@host/path or user@host:path` |
| `prd_remote` carries no credentials: no userinfo in `https` form (`user@` or `user:token@`), no password in `ssh://` userinfo (`user:pw@`), no `@` after the first `:` in scp-like form (`oauth2:tok@host:path`). | `<subject> "<value>" must not carry credentials` |
| `company.remote` is one of the accepted forms of [Remote URL comparison](#remote-url-comparison). | `<subject> "<value>" is not a git remote URL; use https://host/path, ssh://user@host/path or user@host:path` |
| `company.remote` carries no credentials (same rule as `prd_remote`). | `<subject> "<value>" must not carry credentials` |
| `url_template` starts with `https://` or `http://`. | `<subject> "<value>" must start with https:// or http://` |
| Every `{` in `url_template` is closed by a `}` before the next `{`, and every `}` is opened (so `{{slug}}` is an unmatched brace). | `<subject> "<value>" has an unmatched brace` |
| `url_template` placeholders are `{product}` or `{slug}` (products) or `{slug}` (company). | `<subject> has unknown placeholder "{<name>}"; allowed: {product}, {slug}` (company: `allowed: {slug}`); `{}` is the unknown placeholder `"{}"` |
| `url_template` contains `{slug}`. | `<subject> "<value>" must contain {slug}` |
| `saas_default` is one of the four values. | `<subject> "<value>" is invalid; allowed: all-tenants, configurable, single-tenant, n/a` |

The file subject for a key is `<path>: products[<i>].<key>` or `<path>: company.<key>`; the flag subject is the flag name. For example, from the file:

```
/home/me/.config/agent-config/products.json: products[1].saas_default "global" is invalid; allowed: all-tenants, configurable, single-tenant, n/a
```

and from a flag:

```
--saas-default "global" is invalid; allowed: all-tenants, configurable, single-tenant, n/a
```

Only the first error found is reported. Checks run in the order of the tables, products in file order, keys in the order of the schema tables.

Paths are not checked for existence. The file is shared configuration, and a checkout may be cloned after the product is added; the action that reads or writes the folder reports a missing one.

## Commands

The commands follow the existing CLI style: subcommands with positional arguments and long flags that take a value as `--flag value` or `--flag=value`. `agi` and `agent-config` are the same binary; the examples use `agi`, the messages say `agent-config` as the existing ones do.

Flags:

- The new flags (`--name`, `--prd-path`, `--prd-remote`, `--url-template`, `--saas-default`, `--path`, `--remote`) join the one global option table in `internal/cli/parseargs.go`, so an unknown or malformed flag fails with the existing messages and exit code 2.
- Every other command refuses them, through `refuseOthersFlags` in `internal/cli/preflight.go`, before running: `--<flag> only applies to run products` for `--name`, `--prd-path`, `--prd-remote` and `--saas-default`, `--path only applies to run company`, `--remote only applies to run company`, `--url-template only applies to run products and run company`. `delegate` refuses them through `refuseDelegateFlags`. So `agi install --path x` still fails, as TypeScript did, with the new message instead of `Unknown option`; the implementing change lists that in `testdata/differences/cli.yaml` if a `bad-flags` golden covers it.
- `products` and `company` refuse every other flag, by one rule checked in this order:
  1. A flag of `delegate`, `self-update` or `fix-claude-code` keeps its existing message: `--tier only applies to run delegate`, `--pre only applies to self-update`.
  2. Any other global flag (such as `--runtime`, `--yes`, `--project`) gets `--<flag> does not apply to run products` (or `run company`): `--runtime does not apply to run company`.
  3. A flag of the same command but another subcommand gets `--<flag> does not apply to run products <sub>` (or `run company <sub>`): `--url-template does not apply to run products list`, `--prd-path does not apply to run products remove`, `--json does not apply to run products add`. `--json` belongs only to `list` and `show`. When the subcommand is missing or unknown, the subcommand error is reported instead.
- Order of checks: the option parser, then steps 1 and 2 above, then the subcommand, then step 3, then the positional arguments, then flag values in the order of the synopsis, then the file. Only the first error is reported.

```
agi run products list [--json]
agi run products add <id> --prd-path <dir> [--name <name>] [--prd-remote <url>] [--url-template <tpl>] [--saas-default <value>]
agi run products set <id> [--name <name>] [--prd-path <dir>] [--prd-remote <url>] [--url-template <tpl>] [--saas-default <value>]
agi run products remove <id>
agi run company show [--json]
agi run company set [--path <dir>] [--url-template <tpl>] [--remote <url>]
```

Flag values feed the keys of the same name: `--prd-path` sets `prd_path`, `--prd-remote` sets `prd_remote`, `--url-template` sets `url_template`, `--saas-default` sets `saas_default`, `--path` sets `company.path`, `--remote` sets `company.remote`. A relative `--prd-path` or `--path` is resolved against the current directory and stored absolute; a leading `~/` is expanded to the home folder. In `set`, an empty value (`--url-template ""`, `--prd-remote ""`, `--remote ""`) removes an optional key; an empty value for a required key fails with `<subject> is missing`.

Without a subcommand, with an unknown subcommand, or with a missing or extra positional argument, they fail with exit code 2:

```
run products needs a subcommand: list, add, set or remove
unknown run products subcommand "<name>"; expected list, add, set or remove
run company needs a subcommand: show or set
unknown run company subcommand "<name>"; expected show or set
run products add needs exactly one product id
```

The last line is the same for `set` and `remove`. `agi run products list`, `agi run company show` and `agi run company set` take no positional argument: `run products list takes no argument, got "<arg>"`.

### agi run products list

Prints every product, sorted by `id`. Without `--json`, one block per product with a blank line between blocks. The first line is the `id`, then two spaces and the `name`; without a `name` it is the `id` alone. Ids are not padded to a common width. The key lines are indented by two spaces and their values start in a fixed column, as below; optional keys that are unset print `(not set)`, `prd_remote` included:

```
boxha  Boxha Boox
  prd_path:      /Users/me/Development/boxha-prds
  prd_remote:    git@gitlab.com:gueyp/boxha/prds.git
  url_template:  https://docs.example.ts.net/boxha/{slug}
  saas_default:  n/a

yoomi  Yoomi
  prd_path:      /Users/me/Development/yoomi-prds
  prd_remote:    https://gitlab.com/gueyp/yoomi/prds
  url_template:  https://docs.example.ts.net/yoomi/{slug}
  saas_default:  (not set)
```

With no products it prints `No products. Add one with: agent-config run products add <id> --prd-path <dir>` and exits 0.

`--json` prints two keys: `path`, the file's path, and `products`, the validated products in their written form (keys in schema order, unset optional keys left out). When agent-config's `config.json` sets `design_root`, a third key `design_root` follows with that per-machine folder, the one FigCraft `figcraft:<path>#<node>` links resolve against; it is left out when unset or when `config.json` cannot be read, which never fails the command. It never prints `company`, which `agi run company show --json` prints. Indented by two spaces, with a trailing newline:

```json
{
  "path": "/Users/me/.config/agent-config/products.json",
  "products": [
    {
      "id": "boxha",
      "name": "Boxha Boox",
      "prd_path": "/Users/me/Development/boxha-prds",
      "prd_remote": "git@gitlab.com:gueyp/boxha/prds.git",
      "url_template": "https://docs.example.ts.net/boxha/{slug}",
      "saas_default": "n/a"
    },
    {
      "id": "yoomi",
      "name": "Yoomi",
      "prd_path": "/Users/me/Development/yoomi-prds",
      "prd_remote": "https://gitlab.com/gueyp/yoomi/prds",
      "url_template": "https://docs.example.ts.net/yoomi/{slug}"
    }
  ]
}
```

With no file, `products` is `[]`. `version` is not printed: the output shape is versioned with the command, not with the file.

### agi run products add

Adds one product. `--prd-remote <url>` is optional; an invalid value fails with exit 2, for example `error: --prd-remote "/srv/amp.git" is not a git remote URL; use https://host/path, ssh://user@host/path or user@host:path` or `error: --prd-remote "https://oauth2:tok@gitlab.com/gueyp/amp/prds" must not carry credentials`. `--prd-path` is required: without it the command fails with `--prd-path is missing` (exit 2). An `id` that already exists fails with `product "<id>" already exists; change it with agent-config run products set <id>` (exit 2). On success it prints `Added product <id>.`

### agi run products set

Changes the given keys of one existing product and keeps the rest. Without any flag it fails with `run products set needs at least one of --name, --prd-path, --prd-remote, --url-template, --saas-default` (exit 2). `--prd-remote ""` removes `prd_remote`, and `agi run products list` then prints `prd_remote:    (not set)`. On success it prints `Updated product <id>.` The `id` itself cannot change: remove and add instead.

### agi run products remove

Removes one product from the file. It touches nothing in `prd_path`. On success it prints `Removed product <id>.` It asks for no confirmation: the entry is one `agi run products add` away from being restored, and no file outside `products.json` changes.

`set` and `remove` with an `id` that is not in the file fail with `product "<id>" not found; see agent-config run products list` (exit 2).

### agi run company show

Without `--json`:

```
path:          /Users/me/Development/company
url_template:  https://docs.example.ts.net/company/{slug}
remote:        git@gitlab.com:gueyp/company.git
```

An unset `url_template` prints `(not set)`. The `remote:` line is printed only when `company.remote` is set. With no `company` block it prints `No company location. Set one with: agent-config run company set --path <dir>` and exits 0.

`--json` prints `{"path": "<products.json path>", "company": {…}}` in the same style as `agi run products list --json`; `company` is `null` when unset, so the key is always present.

### agi run company set

Creates or changes the `company` block. Without any flag it fails with `run company set needs at least one of --path, --url-template, --remote` (exit 2). `--remote` is validated like `company.remote` in the file, with the flag as subject: `--remote "<value>" is not a git remote URL; ...` or `--remote "<value>" must not carry credentials` (exit 2). When there is no `company` block yet, `--path` is required: `--path is missing` (exit 2). On success it prints `Updated company.`

There is no `agi run company remove` in v1.

## Exit codes

The codes are the existing ones in `internal/cli/exitcodes.go`:

| code | when |
| --- | --- |
| 0 | Success, including an empty `list` or `show`. |
| 1 | `products.json` cannot be read, is invalid (any rule under [Validation](#validation) reported from the file), or cannot be written. |
| 2 | Usage: unknown subcommand or flag, missing or extra argument, an invalid flag value, an unknown product `id` in `set` or `remove`, an existing `id` in `add`. |

A command that fails changes nothing on disk.

## Goldens

The parity goldens under `testdata/golden/{base,seeded,cli,handoff}` are recorded from TypeScript 0.26 by `tools/golden` (see [golden.md](golden.md)), so they cannot cover these commands. Like `testdata/golden/windows`, they get goldens that are Go's own output, reviewed by hand:

- They live under `testdata/golden/products/`, in the layout of the flow groups: `<flow>/<NN-slug>/{cmd,stdout,stderr,exit_code}`. `tools/golden` never writes there, since recording touches only the group it records.
- A flow may start from a fixture, `<flow>/seed.json`, copied to `products.json` before the first step; without it no file exists. After every step that leaves a file, the step folder holds it as `products.json`.
- The test (`TestProductsGolden` in `internal/cli`) runs the Go command in-process with a temporary `HOME` and `XDG_CONFIG_HOME`, and the working directory set to a temporary folder. Those paths are written as `<HOME>` and `<CWD>` in the expected files, as the parity goldens write `<HOME>` and `<PROJECT>`. It runs on every OS: the normaliser replaces both paths in their native and JSON-escaped forms and writes the separators after a token as `/`, so one set of expected files serves Linux, macOS and Windows. Fixture paths in `seed.json` are written with `<HOME>` too and expanded before the run, so they are absolute on each OS.
- `go test ./internal/cli -run TestProductsGolden -update` rewrites the expected files from the Go output. With no external reference, the reviewer of a change reads every rewritten file in the diff.
- The flows cover at least: `list` and `list --json` with no file, with both products of the example, and with a product whose optional keys are unset; `agi run company show` with and without a `company` block, in text and `--json`; every message under [Validation](#validation), once from the file and, for the value rules, once from a flag; each command's success output and resulting `products.json`; each usage error.

Adding `products` and `company` to `agi --help` changes the help text recorded from TypeScript, so the implementing change adds a `testdata/differences/cli.yaml` entry for those help goldens.

## Open questions

These are decisions made in this spec that the user approves in its pull request:

1. One `company.path` for both sprint pages and the roadmap, instead of two paths. The design names one company repository.
2. `company.url_template` allows only `{slug}`, since a company page belongs to no product.
3. `{slug}` is required in every template; a template without it could only point at one page.
4. Unknown keys are errors rather than ignored.
5. `name` is optional; commands show the `id` when it is absent.
6. Paths are not checked for existence.
7. `agi run products remove` asks for no confirmation and there is no `agi run company remove`.
8. No environment variable or flag to use another `products.json`.
9. The file keys are snake_case (`prd_path`, `prd_remote`, `url_template`, `saas_default`), like the PRD frontmatter, while the existing `--json` outputs inherited from TypeScript use camelCase.
