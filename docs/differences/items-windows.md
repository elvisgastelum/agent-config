<!-- Generated from testdata/differences/items-windows.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: items-windows.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- The hook matcher gains PowerShell on Windows (intended Windows difference from the TypeScript golden). (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `unit/brief/constants/BRIEF_GUARD_MATCHER`
  - `unit/planning/constants/PLANNING_GUARD_MATCHER`
  - `unit/brief/ops/*/claude/*/matcher`
  - `unit/planning/ops/claude/**/matcher`
- The hook op's label names its matcher, which gains PowerShell on Windows (intended Windows difference from the TypeScript golden). (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `unit/brief/ops/*/claude/*/label`
  - `unit/planning/ops/claude/**/label`
- Op paths are built with filepath.Join (backslashes) against forward-slash golden paths. (decision: docs/windows.md (RIG-60): Quoting and backslashes)
  - `unit/planning/ops/**/path`
