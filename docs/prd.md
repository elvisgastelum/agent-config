# The prd command group

`agi run prd` numbers, finds, checks, makes and removes PRDs. A PRD is the file `prds/<product>/<slug>.md` of the team's
[plan repo](plan-repo.md#prds), in agi's clone of it. The products come from [`plan-repo.json`](plan-repo-reference.md#settings-file).
`urlTemplate` says where a PRD is published; agi never downloads it.

```
agi run prd id <product>
agi run prd new <product> <slug> [<title>]
agi run prd find <id|url>
agi run prd check <file>
agi run prd scan <path>...
agi run prd remove <id|url|file>
```

In a repository that is not connected to a plan repo, `id` and `find` use the products and PRD folders of the old
[`products.json`](products.md#productsjson), `check` and `scan` work on any file, and `new` and `remove` exit 2 with
`the repository <path> is not connected to a plan repo; ...`.

Installed at the same scope as `planning` or `design-source-of-truth`, the prd catalog item adds a section to each: `/planning` takes a ready PRD as its input, and the design skill gets **PRD rules**, which reads the PRD's status with `agi run prd find` at run time, traces its rules in the design gates, keeps the backend track at least suggested while the PRD is ready and resolves the PRD's `figcraft:` links against the `design_root` that `agi run products list --json` prints. At another scope it adds nothing.

The prd catalog item is stable: `agi catalog` lists it on every channel, and `agi install prd` and `agi uninstall prd` add and remove it like any other item. `/planning` and the design skill get their PRD sections only where prd is installed. The `agi run prd` commands need the prd or the sprint item installed. Uninstalling prd keeps every PRD and `products.json`: they are your data.

`agi run prd check` is the mechanical ready gate of one PRD file; see [prd-check.md](prd-check.md). [prd-scan.md](prd-scan.md) describes `scan`.

The subcommands take no flag. Any flag fails with exit 2: `--<flag> does not apply to run prd <sub>`, or for a flag of another command the name of that command. Only `*.md` regular files directly in the PRD folder of a product count. A file counts as a PRD when it has frontmatter (a block between a first line `---` and the next `---`) with a non-empty `id`.

Without a subcommand, or with an unknown one, they fail with exit code 2:

```
run prd needs a subcommand: id, new, find, check, scan or remove
unknown run prd subcommand "<name>"; expected id, new, find, check, scan or remove
```

## agi run prd id

Prints the next free PRD id of a product and exits 0.

- The prefix is `PRD-` plus the product id in uppercase: `yoomi` gives `PRD-YOOMI-`, `yoomi-pos` gives `PRD-YOOMI-POS-`.
- The number is the highest one found among the ids with that prefix, plus 1, in 3 digits: `PRD-YOOMI-004`. With none it is `001`.
- Gaps are never filled: with `001` and `003` the next is `004`. After the newest PRD is removed, its number can be given again.
- An id with the product prefix whose rest starts with a letter belongs to another product with a longer prefix (`PRD-YOOMI-POS-005` for product `yoomi`) and is skipped.

In a connected repository it counts the ids of the PRDs of all products in the plan repo. A file with a mistake, or in
conflict, stops nothing: every line in it that looks like an id counts.

With the old `products.json`, it counts the files in `prd_path`, and these are errors (exit 1): two files with the same
`id` (`duplicate PRD id "<id>" in <pathA> and <pathB>`), an id with the prefix whose rest starts with a digit but is not
all digits (`<path>: id "<id>" does not end in a number after <prefix>`), and invalid frontmatter (`<path>: <reason>`).

It needs exactly one argument, a valid product id: `run prd id needs exactly one product id`. An unknown product fails with `product "<id>" not found; see agent-config run products list` (exit 2).

## agi run prd new

Makes `prds/<product>/<slug>.md` from the [PRD template](prd-template.md), with the next free id, the product and
today's date, and with the title if you give one. It shares the file, then prints the id and the file, one per line.

```
agi run prd new web checkout-coupons "Checkout coupons"
```

- `<slug>` is at most 100 lowercase letters (a to z), digits and single hyphens.
- `<title>` is one line of visible characters.
- A file of that name, also in other letter case, stops the command: `the plan repo has <name> already; choose another name` (exit 1).
- When somebody else was faster with the same id, the [sync](plan-repo.md#prds) gives this PRD the next number, and the command prints that one.

## agi run prd remove

Removes a PRD from the plan repo, for everyone. Name it by its id, its URL or its `.md` file, which also works for a file
without a readable id. It prints the command that still shows the text, and the files of the plan repo that still name
the id:

```
Removed prds/web/checkout-coupons.md. agi removes it for everyone with its next push. git -C <clone> show <commit>:prds/web/checkout-coupons.md still shows it.
These files still name PRD-WEB-004: <files>
```

It exits 2 for a file outside the PRD folders (`<file> is not in the PRD folder of a product of the plan repo <host/path>`),
and 1 when the text of the file could not be committed yet, since removing it would lose it, and when somebody else
changed the PRD meanwhile, which brings it back. Prefer the status
`archived`.

## agi run prd find

Prints the local file of a PRD, found by its id or by its public URL, and exits 0.

**By id.** The id is uppercased, then matched to the product whose prefix it carries and whose rest is digits; with several candidates the longest prefix wins. The file is the `*.md` directly in `prd_path` whose frontmatter `id` is that id. A file with invalid frontmatter does not hide the others.

**By URL.** An argument starting with `http://` or `https://` is a URL. Its `#fragment` (`#r4`) and `?query` are dropped. A trailing `/`, the canonical form the docs site serves (`.../yoomi/<slug>/` or `.../yoomi/<slug>/#r4`), is dropped too, from the URL and from the template. Each product with a `url_template` is inverted: `{product}` is replaced by the product id, and `{slug}` matches one URL segment (anything except `/`, `?` and `#`). The whole URL must match, and a template with several `{slug}` needs them all equal. The file is the `*.md` directly in `prd_path` whose name without `.md` equals the slug, ignoring case.

Errors, all exit 1 unless noted:

| case | message |
| --- | --- |
| No argument or more than one (exit 2). | `run prd find needs exactly one PRD id or URL` |
| No product has the id prefix. | `no product has the id prefix of "<id>"; see agent-config run products list` |
| The product has no PRD with that id. | `no PRD with id "<id>" in <prd_path>` |
| None has the id, and a file has invalid frontmatter. | `no PRD with id "<id>" in <prd_path> that agi can read; <path>: <reason>` |
| Two files have the id. | `duplicate PRD id "<id>" in <pathA> and <pathB>` |
| No template matches the URL. | `no product url_template matches "<url>"` |
| Several products match the URL. | `url "<url>" matches the url_template of more than one product: a, b` |
| The URL matches but no file has the slug. | `no PRD file for slug "<slug>" in <prd_path>` |
| Several files differ only by case. | `several PRD files for slug "<slug>" in <prd_path>: <pathA>, <pathB>` |

## Exit codes

| code | when |
| --- | --- |
| 0 | The command did its work. |
| 1 | A file or folder cannot be read, `products.json` is invalid, ids are duplicated, nothing was found, the check failed or a secret was found. |
| 2 | Usage: unknown subcommand, a flag, a missing or extra argument, an invalid or unknown product id, or `new` or `remove` without a plan repo. |
