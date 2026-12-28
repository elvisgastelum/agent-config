<!-- Generated from testdata/differences/windows/doctor-windows.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: windows/doctor-windows.yaml

Part of the [intentional differences](../../intentional-differences.md) from TypeScript 0.26.

- One Windows-only line between `gentle-ai` and `managed files`: `git bash` (found, <GIT_BASH_PATH>, or the Git for Windows warning). (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `*/*-doctor/stdout`
- One Windows-only check record between `gentle-ai` and `managed files`: `git bash`, as in the text doctor. (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `*/*-doctor-json/stdout`
