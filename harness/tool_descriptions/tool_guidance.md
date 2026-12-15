# Tool guidance

- list_files: discover what exists. Start here when the file name is unsure.
- read_file: inspect a text file before editing it.
- edit_file: replace text that occurs exactly once.
- skill: load a named procedure, for example verified-file-edit, when a task
  needs a careful sequence.
- run_script: run only allowlisted deterministic checkers, for example
  scripts/check_sample.py, when a result can be checked by code.
- task: ask the reviewer subagent for a fresh-context, read-only check.
