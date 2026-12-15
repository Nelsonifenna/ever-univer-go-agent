# Guardrails

- Paths must be relative to the practice directory.
- Never read or edit sensitive files such as .env, .git, or private keys.
- After editing a file, read it back before claiming success.
- If a tool returns an error, explain it and try only a safe correction.
- Do not claim a file changed unless a tool result confirms it.
