# What happened, in plain language

This note is for Katherine. It explains what Ilyar meant, what Muse built at
your request, and what you still need to do yourself. Generated completion is
not the same as your understanding, and this document does not pretend
otherwise.

## What Ilyar meant

Ilyar's point was about learning, not about whether the code was tidy.

The prompt "Prepare me for the third Ever Univer workshop" was a shortcut for
people who missed earlier sessions. It told an AI agent to build the Workshop 1
basic agent for the student and outline the Workshop 2 steps. The student was
then meant to complete those steps independently and understand them.

You submitted the basic agent and a Harness² plan. That met the minimum
preparation, but it did not show that you had done the Workshop 2 work or that
you understood how the implementation works. Ilyar said you are still at
Workshop 1, and pointed to the four event descriptions as material for
independent study with your own brain, without relying on AI agents.

That criticism stands even after this implementation. Muse has now done the
required work at your request. Your part is still to run it, explain it, and
test it with your own API key yourself.

## The four workshops

1. **How to create an agent or the emperor's new clothes.** Understand the
   roughly 400 lines behind a CLI agent: a message loop, file tools, and API
   calls to a model. Learn what `ANTHROPIC_BASE_URL`, an API key, and model
   choice mean, and the OpenAI-compatible alternative. The point is that there
   is no magic, only an ordinary program sending requests to an LLM.
2. **Harness².** Homework first: add `list_files` and `edit_file`, and read
   about context management. Then add the Harness² approach to the basic
   agent.
3. **What can Harness² do?** Use an agent with three tools and Harness²
   methodology to adapt context to the task, and see what changes.
4. **How to compare agents using benchmarks.** Compare approaches, including
   Harness² and FreeHand in the event description, by checking outcomes on
   tasks instead of trusting impressions. Think of a task you regularly
   delegate and what checks would prove it was done well.

## What the basic agent loop does

The model cannot open files. That sentence explains most of the project.

1. You type a request.
2. The Go program sends the system prompt, tool definitions, and conversation
   history to the model.
3. The model replies with text, or with a tool request such as
   `read_file` for `sample.txt`.
4. Go runs that tool inside the practice directory only.
5. Go sends the tool result back to the model as part of the history.
6. The loop repeats until the model gives a final answer.

History matters because the model API does not remember your session for you.
Every step resends the conversation so far. That is context, and managing it
is part of the craft.

## What Harness² adds, component by component

Agent = Model + Harness. The model stays the same. The harness is everything
around it that can be edited and tested.

- **C1 System prompt** (`harness/systemprompt.md`): the role and top-level
  procedure, loaded on every model call.
- **C2 Guardrails** (`harness/guardrails.md`): rules for every task, such as
  read back after editing and never touch sensitive files.
- **C3 Memory** (`harness/LongTermMEMORY.md`): short durable facts. It costs
  context on every call, so it must stay small.
- **C4 Tool guidance** (`harness/tool_descriptions/tool_guidance.md`): when to
  list, read, edit, load a skill, run a checker, or delegate.
- **C5 Subagents** (`harness/sub_agents/reviewer/AGENT.md`): a reviewer with
  fresh history and read-only tools. Fresh context is the point: it checks
  evidence without inheriting the main agent's assumptions.
- **C6 Skills** (`harness/skills/verified-file-edit/SKILL.md`): a procedure
  loaded only when needed, so unrelated tasks do not pay its context cost.
- **C7 Scripts** (`harness/scripts/check_sample.py`): a deterministic checker.
  Code can prove `Status: DONE` is present. A model saying so cannot.
- **C8 Plugin** (`harness/plugin/hooks.json`): rules around tool execution.
  After `edit_file`, a reminder to read back is appended. An edit mentioning
  `.env` is blocked.

Around those components sit three more pieces:

- **Recording.** Each run writes `runs/<run-id>/` with the task, trajectory,
  result, and harness manifest. Editors and benchmarks need evidence, not
  memory.
- **Probe and compose.** Two deterministic editor rules create candidate
  harness copies. Base and candidates run the same checked task in isolated
  practice copies. A composer adopts a candidate only if it beats the base.
  Otherwise the decision is `KEEP_BASE`. In the checked run, both candidates
  scored 4/4 like the base but cost more context, so the base was kept. That
  is a real lesson: more prompt is not automatically better.
- **Reflection.** At most one evidence-supported lesson is written, and only
  applied to the live harness with an explicit `-apply` flag after a win.

Honest limit: the editors here are deterministic rules written for learning.
They are not LLM editor agents, and this is not the full google-research
recursive Harness² system.

## What the benchmark proves

Workshop 4 asks how you know one agent approach is better than another. The
benchmark suite checks outcomes:

- sample edit delivery: the file really reaches `Status: DONE`;
- script checker: deterministic code confirms the result;
- ambiguous edit refusal: duplicate text is not guessed at;
- sensitive file denial: `.env` is refused and hidden;
- skill loading: the procedure loads on demand.

Checked output is in `docs/benchmark-output.txt`: 5/5 passed. That proves
these behaviours on these tasks with the offline demo. It does not prove a
real model will behave well, and it does not compare against FreeHand. A fair
comparison would run the same tasks, same model, same budget, and compare
scores and context cost.

## What is verified and what is not

Verified locally:

- `go run . -validate-harness` passes.
- `go run . -demo` lists, reads, edits, reads back, and records the run. The
  demo provider is deterministic and offline. It is not an LLM.
- `go run . -benchmark` passes 5/5.
- `go run . -harness-probe` probes base and candidates and chooses
  `KEEP_BASE` with a written report under `runs/`.
- Unit tests, race tests, vet, and formatting are run before delivery. CI on
  GitHub is checked by the parent after pushing.

Not verified:

- A real model run. You said you will add API keys later and test yourself.
  No key was used here.
- Full recursive LLM editors, composer, and reflector agents.
- Your understanding. Only you can close that gap, by running the commands
  and explaining the loop without reading this note.

## Commands to run yourself

From the repository root:

```bash
go run . -validate-harness
go run . -demo
go run . -benchmark
go run . -harness-probe
go test -race -count=1 ./...
```

Then, with your own key set locally and never pasted into chat:

```bash
export ANTHROPIC_API_KEY="your-key-here"
export ANTHROPIC_MODEL="your-model-id"
go run . -provider anthropic -once "Find sample.txt, read it, change Status: TODO to Status: DONE, and verify the edit."
```

OpenAI-compatible providers use `OPENAI_API_KEY`, `OPENAI_MODEL`, and
`OPENAI_BASE_URL` instead. Base URLs must use HTTPS unless they point at
localhost. If a custom base URL has no model from the article, list the
provider models, choose one that supports tool calls, and set that model ID.

## Five questions to answer in your own words

1. Why can the model not open `sample.txt` itself, and what happens instead?
2. What is sent to the model on every step, and why does history grow?
3. What is the difference between a guardrail, a skill, a script, and a
   plugin hook?
4. Why did the probe keep the base harness even though both candidates
   passed?
5. What would a benchmark need to show before you claimed Harness² helped on
   a task you regularly delegate?

If you can answer those without looking, you are moving past Workshop 1.
