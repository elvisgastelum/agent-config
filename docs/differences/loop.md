<!-- Generated from testdata/differences/loop.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: loop.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- StorePRLine names the plan folder (.plans/<MM-yyyy>/<slug>) instead of plan.sqlite. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/loop/texts/storePrLine`
- SetStatus is a plain UPDATE run through agi run query: no PRAGMA busy_timeout and foreign_keys write prefix. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/loop/texts/setStatus`
- SetEpicMerged is a plain UPDATE run through agi run query: no PRAGMA busy_timeout and foreign_keys write prefix. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/loop/texts/setEpicMerged`
- PRDelivery names the plan folder in the store PR line and writes tickets.pr_url and the session end with agi run query --project <main checkout root> --plan <plan id>. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/loop/texts/prDelivery`
- EpicClosingStep writes epics.pr_url and epics.merged_at with agi run query instead of sqlite3 and the PRAGMA write prefix. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/loop/texts/epicClosingStep`
- The model routing table says store reads and writes go through agi run query with the main checkout root and plan id, not the absolute store path and the PRAGMA write prefix. Workers reach the ladder agents through agi run delegate instead of agent-config delegate. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/loop/texts/modelRouting/**`
- StoreAccess finds the plans through agi run query, has a wave query for the tickets of the current repository, and describes reads and writes through agi run query --project <main checkout root> --plan <plan id>: no sqlite3, no PRAGMA write prefix, no python3 fallback sentence and no migration paragraph. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/loop/texts/storeAccess`
