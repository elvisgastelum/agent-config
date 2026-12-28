# The prd command group

`agi run prd` numbers new PRDs and finds existing ones. It reads `products.json` (see [products.md](products.md)): `prd_path` says where a product keeps its PRDs and `url_template` says where they are published. agent-config knows only paths and URL templates; it never downloads anything and never opens a network connection.

```
agi run prd id <product>
agi run prd find <id|url>
agi run prd check <file>
agi run prd scan <path>...
```

Installed at the same scope as `planning` or `design-source-of-truth`, the prd catalog item adds a section to each: `/planning` takes a ready PRD as its input, and the design skill gets **PRD rules**, which reads the PRD's status with `agi run prd find` at run time, traces its rules in the design gates, keeps the backend track at least suggested while the PRD is ready and resolves the PRD's `figcraft:` links against the `design_root` that `agi run products list --json` prints. At another scope it adds nothing.

The prd catalog item is stable: `agi catalog` lists it on every channel, and `agi install prd` and `agi uninstall prd` add and remove it like any other item. `/planning` and the design skill get their PRD sections only where prd is installed. The `agi run prd` commands need the prd or the sprint item installed. Uninstalling prd keeps `products.json` and every PRD: they are your data, and `/sprint` and the `agi` commands read them too.

`agi run prd check` is the mechanical ready gate of one PRD file and needs no `products.json`; see [prd-check.md](prd-check.md).

The subcommands take no flag. Any flag fails with `--<flag> does not apply to prd <sub>` (exit 2). Only `*.md` regular files directly in `prd_path` count: subfolders such as `templates/` are skipped. A file counts as a PRD when it has frontmatter (a block between a first line `---` and the next `---`) with a non-empty `id`. `id` and `find` read every `*.md` file directly in `prd_path` and refuse (exit 1), naming the file, when any of them has invalid frontmatter or a duplicate id.

Without a subcommand, or with an unknown one, they fail with exit code 2:

```
prd needs a subcommand: id, find, check or scan
unknown prd subcommand "<name>"; expected id, find, check or scan
```

## agi run prd id

Prints the next free PRD id of a product and exits 0.

- The prefix is `PRD-` plus the product id in uppercase: `yoomi` gives `PRD-YOOMI-`, `yoomi-pos` gives `PRD-YOOMI-POS-`.
- The number is the highest one found among the ids with that prefix, plus 1, in 3 digits: `PRD-YOOMI-004`. An empty folder gives `PRD-YOOMI-001`.
- Gaps are never filled and ids are never reused: with `001` and `003` the next is `004`.
- Ids with another prefix are ignored.
- Two files with the same `id` anywhere in `prd_path` are an error: `duplicate PRD id "<id>" in <pathA> and <pathB>` (`pathA` sorts first).
- An id with the product prefix whose rest starts with a letter belongs to another product with a longer prefix (`PRD-YOOMI-POS-005` for product `yoomi`) and is skipped.
- An id with the product prefix whose rest starts with a digit but is not all digits fails with `<path>: id "<id>" does not end in a number after <prefix>`.
- A frontmatter that is not valid YAML or is not closed fails with `<path>: <reason>`.

It needs exactly one argument, a valid product id: `run prd id needs exactly one product id`. An id missing from `products.json` fails with `product "<id>" not found; see agent-config run products list`.

## agi run prd find

Prints the local file of a PRD, found by its id or by its public URL, and exits 0.

**By id.** The id is uppercased, then matched to the product whose prefix it carries and whose rest is digits; with several candidates the longest prefix wins. The file is the one whose frontmatter `id` is that id.

**By URL.** An argument starting with `http://` or `https://` is a URL. Its `#fragment` (`#r4`) and `?query` are dropped. A trailing `/`, the canonical form the docs site serves (`.../yoomi/<slug>/` or `.../yoomi/<slug>/#r4`), is dropped too, from the URL and from the template. Each product with a `url_template` is inverted: `{product}` is replaced by the product id, and `{slug}` matches one URL segment (anything except `/`, `?` and `#`). The whole URL must match, and a template with several `{slug}` needs them all equal. The file is the `*.md` directly in `prd_path` whose name without `.md` equals the slug, ignoring case.

Errors, all exit 1 unless noted:

| case | message |
| --- | --- |
| No argument or more than one (exit 2). | `run prd find needs exactly one PRD id or URL` |
| No product has the id prefix. | `no product has the id prefix of "<id>"; see agent-config run products list` |
| The product has no PRD with that id. | `no PRD with id "<id>" in <prd_path>` |
| No template matches the URL. | `no product url_template matches "<url>"` |
| Several products match the URL. | `url "<url>" matches the url_template of more than one product: a, b` |
| The URL matches but no file has the slug. | `no PRD file for slug "<slug>" in <prd_path>` |
| Several files differ only by case. | `several PRD files for slug "<slug>" in <prd_path>: <pathA>, <pathB>` |

## Exit codes

| code | when |
| --- | --- |
| 0 | The id or path was printed. |
| 1 | `products.json` cannot be read or is invalid, `prd_path` cannot be read, a PRD has invalid frontmatter, ids are duplicated, or nothing was found. |
| 2 | Usage: unknown subcommand, a flag, a missing or extra argument, an invalid or unknown product id. |

## Later subcommands

[docs/prd-scan.md](prd-scan.md) specifies the subcommand that joins this group later.
