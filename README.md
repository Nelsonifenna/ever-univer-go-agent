# Ever Univer Go Agent

A small, working CLI agent in Go, built as preparation for Ever Univer
Workshop 3, "What Harness² Can Do".

The agent can talk to a model, let the model request three file tools, run
those tools inside one practice directory, send the results back to the model,
and continue until the model gives a final answer.

Tools:

- `list_files`: list files in the practice directory
- `read_file`: read a text file in the practice directory
- `edit_file`: replace one exact piece of text, or create a new text file

This project intentionally does **not** implement Harness² yet. It contains
the basic agent plus a written plan for adding Harness² around it:
[`docs/HARNESS2_PLAN.md`](docs/HARNESS2_PLAN.md).

## Quick start: offline demo

Install Go 1.23 or newer from <https://go.dev/dl/>, then run:

```bash
go run . -demo
```

The demo uses a deterministic offline provider. It is not an LLM and needs no
API key. It proves that the loop and tools work by listing the practice
directory, reading `practice/sample.txt`, changing `Status: TODO` to
`Status: DONE`, and reading the file back.

To run the demo again from the original state, change `Status: DONE` back to
`Status: TODO` in `practice/sample.txt`, or point `-root` at a fresh copy of
the practice directory.

Run the tests:

```bash
go test ./...
go vet ./...
```

## Run with Anthropic

Set the key and a model ID available to your Anthropic account in your local
environment. Never paste an API key into chat, source code, or Git.

macOS or Linux:

```bash
export ANTHROPIC_API_KEY="your-key-here"
export ANTHROPIC_MODEL="your-model-id"
go run . -provider anthropic
```

Windows PowerShell:

```powershell
$env:ANTHROPIC_API_KEY = "your-key-here"
$env:ANTHROPIC_MODEL = "your-model-id"
go run . -provider anthropic
```

Optional custom endpoint:

```bash
export ANTHROPIC_BASE_URL="https://api.anthropic.com"
```

## Run with an OpenAI-compatible provider

macOS or Linux:

```bash
export OPENAI_API_KEY="your-key-here"
export OPENAI_MODEL="your-model-id"
export OPENAI_BASE_URL="https://api.openai.com/v1"
go run . -provider openai
```

Windows PowerShell:

```powershell
$env:OPENAI_API_KEY = "your-key-here"
$env:OPENAI_MODEL = "your-model-id"
$env:OPENAI_BASE_URL = "https://api.openai.com/v1"
go run . -provider openai
```

For another OpenAI-compatible provider, change `OPENAI_BASE_URL` and
`OPENAI_MODEL` to that provider's documented values.

## One request without interactive chat

```bash
go run . -provider anthropic -once "Find sample.txt, read it, change Status: TODO to Status: DONE, and verify the edit."
```

Useful flags:

```text
-root practice       Directory the file tools may access
-provider anthropic  anthropic or openai
-model MODEL_ID      Override the model environment variable
-base-url URL        Override the provider base URL
-demo                Offline deterministic demo, no LLM
-once "request"      Send one request and exit
-max-steps 20        Maximum model steps for one request
```

Interactive commands: `/history`, `/help`, `/exit`.

## Safety design

- File tools only accept relative paths.
- Paths must stay inside the practice directory after symbolic links are
  resolved.
- There is no shell or command-execution tool.
- `edit_file` requires the old text to occur exactly once.
- Reads and edits are limited to 256 KiB text files.
- API keys are read from environment variables only.
- A public web version is deliberately not provided: exposing `edit_file`
  and a model API key on the public internet would be unsafe. "Live" for this
  project means a public source repository that anyone can clone and run
  locally or in a sandbox.

If you run a coding agent such as OpenCode on your own computer, use an
isolated environment such as a Docker sandbox and only mount this project or
a copy of the practice directory.

## Project map

```text
agent.go            Agent loop, conversation history, tool dispatch
tools.go            list_files, read_file, edit_file, path safety
providers.go        Anthropic and OpenAI-compatible model connections
demo.go             Offline deterministic provider for the checked example
main.go             Command-line flags and interactive chat
practice/sample.txt File used by the workshop check
docs/EXPLANATION.md Plain-language explanation of the checked run
docs/HARNESS2_PLAN.md Plan for adding Harness², not yet implemented
docs/QUESTIONS.md   Questions to bring to the workshop or follow-up study
docs/demo-transcript.txt Actual output from the verified demo run
```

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
