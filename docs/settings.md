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

## Configuration screen

The TUI main menu has a "Configuration" entry, after "Doctor", that opens the Configuration screen.
The screen has tabs. Only the Global tab exists today. A Repository tab with Team and Personal
sections is planned (RIG-142) and covers the same scope that `--project` selects.

The Global tab lists the four presets and what each one sets. A preset sets only `plans.tracking`:

| Preset | Sets `plans.tracking` |
| --- | --- |
| `solo` | `local` |
| `team` | `git` |
| `solo-with-kaneo` | `kaneo` |
| `team-with-kaneo` | `kaneo` |

Pressing enter on a preset saves it to the global layer, the `plans` member of `config.json` (see
[Files and precedence](#files-and-precedence)). Among the settings agent-config understands, only
`plans.tracking` changes. The Kaneo instance, URL and project are left as they are. The file is
rewritten in the normal format, so members this version does not recognize are dropped.

- The current preset is recomputed from the saved tracking value, not stored.
- `solo-with-kaneo` and `team-with-kaneo` both save `plans.tracking = kaneo`, and nothing in the
  settings tells them apart. So when tracking is `kaneo`, the screen marks both rows as current and
  starts the cursor on `team-with-kaneo`. This is deliberate.
- When `config.json` is not valid JSON or not a JSON object, or when its `plans` or
  `kaneoInstances` member does not parse, the tab shows the error and refuses to save, so a bad
  file is never overwritten. Fix the file and open the screen again.

Keys: left or right (or tab) switch tabs, up and down move the cursor, enter saves, and esc goes back.

There is no storage-mode control. Plans are always JSON.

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
