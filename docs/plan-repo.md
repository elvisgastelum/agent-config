# Plan repo

A plan repo is one git repository in which a team keeps the plans, PRDs and sprint pages of all its
code repos. This page describes its settings file. No command uses a plan repo yet.

## Settings file

`plan-repo.json` at the root of the plan repo, committed:

```json
{
  "format": 1,
  "minAgiVersion": "0.37.0",
  "products": [
    { "id": "yoomi", "name": "Yoomi", "urlTemplate": "https://prd.example.com/{product}/{slug}" }
  ],
  "hosts": { "github.com": "github", "gitlab.example.com": "gitlab" },
  "sprintDays": 14,
  "eventRetentionDays": 30
}
```

| Key | Required | Default | Meaning |
| --- | --- | --- | --- |
| `format` | yes | | The format of the plan repo. This `agi` reads format 1 |
| `minAgiVersion` | yes | | The oldest `agi` that may read or write the plan repo, written as in [Minimum agi version](settings.md#minimum-agi-version) |
| `products` | no | none | The products of the team. `id` is required and unique: 1 to 32 lowercase letters, digits and hyphens, starting with a letter and not ending with a hyphen. It names a folder, so names that Windows reserves, such as `con`, are refused. `name` has at most 100 characters. `urlTemplate` is the page of a PRD: an http or https URL that contains `{slug}` and may contain `{product}` |
| `hosts` | no | none | The kind of git server behind a host: `github`, `gitlab`, `gitea`, or `git` for plain git. Write the host in lower case, without a port |
| `sprintDays` | no | 14 | The length of a sprint, from 1 to 366 days |
| `eventRetentionDays` | no | 30 | How long folded events are kept after a compaction, from 1 to 3650 days |

The file is refused when it holds an unknown key, a key that is set twice or a value of the wrong
type, when it is larger than 256 KiB, and when it is not a regular file.

A code repo names its plan repo and its product with [`planRepo`](settings.md#plan-repo).

## Which agi may use it

`agi` checks `format` and `minAgiVersion` before anything else in the file. It neither reads nor
writes the plan repo when it is older than the minimum, and says which version is needed, which one
is running, and the channel to switch to with the command. It also refuses a newer `format`: the
message names both format numbers and `agi self-update`.

Raise `minAgiVersion` when the team starts to use something that older versions do not know, and
update every machine first.

An untagged build, such as one from a plain `go build`, or a snapshot has no release version to
compare. It may use a plan repo whose `format` it knows, and says each time that it was not checked
against the minimum. A `make install` build from a clone with tags counts as the release it starts
from, and is checked.
