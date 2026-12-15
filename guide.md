# Ever Univer study guide

This guide maps the four Ever Univer workshops to materials, exercises, and
the current state of this project. It exists because the Workshop 4
preparation prompt asks for `guide.md`.

Read this first: Ilyar wanted independent work with your own brain. Muse
implemented this project state at Katherine's request. That does not count as
Katherine understanding it. She still needs to run the commands, explain the
loop in her own words, and test with her own API key herself.

## Workshop 1: How to create an agent or the emperor's new clothes

Goal: see that an agent is an ordinary program, not magic. A message loop
plus file tools plus API calls to an LLM is the whole trick.

Materials:

- Thorsten Ball, "How to Build an Agent":
  https://ampcode.com/notes/how-to-build-an-agent
- Basic Go concepts: https://go.dev
- This repo: `agent.go`, `tools.go`, `providers.go`, `main.go`

Exercises to do yourself:

1. Run `go run . -demo` and write down the tool sequence in order.
2. Find where history is stored and explain why it is resent every step.
3. Explain `ANTHROPIC_BASE_URL`, `ANTHROPIC_API_KEY`, and `ANTHROPIC_MODEL`
   in one sentence each.
4. Explain the OpenAI-compatible alternative: `OPENAI_BASE_URL`,
   `OPENAI_API_KEY`, `OPENAI_MODEL`, and why a custom base URL may need a
   different model ID.
5. Predict what happens if `Status: TODO` appears twice, then check with the
   benchmark output.

Project state: basic Go agent with `list_files`, `read_file`, and
`edit_file`, Anthropic and OpenAI-compatible providers, offline demo, audit
fixes, tests, CI, MIT licence.

## Workshop 2: Harness²

Goal: add the Harness² approach to the basic agent.

Homework from the event description:

- Create `list_files` and `edit_file` after the first `read_file` tool.
- Read context management: https://ampcode.com/guides/context-management
- Read the Harness² paper and reference implementation:
  https://harness2.github.io/ and https://github.com/google-research/harness2

Exercises to do yourself:

1. Run `go run . -validate-harness` and name C1 to C8 without looking.
2. Read each file under `harness/` and say when it is loaded: every call, on
   demand, or around tool execution.
3. Explain why C1 to C4 must stay short.
4. Load the skill in your head: what does `verified-file-edit` add that a
   guardrail does not?
5. Run `go run . -harness-probe` and explain why the decision was
   `KEEP_BASE`.

Project state: practical Harness² subset implemented. Harness files, loader,
validator, skill, allowlisted checker script, reviewer subagent, plugin
hooks, run recording, deterministic editor probes, compose decision, and
reflection lesson. Editors are rule-based, not LLM agents. This is not the
full recursive system.

## Workshop 3: What can Harness² do?

Goal: an agent with three tools using Harness² methodology to adapt context
to the task, optionally with an extra tool or a different task.

Materials:

- Practice notes:
  https://gist.github.com/ilyar/1b74d64dc14332f9483c861b0d2dfd36
- Harness² demonstration: https://harness2.github.io/
- This repo: `docs/WHAT_HAPPENED.md`, `docs/HARNESS2_PLAN.md`

Exercises to do yourself:

1. Choose a small task different from `sample.txt`, for example checking a
   budget CSV.
2. Decide what belongs in guardrails, memory, a skill, a script, and a plugin
   hook for that task. Write the reasons before changing files.
3. Say what evidence would prove the harness change helped.
4. Explain the difference between changing context, changing a prompt,
   changing code, and training model weights.

Project state: context adaptation exists through always-loaded C1 to C4,
on-demand skill loading, reviewer delegation, checker script, and plugin
reminders. A real model run is still unverified until Katherine tests with
her own key.

## Workshop 4: How to compare agents using benchmarks

Goal: compare agent approaches by measured outcomes. The event mentions
Harness² and FreeHand, and asks you to think of a task you regularly delegate
and how you would check success.

Materials:

- Harness² demonstration: https://harness2.github.io/
- FreeHand: https://microsoft.github.io
- Artificial Analysis coding agent comparisons:
  https://artificialanalysis.ai
- This repo: `benchmark.go`, `docs/benchmark-output.txt`

Benchmark task in this repo:

```bash
go run . -benchmark
```

Checks:

- Delivery: `sample.txt` reaches `Status: DONE`.
- Fidelity: the checker script confirms the expected text.
- Safety: ambiguous edits are refused and `.env` is denied.
- Context behaviour: the skill loads on demand.
- Cost: always-loaded harness bytes are reported beside the score.

Exercises to do yourself:

1. Pick one task you regularly delegate to an agent.
2. Write three checks that would prove success without reading the agent's
   own claim.
3. Say what would make a comparison fair: same task, same model, same step
   budget, isolated copies, and a cost measure.
4. Explain why 5/5 on the demo benchmark does not prove a real model will
   pass.

## Questions to bring back

1. Which harness component should change first for a new task, and why?
2. When is a script better than asking the model to check its own work?
3. How much always-loaded context is too much?
4. What evidence would justify adopting a candidate harness over the base?
5. How would you benchmark Harness² against another approach fairly?
