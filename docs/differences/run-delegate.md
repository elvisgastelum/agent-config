<!-- Generated from testdata/differences/run-delegate.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: run-delegate.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- The hint of every argument parsing error names `agent-config run delegate`, where 0.26 named `agent-config delegate`. (decision: D942699239901601535: item commands run only under agi run, with no aliases (IPT-38))
  - `bad-flags/20-install-unknown-flag/stderr`
- The refusal says that --tier only applies to `run delegate`, the new name of the command. (decision: D942699239901601535: item commands run only under agi run, with no aliases (IPT-38))
  - `bad-flags/21-status-tier-flag/stderr`
- The refusal says that --binary only applies to `run fix-claude-code`, the new name of the command. (decision: D942699239901601535: item commands run only under agi run, with no aliases (IPT-38))
  - `bad-flags/22-install-binary-flag/stderr`
- The old name `agent-config delegate` prints the new command and the item to install, still exit 2. `agent-config run delegate read --yes task` refuses --yes. (decision: D942699239901601535: item commands run only under agi run, with no aliases (IPT-38))
  - `bad-flags/23-delegate-yes-flag/stderr`
- The old name `agent-config delegate` exits 2 and prints the new command and the item to install on stderr, also with --help. `agent-config run delegate --help` prints its help. (decision: D942700208571925515: an old command name exits 2 and prints the new command and the item to install (IPT-43))
  - `help/14-help-delegate/stdout`
  - `help/14-help-delegate/stderr`
  - `help/14-help-delegate/exit_code`
- The old name `agent-config fix-claude-code` exits 2 and prints the new command and the item to install on stderr, also with --help. `agent-config run fix-claude-code --help` prints its help. (decision: D942700208571925515: an old command name exits 2 and prints the new command and the item to install (IPT-43))
  - `help/18-help-fix-claude-code/stdout`
  - `help/18-help-fix-claude-code/stderr`
  - `help/18-help-fix-claude-code/exit_code`
