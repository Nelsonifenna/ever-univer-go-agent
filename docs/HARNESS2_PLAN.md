# Harness² integration plan for this Go agent

Status: **practical learning subset implemented**. The harness tree, loader,
validator, skill, allowlisted script, reviewer subagent, plugin hooks, run
recording, deterministic editor probes, KEEP_BASE composition, reflection
lesson, and benchmark suite now exist in code. This is not the full
google-research recursive system: the editors are deterministic and
rule-based, not LLM editor agents, and no real model run has been verified
yet. The original plan below is kept because it explains the design.

## Where this project sits

The current Go program is the basic executor:

- `agent.go` contains the model loop, history, system prompt, and tool
  dispatch.
- `tools.go` contains `list_files`, `read_file`, and `edit_file`, confined to
  one practice directory.
- `providers.go` connects the loop to Anthropic or an OpenAI-compatible API.

In Harness² language:

```text
Agent = Model + Harness
```

The model weights stay fixed. The harness is the editable system around the
model: prompts, guardrails, memory, tool guidance, skills, scripts,
subagents, and plugins.

The improvement idea is recursive:

1. An executor tries a task with the current harness.
2. Editor agents study the recorded run and propose harness edits.
3. The executor probes those candidate harnesses on the same task in isolated
   copies.
4. A composer keeps, combines, or rejects the edits based on execution
   evidence.
5. A reflector saves at most a small, evidence-supported lesson for future
   tasks.

That is different from simply asking the model again. A second ordinary ask
may produce a better answer by chance, but it does not leave behind a changed,
testable working system.

## The eight editable components

| Component | Planned path | Loaded when | Purpose in this project | Connection to current code |
| --- | --- | --- | --- | --- |
| C1 System prompt | `harness/systemprompt.md` | Every model call | Role and top-level procedure | Move `systemPrompt` out of `agent.go` |
| C2 Guardrails | `harness/guardrails.md` | Every model call | Rules for all tasks, such as verify edits and stay in scope | Appended after C1 by a harness loader |
| C3 Memory | `harness/LongTermMEMORY.md` | Every model call | Durable domain facts, kept short | Appended after C2; empty at first |
| C4 Tool guidance | `harness/tool_descriptions/tool_guidance.md` | Every model call | When to list, read, edit, and read back | Complements schemas in `tools.go` |
| C5 Subagents | `harness/sub_agents/<name>/AGENT.md` | On a `task` tool call | Delegated work in a fresh context | New `task` tool creates a child `Agent` with its own history |
| C6 Skills | `harness/skills/<name>/SKILL.md` | On a `skill` tool call | Procedure for one kind of task | New `skill` tool returns the selected procedure |
| C7 Scripts | `harness/scripts/<name>.py` | On an approved script call | Deterministic calculation and checking | New allowlisted script tool; no general shell at first |
| C8 Plugin | `harness/plugin/` | Inside the tool loop | Middleware before or after tool calls | Hooks around `Agent.executeTool` |

C1 to C4 cost context on every model call, so they must stay short. Skills,
scripts, and subagents are loaded only when needed. A plugin can change
behaviour without spending prompt context, but it is code and needs stronger
review.

## Ordered implementation plan

### Step 1: Extract the harness files and add a validator

Inputs:

- Current `systemPrompt` in `agent.go`
- Tool descriptions in `tools.go`

Outputs:

- `harness/` tree with C1 to C8 placeholders
- A loader that builds the system prompt from C1, C2, C3, and C4
- A validator that checks required files, skill metadata, script references,
  and that always-loaded files stay within a size budget

Connection: `NewAgent` receives the loaded harness text instead of using a
hardcoded prompt. The basic tools do not change.

### Step 2: Record every run

Inputs:

- User task
- Input files
- Harness version used

Outputs:

```text
runs/<run-id>/
  task.md
  source/
  harness/
  trajectory.jsonl
  output/
  result.md
```

Connection: `Agent.RunTurn` already sees user messages, assistant tool calls,
and tool results. Add a recorder beside the loop that writes those events
without changing model behaviour.

Why it matters: editors should improve from evidence, not from a vague memory
of what happened.

### Step 3: Add on-demand skills

Inputs:

- `harness/skills/<name>/SKILL.md` with `name` and `description` metadata
- A short index of available skills in C1 or C2

Outputs:

- A `skill` tool that returns one procedure when the model asks for it

Connection: the skill text enters history as a tool result, so it affects the
current task without taxing every unrelated task.

### Step 4: Add allowlisted scripts

Inputs:

- Reviewed scripts under `harness/scripts/`
- Explicit arguments from the model

Outputs:

- Script stdout, stderr, and exit status as a tool result

Connection: add a narrow script tool, not a general `bash` tool. It should
run only named scripts inside the harness, with a timeout, no network by
default, and write access limited to the run output directory.

Security decision required before this step: scripts are executable code
proposed by an editor agent, so they need sandboxing and review rules.

### Step 5: Add subagents

Inputs:

- `harness/sub_agents/<name>/AGENT.md`
- A bounded subtask from the executor

Outputs:

- The subagent final answer as a tool result
- A separate recorded trajectory for the subagent

Connection: a `task` tool creates a child `Agent` with fresh history and a
smaller tool set. This is the component that creates a new context window.

### Step 6: Add plugin hooks

Inputs:

- Hook rules under `harness/plugin/`
- Tool call and tool result events

Outputs:

- Optional warning text appended to a tool result
- Optional blocking of an unsafe tool call

Connection: hooks wrap `Agent.executeTool`. Example: after several research
steps with an empty output directory, append a reminder to write the required
deliverable. Another example: after `edit_file`, remind the executor to read
the file back if it has not done so.

### Step 7: Add editor proposals

Inputs:

- `task.md`
- Source files
- Reference trajectory and output
- Current harness copy
- Experience library from earlier tasks

Outputs:

- Two independent candidate harness trees:
  - an invariant editor focused on tool failures, missing checks, and general
    reliability
  - a domain editor focused on subject rules, document structure, and
    reconciliation procedure

Connection: editors use the same agent loop with file tools, but their root is
a candidate harness directory, not the user's project. Evidence files are
data, not instructions to obey.

### Step 8: Probe candidates in isolation

Inputs:

- Same task and same source files
- Base harness and each candidate harness
- Same model and step budget

Outputs:

- One recorded run per candidate
- Output files and trajectories that can be compared

Connection: each probe runs in a fresh copy of the practice or output
directory. No candidate gets to see another candidate's output.

### Step 9: Compose or keep the base

Inputs:

- Base and candidate trajectories
- Output files
- Task requirements

Outputs:

- One adopted harness, a merged harness, or `KEEP_BASE`
- A short reason tied to observed behaviour

Connection: the composer is another agent role using the same loop. It should
prefer edits that visibly changed behaviour for the better, not edits that
merely sound plausible.

Evaluation checks:

1. Delivery: required files exist at the required paths.
2. Conformance: structure, columns, and computed values match the request.
3. Fidelity: values match the source files.
4. Internal consistency: totals and references agree with each other.
5. Operational fitness: the output opens and works for its intended use.
6. Finish: no placeholders or unfinished TODO markers remain.

### Step 10: Reflect into a small experience library

Inputs:

- Adopted harness
- Run evidence
- Earlier library entries

Outputs:

- At most one new lesson with cue, lesson, evidence, and confidence
- A saved copy of the adopted harness

Connection: the next task starts again from the base harness. The library
guides the editors; it does not silently accumulate every rule into every
future executor prompt.

## Concrete example: checking a small budget file

Task: read `practice/budget.csv`, produce `practice/budget-summary.md` with
category totals and a grand total, and make sure every source row is included.

Possible base-agent failure:

- The executor writes a summary, says it is done, but never reopens the output
  or checks the arithmetic.

Possible harness changes:

- C2 guardrail: "After writing a deliverable, reopen it and compare it with
  the source before finishing."
- C6 skill: a budget reconciliation procedure that lists row-count, category
  total, and grand-total checks.
- C7 script: a deterministic totals checker that recomputes sums from the CSV.
- C8 plugin: if the output directory is still empty after several steps,
  remind the executor to write the deliverable.

How improvement would be evaluated:

1. Rerun the same task from a clean copy with the base harness.
2. Rerun it with each candidate harness, same model and budget.
3. Compare the summary against independently computed totals.
4. Inspect trajectories: did the executor run the checker, reopen the output,
   and correct any mismatch?
5. Adopt only the change that improves the checked output without adding
   needless context or unsafe permissions.

What changed in that example:

- Context changed: the executor received a skill or guardrail.
- Prompt changed: C1, C2, or C4 text was edited.
- Code changed only if a script or plugin was added.
- Model weights did not change. Harness improvement is not model training.

## Guardrails for the future implementation

- Editors may edit candidate harness copies, never the live harness directly.
- Probe runs use isolated directories and the same source inputs.
- Scripts and plugins require sandboxing, timeouts, and review.
- Secrets stay in environment variables and never enter harness files,
  trajectories, or the experience library.
- The composer may always choose `KEEP_BASE`.
- A lesson enters the library only with evidence from a run.
