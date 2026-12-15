# Plugin hooks

`hooks.json` contains declarative middleware rules evaluated by Go around
tool execution. Supported actions in this learning implementation:

- `remind`: append a reminder to a successful tool result.
- `block_if_contains`: refuse a tool call whose JSON input contains the
  configured pattern.

Hooks are not arbitrary code execution. That is deliberate: a plugin that can
run any code needs sandboxing and review beyond this workshop subset.
