# Products, products.json and the company folder

A product is what a PRD belongs to. The products of a team are in [`plan-repo.json`](plan-repo-reference.md#settings-file) of its
plan repo, and its [PRDs](plan-repo.md#prds) are there too.

`products.json` is the old place for both. agi only reads it and never writes it. It still counts here:

- In a repository that is not connected to a plan repo, `agi run products list`, `agi run prd id` and `agi run prd find`
  use its products, so planning from an existing PRD keeps working. `/prd` writes nothing there. No file is changed or
  deleted. [`agi run plan move --pages`](plan-repo-moving.md#moving-old-prds-and-sprint-pages) copies these PRDs into the plan repo.
- In such a repository, `agi run sprint` exits 2 and names the old `company` folder, whose pages stay as they are. `/sprint`
  no longer reads `products.json`: its pages are in the plan repo, see [sprint.md](sprint.md). The same command copies the old
  pages there. `agi run company show` still prints the folder.

`agi run products` and `agi run company` are Go-only. TypeScript agent-config 0.26 has no counterpart, so no golden recorded
from it covers them; see [Goldens](#goldens) and [intentional-differences.md](intentional-differences.md).

## Set the products

`agi run plan repo create` writes the products into `plan-repo.json`, one for each `--product`. To add or change one
later, edit that file in your own clone of the plan repo and push it. Its keys for a product are `id`, `name` and
`urlTemplate`, see [Settings file](plan-repo-reference.md#settings-file). A code repo names its product with
[`planRepo`](settings.md#plan-repo).

The folder of the PRDs of a product is `prds/<id>/` in agi's [clone](plan-repo-reference.md#the-clone-on-a-machine). `plan-repo.json`
has no `saas_default`: `/prd` asks for the SaaS scope.

## products.json

The file is maintained by hand. Every command that reads it validates the whole file first.

### File location

```
$XDG_CONFIG_HOME/agent-config/products.json
```

When `XDG_CONFIG_HOME` is unset it is `~/.config/agent-config/products.json`, next to `config.json`, on every platform (the same rule as `config.json`, see `internal/paths`). There is no environment variable or flag to point at another file.

It is a separate file from `config.json` on purpose: `config.json` keeps the TypeScript 0.26 shape that `agi config --json` prints, and this data has no TypeScript counterpart.

A missing file means no products and no company. Reading creates nothing.

### Schema v1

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

#### Top level

| key | type | required | meaning |
| --- | --- | --- | --- |
| `version` | integer | yes | Format version. Always `1` in this spec. |
| `products` | array | yes | One object per product. May be empty. |
| `company` | object | no | Company-level locations. `agi run company show` prints it, and `agi run sprint` names its `path` in a repository that is not connected. |

#### `products[]`

| key | type | required | meaning |
| --- | --- | --- | --- |
| `id` | string | yes | Product ID. It is the PRD frontmatter `product` value and the `{product}` placeholder. |
| `name` | string | no | Display name. Commands show `id` when it is absent. |
| `prd_path` | string | yes | Absolute path of the local checkout folder of this product's PRDs. |
| `prd_remote` | string | no | URL of the git remote the PRD checkout may push to. Nothing uses it any more. |
| `url_template` | string | no | Public URL of one PRD. Absent means the product's PRDs have no public URL and actions cite paths only. |
| `saas_default` | string | no | The `saas_scope` of new PRDs of this product. Nothing pre-fills it any more. |

`saas_default` is one of `all-tenants`, `configurable`, `single-tenant` or `n/a`, the same enum as the PRD frontmatter `saas_scope`.

`prd_remote` is optional and `version` stays `1`: a `products.json` written before the key existed loads unchanged. Products have it as `prd_remote` and `company` carries its own [`remote`](#company) with the same accepted forms and the same no-credentials rule. `prd_remote` is one of the accepted forms under [Remote URL comparison](#remote-url-comparison), and it must not carry credentials (see the value rules), so the file never holds a token.

#### `company`

| key | type | required | meaning |
| --- | --- | --- | --- |
| `path` | string | yes | Absolute path of the local checkout of the company repository, the old place of the sprint pages and the roadmap. agi never changes it. |
| `url_template` | string | no | Public URL of one sprint page or the roadmap. Absent means no public URL. |
| `remote` | string | no | URL of the git remote the company checkout may push to. Nothing uses it any more: `agi run company show` only prints it. One of the accepted forms under [Remote URL comparison](#remote-url-comparison), with no credentials. |

The file names inside `prd_path` and `company.path` (`<slug>.md`, `sprint-YYYY-NN.md`, the roadmap's name) belong to the commands and actions that write them, not to this file.

#### URL templates

A template is a URL with placeholders in braces. It renders by plain substitution:

- `{product}`: the product `id`. Allowed only in `products[].url_template`.
- `{slug}`: the page's file name without `.md`, lowercase (`PRD-YOOMI-007.md` renders as `prd-yoomi-007`). Every template must contain it at least once.

No other placeholder is allowed, and the rest of the template is copied as is. A rule anchor is appended after rendering by the action (`…/prd-yoomi-007#r4`), not written in the template.

#### Remote URL comparison

`prd_remote` and `company.remote` (same rules) must be URLs that have a key. agi compares two remote URLs by their keys, not as strings. The key of a URL is `host/path`, from these rules (`RemoteKey` in `internal/products/remote.go`):

- Accepted forms: `https://[userinfo@]host[:port]/path`, `ssh://[user@]host[:port]/path` and the scp-like `[user@]host:path`. `http`, `git` and `file` URLs and local paths have no key and are refused.
- A one-letter host (a Windows drive such as `C:/x`) is refused: git reads it as a local path.
- The userinfo and the port are dropped and the host is lowercased. The path keeps its case, loses its surrounding slashes and loses one trailing `.git`.
- An empty path, an empty, `.` or `..` segment, whitespace, a control character, `?`, `#` or `\` anywhere is refused.

Two URLs are equal when their keys are equal, so `https://gitlab.com/gueyp/yoomi/prds` equals `git@gitlab.com:gueyp/yoomi/prds.git`. A URL without a key equals nothing, not even itself.

#### Written form

agi does not write the file. An older `agi` wrote it as two-space indented JSON, with `products` sorted by `id` and
unset keys left out.

### Validation

A command that reads the file stops at the first error, with exit code 1. The message starts with the file path and names
the key: `<path>: products[1].saas_default …`. The index is the position in the file, counted from 0. The CLI prints
`error: ` before it on stderr:

```
error: /home/me/.config/agent-config/products.json: unsupported version 2; this agent-config reads version 1
```

`<subject>` below stands for `<path>: products[<i>].<key>` or `<path>: company.<key>`.

#### File-level rules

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

#### Value rules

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

For example:

```
/home/me/.config/agent-config/products.json: products[1].saas_default "global" is invalid; allowed: all-tenants, configurable, single-tenant, n/a
```

Only the first error is reported. Checks run in the order of the tables, products in file order, keys in the order of the
schema tables. Paths are not checked for existence.

## Commands

```
agi run products list [--json]
agi run company show [--json]
```

`agi run products add`, `agi run products set`, `agi run products remove` and `agi run company set` are gone. They exit 2 and write nothing:

```
agi run products <sub> is gone: the products of a team are in plan-repo.json of its plan repo. Edit that file in your own clone of the plan repo and push it, see docs/plan-repo.md
agi run company set is gone: sprint pages and the roadmap are in sprints/ of the plan repo of the team, see docs/plan-repo.md
```

`<sub>` is `add`, `set` or `remove`, and each message starts with `error: ` on stderr.

The flags `--name`, `--prd-path`, `--prd-remote`, `--url-template` and `--saas-default` are still read for `add` and
`set`, and `--path`, `--url-template` and `--remote` for `agi run company set`, so those calls get the message above.
Other commands refuse them, such as `--prd-path only applies to run products`. `delegate` says `--<flag> does not apply to run delegate`.

`products` and `company` check their own flags in three steps, and report the first error:

1. A flag of `delegate`, `self-update` or `fix-claude-code` keeps its own message: `--tier only applies to run delegate`.
2. Any other flag that is not one of the command gets `--<flag> does not apply to run products` (or `run company`).
3. A flag of another subcommand gets `--<flag> does not apply to run products <sub>` (or `run company <sub>`). `--json` belongs only to `list` and `show`.

Without a subcommand, or with an unknown one, they exit 2:

```
run products needs a subcommand: list, add, set or remove
unknown run products subcommand "<name>"; expected list, add, set or remove
run company needs a subcommand: show or set
unknown run company subcommand "<name>"; expected show or set
```

`list` and `show` take no positional argument: `run products list takes no argument, got "<arg>"`.

### agi run products list

In a repository that is connected to a [plan repo](plan-repo.md), it prints the products of its `plan-repo.json`.
Elsewhere it prints the ones of `products.json`, and when there are any, a warning on stderr:

```
warning: this repository is not connected to a plan repo, so these products are the ones of the old <path>, which agi no longer changes. /prd needs a plan repo; connect with `agi run plan repo connect <remote> --product <id>`
```

Products are sorted by `id`. Without `--json`, there is one block for each, with a blank line between blocks. The first
line is the `id`, then two spaces and the `name`, if it has one. Then come `prd_path` and each of `prd_remote`,
`url_template` and `saas_default` that is set. A plan repo has only `name` and `url_template` besides the `id`:

```
web  Web shop
  prd_path:      /home/me/.local/share/agent-config/plan-repos/<name>/clone/prds/web
  url_template:  https://prd.example.com/{product}/{slug}
```

With no products it prints `No products in <path of plan-repo.json>`, or in a repository that is not connected,
`No products: this repository is not connected to a plan repo. Connect it with: agi run plan repo connect <remote> --product <id>`.

`--json` prints these keys, indented by two spaces:

| Key | Meaning |
| --- | --- |
| `path` | The file that lists the products: `plan-repo.json` in the clone, or `products.json` |
| `plan_repo` | The plan repo, as `host/path`. Left out when the repository is not connected |
| `product` | The product of this repository. Left out when there is none |
| `products` | Each with `id`, `name`, `prd_path` and `url_template`, and from `products.json` also `prd_remote` and `saas_default`. Unset optional keys are left out. `[]` when there are none |
| `design_root` | The `design_root` of agent-config's `config.json`, which FigCraft `figcraft:<path>#<node>` links resolve against. Left out when unset or when `config.json` cannot be read, which never fails the command |

```json
{
  "path": "/home/me/.local/share/agent-config/plan-repos/<name>/clone/plan-repo.json",
  "plan_repo": "github.com/team/plans",
  "product": "web",
  "products": [
    {
      "id": "web",
      "name": "Web shop",
      "prd_path": "/home/me/.local/share/agent-config/plan-repos/<name>/clone/prds/web"
    }
  ]
}
```

A `prd_path` in a plan repo may not exist yet. It never prints `company`, which `agi run company show --json` prints.

### agi run company show

It shows the company folder of `products.json`, the old place of the sprint pages. When the file has one, a warning on stderr says:
`warning: the company folder in <path> is the old place, and agi no longer changes it: sprint pages and the roadmap are in sprints/ of the plan repo of the team`.

```
path:          /Users/me/Development/company
url_template:  https://docs.example.ts.net/company/{slug}
remote:        git@gitlab.com:gueyp/company.git
```

An unset `url_template` prints `(not set)`. The `remote:` line is printed only when `company.remote` is set. With no
`company` block it prints `No company folder: sprint pages and the roadmap are in sprints/ of the plan repo of the team`
and exits 0.

`--json` prints `{"path": "<products.json path>", "company": {…}}`; `company` is `null` when unset.

## Exit codes

| code | when |
| --- | --- |
| 0 | Success, including an empty `list` or `show`. |
| 1 | `products.json` cannot be read or is invalid, or the plan repo cannot be used. |
| 2 | Usage: an unknown subcommand or flag, an extra argument, or a command that is gone. |

## Goldens

The parity goldens recorded from TypeScript 0.26 (see [golden.md](golden.md)) cannot cover these commands. Their goldens
under `testdata/golden/products/` are Go's own output, reviewed by hand. `go test ./internal/cli -run TestProductsGolden`
checks them.
