---
title: Quick start
summary: Install agi, try one item, then remove it again
order: 20
---
See what an item would write, then install it:

```sh
# Look first: this writes nothing.
agi install planning --dry-run   # shows the plan
agi install planning
echo "# not a comment"  # a comment
```

agi answers with a list like this:

```output
planning  claude  user  installed
  ~/.claude/skills/planning/SKILL.md                                                     written
```

In your agent, type:

```
/planning Members can export their bookings as a CSV file
```

---

Take it out again with `agi uninstall planning`.
