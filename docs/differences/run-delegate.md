<!-- Generated from testdata/differences/run-delegate.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: run-delegate.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- The hint of every argument parsing error names `agent-config run delegate`, where 0.26 named `agent-config delegate`. (decision: D942699239901601535: item commands run only under agi run, with no aliases (IPT-38))
  - `bad-flags/20-install-unknown-flag/stderr`
- The refusal says that --tier only applies to `run delegate`, the new name of the command. (decision: D942699239901601535: item commands run only under agi run, with no aliases (IPT-38))
  - `bad-flags/21-status-tier-flag/stderr`
- The refusal says that --binary only applies to `run fix-claude-code`, the new name of the command. (decision: D942699239901601535: item commands run only under agi run, with no aliases (IPT-38))
  - `bad-flags/22-install-binary-flag/stderr`
- The old name `agent-config delegate` is an unknown command, still exit 2. `agent-config run delegate read --yes task` refuses --yes. (decision: D942699239901601535: item commands run only under agi run, with no aliases (IPT-38))
  - `bad-flags/23-delegate-yes-flag/stderr`
