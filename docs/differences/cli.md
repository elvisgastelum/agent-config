<!-- Generated from testdata/differences/cli.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: cli.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- Go prints its own build version (internal/version.Version, 0.30.0-replay in the replay) in the help banner and in --version, where TS printed 0.26.0. Go's help also lists the Go-only plan, plan new, plan import, plan export, plan progress, plan publish and query commands, which TS 0.26 did not have. It also lists `run` and puts the item commands after the core commands. (decision: parity)
  - `help/0[1-46-9]-*/stdout`
- Go prints its own build version (internal/version.Version, 0.30.0-replay in the replay) in the help banner, where TS printed 0.26.0. Go's help also lists the Go-only plan, plan new, plan import, plan export, plan progress, plan publish and query commands, which TS 0.26 did not have. It also lists `run` and puts the item commands after the core commands. (decision: parity)
  - `help/1[0-8]-*/stdout`
- The help banner printed before the no-TTY error carries Go's build version (0.30.0-replay in the replay) where TS printed 0.26.0. Go's help also lists the Go-only plan, plan new, plan import, plan export, plan progress, plan publish and query commands, which TS 0.26 did not have. It also lists `run` and puts the item commands after the core commands. (decision: parity)
  - `bad-flags/06-no-args-no-tty/stderr`
