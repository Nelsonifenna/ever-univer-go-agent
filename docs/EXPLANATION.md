# What the basic agent is doing

This explanation follows the actual checked demo run in
[`demo-transcript.txt`](demo-transcript.txt). The demo provider is a
deterministic stand-in, not an LLM, so the sequence is predictable. With a
real model, the model chooses the tool calls; the Go loop and tools behave
the same way.

## The short version

An agent here is not magic. It is:

```text
model + system prompt + tool definitions + a loop + conversation history
```

The model cannot directly open files on your computer. It can only produce
text and structured tool requests. The Go program receives a tool request,
runs the matching Go function, and sends the result back to the model.

## Step by step

### 1. You send a request

```text
Find sample.txt, read it, change Status: TODO to Status: DONE, and verify the edit.
```

`main.go` passes that text to `Agent.RunTurn` in `agent.go`.

### 2. The program stores the request in history

`RunTurn` appends a `Message{Role: "user", Text: ...}` to `Agent.history`.

History matters because the model API does not remember this conversation for
the program. On every model step, the provider sends the system prompt, the
tool definitions, and the full history again.

That is context management in its simplest form: if it is in history, it can
influence the next model answer; if it is not in history, the model does not
see it.

### 3. The demo provider asks for `list_files`

The assistant message contains a tool call:

```json
{"path": "."}
```

With a real model, the model has not listed anything itself. It has only
asked the Go program to run `list_files`. The demo provider makes the same
kind of request, deterministically.

### 4. Go runs the tool and returns the result

`Agent.executeTool` looks up `list_files` in the tool map and calls the
function defined in `tools.go`.

`FileTools.listFiles`:

1. Resolves `.` inside the practice directory.
2. Rejects paths that escape that directory.
3. Walks the directory without following symbolic links.
4. Returns JSON such as `["sample.txt"]`.

That result is appended to history as a tool message.

### 5. The provider asks for `read_file`

On the next step, the model sees the earlier request, its own `list_files`
call, and the list result. It can now ask for:

```json
{"path": "sample.txt"}
```

Go reads the file and returns its contents as another tool result. The model
now sees `Status: TODO` because the file contents entered its context.

### 6. The provider asks for `edit_file`

Next, the model requests an exact replacement:

```json
{
  "path": "sample.txt",
  "old_str": "Status: TODO",
  "new_str": "Status: DONE"
}
```

Go checks that the path stays inside the practice directory and that
`Status: TODO` occurs exactly once. Only then does it write the file.

This exact-once rule prevents a vague edit from changing several places by
accident.

### 7. Verification by reading again

The system prompt tells the agent to read an edited file back before claiming
success. The next tool call is another `read_file`, and the result now contains
`Status: DONE`.

That read-back is evidence. The earlier `OK: edited sample.txt` message only
proved that the write operation reported success; the new file contents prove
what is actually in the file.

### 8. Final answer

When an assistant message contains no tool calls, `RunTurn` returns its text
as the final answer for your request.

## Where the history lives

History lives in memory in `Agent.history` in `agent.go` while the program is
running. Each entry is one of:

- `user`: your request
- `assistant`: model text and any tool calls it requested
- `tool`: results returned by Go after running tools

Use `/history` in interactive mode to see a summary.

History grows with every model step. That growth is useful because the model
can see what it already tried. It also has a cost: more context means more
tokens sent, higher cost, slower requests, and eventually worse focus or a
context-window limit. A serious agent needs a policy for summarising,
dropping, or moving older material out of the active context.

## What changes when a real model is connected

Only the provider changes:

- `demo.go` returns fixed tool calls for the checked example.
- `providers.go` sends history and tool definitions to Anthropic or an
  OpenAI-compatible API and converts the response back into the same internal
  `Message` type.

The loop in `agent.go` and the safety rules in `tools.go` stay the same.

## A useful prediction to test yourself

Before running the real model, predict this: if `sample.txt` contained
`Status: TODO` twice, what should happen when the model tries the edit?

The answer is in `tools.go`: `edit_file` refuses because the old text occurs
more than once. The error is sent back to the model, giving it a chance to
include more surrounding text and try a safer, unique replacement.
