# agi run prd scan

`agi run prd scan <path>...` blocks on secrets in PRD files. It reads files and prints where it found something; it never prints the secret itself, never writes anything and never opens a network connection. The `/prd` action runs it on a PRD after every write. Like every `agi` command in a repository connected to a [plan repo](plan-repo.md#sync), it then shares what changed there, unless it finds a secret.

```
agi run prd scan <path>...
```

Each `<path>` is a file or a folder. A folder is walked recursively in sorted order and its `.git` folders are skipped. Every file is read line by line (lines count from 1) and each line reports at most one finding, its first matching pattern. The command takes no flag; any flag fails with exit 2: `--<flag> does not apply to run prd scan`, or for a flag of another command the name of that command.

## Output

One line per finding on stdout, in path then line order:

```
<path>:<line>: <kind>
```

Then, when there was at least one finding, stderr gets `error: run prd scan found <n> secret(s); remove them before committing`. A clean scan prints nothing.

## Exit codes

| code | when |
| --- | --- |
| 0 | No finding. |
| 1 | One or more findings, or a path that does not exist or cannot be read (`cannot scan <path>: ...`). |
| 2 | Usage: no argument (`run prd scan needs at least one file or folder`) or a flag. |

## Patterns

| kind | regexp | what it catches |
| --- | --- | --- |
| `private key` | `-----BEGIN [A-Z0-9 ]*PRIVATE KEY( BLOCK)?-----` | PEM private key headers: RSA, EC, OPENSSH, DSA, ENCRYPTED, PGP. |
| `AWS access key` | `(?:^\|[^A-Za-z0-9])(AKIA\|ASIA)[0-9A-Z]{16}\b` | AWS access key ids. |
| `GitHub token` | `\b(ghp\|gho\|ghu\|ghs\|ghr)_[A-Za-z0-9]{36,}\b` | GitHub personal, OAuth, user, server and refresh tokens. |
| `GitHub token` | `\bgithub_pat_[A-Za-z0-9_]{22,}\b` | GitHub fine-grained personal access tokens. |
| `Slack token` | `\bxox[abposr]-[A-Za-z0-9-]{10,}` | Slack API tokens. |
| `Slack token` | `https://hooks\.slack\.com/services/T[A-Z0-9]+/B[A-Z0-9]+/[A-Za-z0-9]+` | Slack incoming webhook URLs. |
| `.env secret` | `(?i)^\s*(export\s+)?[A-Za-z0-9_]*(SECRET\|TOKEN\|PASSWORD\|PASSWD\|API_KEY\|APIKEY\|PRIVATE_KEY\|ACCESS_KEY)[A-Za-z0-9_]*\s*=\s*(\S.*)$` | A `NAME=value` line whose name says it holds a secret and whose value is real. |

The list is `prd.Patterns` in `internal/prd/scan.go`. When several patterns match one line, the first in the table order is reported once.

### Placeholder exemption

For `.env secret`, the value is trimmed of spaces and one pair of surrounding quotes. It is a placeholder, and passes, when it is then empty or starts with `<` or `$`. So `API_KEY=<your key>`, `DB_PASSWORD=${DB_PASSWORD}`, `TOKEN=` and `SECRET=""` pass, while `DB_PASSWORD=hunter2` is reported. The other kinds have no exemption.
