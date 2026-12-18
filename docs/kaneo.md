# Kaneo

## Purpose

The package `internal/kaneo` is an HTTP API client for several Kaneo instances at once. There is no production caller yet; consumers arrive in a later epic.

## Addressing instances

An instance is `Instance{Name, URL}`. `Name` is a human label such as `work` and defaults to the normalized URL. The URL is normalized with `credentials.NormalizeURL`, so `https://K.example.com:443/` and `https://k.example.com` are the same instance. `Open` builds one client per instance, keyed by name, and fails on a duplicate name.

Request paths are relative to the instance: they must start with a single `/` and contain no `://`, no `#` fragment, no `.` or `..` segment (also when percent-encoded), no encoded `/` or `\` and no invalid escape. The query string is not checked. Redirects are refused, so a request never leaves the instance and a token is never forwarded; a 3xx response is returned as an error.

## Tokens

The token is read on every request from `~/.config/agent-config/credentials.json` (mode 0600), keyed by the normalized URL, with `credentials.ForPaths(p).Get(url)`. It is sent as `Authorization: Bearer <token>`. The client does not store the token, and it never appears in settings, repo files, logs or error messages. A token with a control character is rejected.

## HTTPS rule

Instances must use https. http is allowed only for `localhost` and `127.0.0.1`. The rule lives in one unexported function, `checkScheme`; RIG-171 moves it into a shared exported function.

## Errors

A non-2xx response returns `*kaneo.Error` with the instance, method, path and status code. A 401 names the instance and asks for a new token for it, and matches `kaneo.ErrUnauthorized` with `errors.Is`. A missing token wraps `kaneo.ErrNoToken`. A 2xx response larger than 10 MiB fails with an error. Errors never include a response body.

## Redaction

`kaneo.RedactHeader` returns a copy of a header with `Authorization`, `Proxy-Authorization`, `Cookie` and `Set-Cookie` replaced by `[REDACTED]`. When a logger is given, each request is logged at Debug level with the redacted headers.

## Configuration screen

The Configuration screen arrives with RIG-147, whose author appends its section below.
