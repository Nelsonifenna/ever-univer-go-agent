# Audit notes, 13 December 2026

After the first version was published, the project was reviewed as a
reviewer would read it: code first, claims second. The review found real
problems. This note records what was wrong and what changed, because the
fixes are part of the learning.

## Bugs found and fixed

1. **Edit through a symlink.** `read_file` resolved symlinks correctly, but
   `edit_file` only checked the parent directory. A symlinked file inside
   the practice folder could have modified a file outside it, and a dangling
   symlink could have created an outside file. Edits now refuse symlinked
   targets, with regression tests.

2. **Sensitive files were readable.** Listing skipped `.git`, but reading
   `.git/config`, `.env`, or a private key inside the root was still
   possible, and tool results are sent to the model provider. Sensitive
   paths are now denied and omitted from listings.

3. **A failed turn could poison the session.** If the provider failed after
   a tool call, history could contain tool calls with no matching results,
   which model APIs reject on the next request. Failed turns now end with a
   clear failure note so the history shape stays valid and tool side effects
   remain visible.

4. **The demo could claim false success.** The offline demo followed a fixed
   step counter. With `sample.txt` missing, it still printed "Done". The
   demo now inspects tool results and reports failure honestly. It also runs
   on a temporary copy so the quick start does not dirty the Git tree.

5. **Empty results could break provider payloads.** Reading an empty file
   produced a tool result whose content field disappeared during JSON
   encoding. Provider messages now serialize empty content explicitly.

6. **Truncated model responses were not checked.** A response cut off by a
   length limit could contain a partial tool call. Stop and finish reasons
   are now validated before any tool runs.

7. **Configuration failed too late.** Missing keys, plaintext HTTP base
   URLs, unknown commands, and stray arguments now fail early with a clear
   message instead of after a banner or a paid model request.

8. **Small correctness issues.** Empty directories listed as `null` instead
   of `[]`, tool inputs accepted trailing JSON and missing required fields,
   terminal escape sequences in file contents were printed raw, and display
   truncation could split a UTF-8 character. All are fixed and tested.

## Presentation changes

- The README now states plainly what is verified and what is not: demo and
  mock-provider tests pass, a real model run is still pending, and Harness²
  is a plan, not an implementation.
- The misleading `.env.example` was removed. The program reads environment
  variables; it does not load `.env` files.
- CI runs formatting, vet, and race-enabled tests on two Go versions.
- Security limits are written down in `SECURITY.md`, including the fact that
  there is no per-edit approval prompt yet.

## Still open

- A real Anthropic or OpenAI-compatible run with a locally configured key.
- A licence decision for the repository.
- Harness² step 1: extracting the system prompt, guardrails, memory, and
  tool guidance into harness files with a validator.
