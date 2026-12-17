# Plan settings

Plans are always JSON. The settings only choose how plan work is tracked: the tracking mode, and
the Kaneo instance and project. There is no storage-mode setting.

## Files and precedence

A later layer wins field by field. A field a layer leaves out falls through to the layer below it.
Tracking defaults to `local` when no layer sets it.

| Layer | Level | File | Committed |
| --- | --- | --- | --- |
| 1 | global (lowest) | `plans` and `kaneoInstances` members of `config.json` in `$XDG_CONFIG_HOME/agent-config/` (default `~/.config/agent-config/config.json`) | no |
| 2 | repo / team | `.plans/settings.json` in the current checkout | yes |
| 3 | personal (highest) | `.plans/settings.local.json` in the main checkout | no, gitignored (`.plans/.gitignore` lists it) |

The personal file lives in the main checkout, so every linked worktree of the repo shares it (a bare repository's worktrees each keep their own).

## Fields

- `tracking`: `local`, `git` or `kaneo`.
- `kaneo.url`: http or https URL of the Kaneo instance.
- `kaneo.instance`: name of an entry in the global `kaneoInstances` list. Set `url` or `instance`,
  not both. Either one sets the instance URL.
- `kaneo.project`: the Kaneo project.

Example repo file:

```json
{
  "tracking": "kaneo",
  "kaneo": { "instance": "work", "project": "RIG" }
}
```

Example global `config.json` excerpt:

```json
{
  "plans": { "tracking": "local" },
  "kaneoInstances": [{ "name": "work", "url": "https://kaneo.example.com" }]
}
```

## Validation

These fail with a message that names the file and the field:

- unknown fields
- unknown values
- empty strings
- non-http URLs
- an unknown instance name

For example: `/path/to/repo/.plans/settings.json: tracking: unknown value "svn" (want local, git or kaneo)`.

Any field whose name contains `token` is rejected. Kaneo tokens never go in these files.

An invalid `plans` or `kaneoInstances` in `config.json` does not stop the config from loading for
everything else. The error appears when plan settings are resolved. Saving the config keeps the
recognized values and drops unknown and token fields, values of the wrong type (for example a number
for `tracking`), and `kaneoInstances` entries missing a string `name` or `url`. A `config.json` with
no plan settings and no Kaneo instances saves exactly as before.
