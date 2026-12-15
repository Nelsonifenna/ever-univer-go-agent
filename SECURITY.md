# Security notes

This is a learning project, not a hardened production agent.

## What the tools can do

The model can request three file tools inside one practice directory:
`list_files`, `read_file`, and `edit_file`. There is no shell tool.

Anything readable under the practice directory may be sent to the configured
model provider as a tool result. Keep the practice directory small and free
of secrets.

## Protections in place

- Relative paths only, confined to the practice directory after symlink
  resolution.
- `edit_file` refuses symlinked targets, including dangling symlinks.
- Sensitive paths are denied and omitted from listings, including `.env`
  files, `.git`, SSH and cloud credential folders, and common private key
  files.
- Edits must match exactly once and are written through a temporary file
  plus rename.
- Reads and edits are limited to 256 KiB of UTF-8 text.
- API keys come from environment variables, are never printed, and provider
  base URLs must use HTTPS unless they point at localhost.
- Provider redirects are refused so credential headers are not forwarded.

## Known limits

- A real model can still make a wrong edit inside the practice directory.
  Use a copy of files you care about, or run the project in a sandbox.
- Harness scripts are allowlisted Python checkers under `harness/scripts/`,
  run with python3, a timeout, validated arguments, the practice directory
  as working directory, and a minimal environment. There is still no general
  shell tool.
- The reviewer subagent gets fresh history and read-only tools only.
- Plugin hooks are declarative rules, not arbitrary code execution.
- Run recordings under `runs/` contain the task, trajectory, result, and a
  harness manifest. They must not contain API keys. The folder is gitignored.
- There is no approval prompt before each edit yet.
- There is no retry or backoff for provider rate limits yet.
- Extended thinking and provider-specific reasoning blocks are not preserved
  across turns.

If you find a way for a tool to escape the practice directory or read a
denied sensitive path, please open an issue with the smallest reproduction
you can share, without including real secrets.
