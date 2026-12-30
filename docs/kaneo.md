# Kaneo

## The Kaneo mode

`agi install track --tracking kaneo --url <url>` makes Kaneo the tracker of your plans and gives your agents what they need for it, in the scope you install it in (your user, or a repository with `--project <dir>`):

- the skill `kaneo-work-tracking`: stories, estimates, labels, dependencies, branches and pull requests;
- the agent `kaneo-scribe`, on a cheap model, which saves and reads tickets;
- a block of rules in the instructions file of each runtime;
- the MCP server `kaneo`, at `<url>/api/mcp`. Each runtime signs in to it by itself; `agi` saves no token for it.

It is one of the modes of the [Track progress item](settings.md#the-track-progress-item). Choosing another mode, there or in the Configuration screen, takes these parts out again. When you choose `kaneo` in the Configuration screen and no address is saved yet, everything but the MCP server is installed, and the screen names the command that adds it.

The rules of your user count in every repository that does not set another `tracking`.

`agi` never copies plans, tickets or progress between a plan repo and Kaneo, in either direction. A plan is tracked in one place: `agi run plan progress` reads Kaneo for a plan whose `tracker` is `kaneo`, and never writes to it. Your agent writes tickets, through the MCP server.

The `kaneo` item of v0.36.0 and older became this mode: see [From the kaneo item](upgrading.md#from-the-kaneo-item).

## The client

The package `internal/kaneo` is an HTTP API client for several Kaneo instances at once. `agi run plan progress` reads tasks with it. It is not the MCP server, which your agent uses.

## Addressing instances

An instance is `Instance{Name, URL}`. `Name` is a human label such as `work` and defaults to the normalized URL. The URL is normalized with `credentials.NormalizeURL`, so `https://K.example.com:443/` and `https://k.example.com` are the same instance. `Open` builds one client per instance, keyed by name, and fails on a duplicate name.

Request paths are relative to the instance: they must start with a single `/` and contain no `://`, no `#` fragment, no `.` or `..` segment (also when percent-encoded), no encoded `/` or `\` and no invalid escape. The query string is not checked. Redirects are refused, so a request never leaves the instance and a token is never forwarded; a 3xx response is returned as an error.

## Tokens

The token is read on every request from `~/.config/agent-config/credentials.json` (mode 0600), keyed by the normalized URL, with `credentials.ForPaths(p).Get(url)`. It is sent as `Authorization: Bearer <token>`. The client does not store the token, and it never appears in settings, repo files, logs or error messages. A token with a control character is rejected.

## HTTPS rule

Kaneo URLs must use https; http is allowed only for `localhost` and `127.0.0.1`. The rule lives in `credentials.CheckScheme`. `credentials.NormalizeURL` enforces it, so the credentials store, the client and the Configuration screen apply it, and the config loader applies it to every `kaneoInstances` URL.

An already-saved `kaneoInstances` entry with a remote http URL is reported, not loaded silently: the configuration file still loads, but plan settings and the Configuration screen report the error (prefixed "the saved plans setting is not valid") and the client refuses the instance. The error names the entry and the instance, never the token or the URL, for example `kaneoInstances[0].url: Kaneo instance "work": invalid Kaneo URL: must use https (http is allowed only for localhost and 127.0.0.1)`. Fix it by changing the URL to https in config.json. A token saved under the old http key is no longer reachable and must be saved again for the https URL.

Plans' `kaneo.url` setting is not covered by this rule.

## Errors

A non-2xx response returns `*kaneo.Error` with the instance, method, path and status code. A 401 names the instance and asks for a new token for it, and matches `kaneo.ErrUnauthorized` with `errors.Is`. A missing token wraps `kaneo.ErrNoToken`. A 2xx response larger than 10 MiB fails with an error. Errors never include a response body.

## Redaction

`kaneo.RedactHeader` returns a copy of a header with `Authorization`, `Proxy-Authorization`, `Cookie` and `Set-Cookie` replaced by `[REDACTED]`. When a logger is given, each request is logged at Debug level with the redacted headers.

## Leak test

`internal/kaneo/leak_test.go` (`TestTokenLeakTwoInstances`) and `internal/tui/configscreen/kaneo_leak_test.go` (`TestKaneoTokenLeakEndToEnd`) store a random canary token per instance, run both instances through every outcome, and look for the canaries in these sinks:

1. every file under the temp HOME and repo other than `credentials.json`;
2. Kaneo tab render output at every step (configscreen test);
3. status and error lines of the screen (configscreen test);
4. client errors, through `Error()` and `%v`/`%+v`/`%#v`/`%q`, for success, 401, 403, 500, non-https, no token and transport error;
5. the client's `String()`, `GoString()` and `%v`/`%+v`/`%#v`;
6. a Debug `slog` logger buffer;
7. captured `os.Stdout` and `os.Stderr`;
8. each test server, which must only receive its own instance's token.

Both tests also check that `credentials.json` holds the expected tokens (not the removed ones) with mode 0600.

## Configuration screen

The Configuration screen (agi TUI) has a Kaneo tab next to Global and Repository. It lists every configured instance with its name, URL and whether a token is saved ("(token saved)" or "(no token)"), plus an "Add instance" row.

Add instance asks for a name, the instance URL, then the API token. Enter moves to the next step; esc cancels the whole entry and saves nothing. Names must be unique. URLs must follow the [HTTPS rule](#https-rule), with no credentials, query or fragment, and are saved in normalized form (the same normalization as the credentials store).

Enter on an instance row replaces its token.

Storage: name and URL go to `kaneoInstances` in the user configuration file (`~/.config/agent-config/config.json`, or under `$XDG_CONFIG_HOME`). The token goes only to `~/.config/agent-config/credentials.json` (mode 0600), keyed by the normalized URL, through the credentials store. The config file never holds a token; the loader rejects token fields in it.

Masked entry: the token field reuses the shared masked secret input (`internal/tui/secretinput`). The screen shows one mask symbol per typed character ("•", or "*" in accessible mode), never the token. The buffer is wiped after saving or cancelling, and status and error lines never include it. Leaving the token empty while adding saves the instance without a token.

Removing an instance: `d` (or `delete`) on an instance row asks for confirmation. `y` removes; `n` or esc keeps; no other key removes. Removal deletes the stored token first, then removes the entry from `kaneoInstances`. If the token cannot be deleted, the instance stays listed with the error so `d` retries, and no orphan token is left behind. If the config cannot be saved after the token is deleted, the instance stays listed without a token and `d` again finishes the removal. When another instance uses the same URL, the token is kept for it. Status and error lines never include the token.
