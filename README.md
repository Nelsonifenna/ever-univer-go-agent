# Ever Univer Go Agent

[![CI](https://github.com/Nelsonifenna/ever-univer-go-agent/actions/workflows/ci.yml/badge.svg)](https://github.com/Nelsonifenna/ever-univer-go-agent/actions/workflows/ci.yml)

A small CLI agent in Go, built while preparing for Ever Univer Workshop 3,
"What Harness² Can Do".

The program sends your request and the conversation history to a model. The
model can ask for three file tools. Go runs the tool inside one practice
directory, sends the result back, and the loop continues until the model
answers.

```text
You -> agent loop -> model
          ^            |
          |            v
      tool result   tool call
          |            |
          +--- Go file tools (practice/ only)
```

Tools:

- `list_files`: list the practice directory, sensitive files omitted
- `read_file`: read a UTF-8 text file
- `edit_file`: replace one exact piece of text, or create a new file

## Status

Honest status, so nobody has to guess:

- Offline demo: verified. It lists, reads, edits, and reads back
  `sample.txt` on a temporary copy.
- Tests: unit tests cover the loop, tools, path safety, and provider request
  and response conversion against local mock servers.
- Real model run: not verified yet. That needs a provider key and model ID
  set locally.
- Harness²: a practical learning subset is implemented: harness files,
  loader and validator, skill, allowlisted script, reviewer subagent, plugin
  hooks, run recording, deterministic editor probes with KEEP_BASE, and a
  benchmark suite. It is not the full recursive LLM editor system. See
  [`docs/HARNESS2_PLAN.md`](docs/HARNESS2_PLAN.md) and
  [`docs/WHAT_HAPPENED.md`](docs/WHAT_HAPPENED.md).
- Audit: the first published version was reviewed and several real bugs were
  found and fixed. See [`docs/AUDIT_NOTES.md`](docs/AUDIT_NOTES.md).

## Quick start: offline demo

Install Go 1.23 or newer from <https://go.dev/dl/>, then:

```bash
git clone https://github.com/Nelsonifenna/ever-univer-go-agent.git
cd ever-univer-go-agent
go run . -demo
```

The demo uses a deterministic offline provider. It is not an LLM and needs no
API key. It runs on a temporary copy of `practice/`, so your Git working
tree stays clean. If a step fails, it says so instead of claiming success.

## Run with a real model

Keys are read from environment variables only. The program does not load
`.env` files. Never commit a key or paste one into chat.

Anthropic, macOS or Linux:

```bash
export ANTHROPIC_API_KEY="your-key-here"
export ANTHROPIC_MODEL="your-model-id"
go run . -provider anthropic
```

OpenAI-compatible, macOS or Linux:

```bash
export OPENAI_API_KEY="your-key-here"
export OPENAI_MODEL="your-model-id"
export OPENAI_BASE_URL="https://api.openai.com/v1"
go run . -provider openai
```

Windows PowerShell uses the same names:

```powershell
$env:ANTHROPIC_API_KEY = "your-key-here"
$env:ANTHROPIC_MODEL = "your-model-id"
go run . -provider anthropic
```

Base URLs must use HTTPS, except for localhost. That protects the API key
from being sent in plaintext.

One request without interactive chat:

```bash
go run . -provider anthropic -once "Find sample.txt, read it, change Status: TODO to Status: DONE, and verify the edit."
```

Flags: `-root`, `-provider`, `-model`, `-base-url`, `-demo`, `-once`,
`-max-steps`, `-version`, `-harness`, `-validate-harness`, `-benchmark`,
`-harness-probe`, `-apply`, `-record`. Interactive commands: `/history`,
`/help`, `/exit`.

Harness and benchmark checks, no API key needed:

```bash
go run . -validate-harness
go run . -benchmark
go run . -harness-probe
```

Runs are recorded under `runs/<run-id>/` by default. That folder is
gitignored. Use `-record=false` to turn recording off.

## Safety, in plain terms

- The file tools only accept relative paths inside the practice directory,
  after symlink resolution. Edits refuse symlinked targets.
- Sensitive paths such as `.env`, `.git`, and private keys are denied and
  omitted from listings.
- Anything readable in the practice directory may be sent to the model
  provider. Keep that folder small and free of secrets.
- Edits must match exactly once. There is no shell tool.
- There is no approval prompt before each edit yet, and a real model can
  still make a wrong edit inside the practice directory. Use copies of files
  you care about, or run the project in a sandbox such as a Docker sandbox
  with only this project mounted.

More detail: [`SECURITY.md`](SECURITY.md).

There is deliberately no public website version. Exposing `edit_file` and a
model API key on the open internet would be unsafe.

## How it works

- [`docs/EXPLANATION.md`](docs/EXPLANATION.md) walks through the checked run
  step by step: request, history, tool call, tool result, edit, read-back.
- [`guide.md`](guide.md) is the study guide for Workshops 1 to 4, with
  exercises to do yourself.
- [`docs/WHAT_HAPPENED.md`](docs/WHAT_HAPPENED.md) explains in plain
  language what was built, what it proves, and what it does not prove.
- [`docs/HARNESS2_PLAN.md`](docs/HARNESS2_PLAN.md) maps the eight Harness²
  components onto this codebase and records what is implemented.
- [`docs/QUESTIONS.md`](docs/QUESTIONS.md) lists open questions for the
  workshop.
- [`docs/AUDIT_NOTES.md`](docs/AUDIT_NOTES.md) records bugs found in review
  and how they were fixed.

```text
agent.go             Loop, history, tool dispatch, plugin hooks
harness.go           Harness loader, validator, skill, script, subagent, recording
benchmark.go         Workshop 4 benchmark suite
probe.go             Editor candidates, isolated probes, compose decision
harness/             C1 to C8 harness components
tools.go             list_files, read_file, edit_file, path safety
providers.go         Anthropic and OpenAI-compatible connections
demo.go              Offline demo provider
main.go              Flags, validation, interactive chat
practice/sample.txt  File used by the workshop check
```

## Development

```bash
gofmt -w .
go vet ./...
go test -race -count=1 ./...
```

Standard library only. No third-party dependencies.

## Licence

MIT. See [`LICENSE`](LICENSE).

## Sources

- Ever Univer preparation guide: <https://everuniver.github.io/llms.txt>
- Thorsten Ball, "How to Build an Agent":
  <https://ampcode.com/notes/how-to-build-an-agent>
- Amp, "Context Management": <https://ampcode.com/guides/context-management>
- Ever Univer recursive agent practice notes:
  <https://gist.github.com/ilyar/1b74d64dc14332f9483c861b0d2dfd36>
- Harness² project: <https://harness2.github.io/>
- Harness² reference implementation:
  <https://github.com/google-research/harness2>
