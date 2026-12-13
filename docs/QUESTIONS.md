# Questions for the workshop or follow-up study

1. When is a rule worth putting in always-loaded guardrails, and when should
   it stay in an on-demand skill so it does not tax every task's context?

2. How do we stop an editor agent from overfitting to one task, for example by
   writing a rule that only helps that exact file instead of a reusable
   procedure?

3. When two candidate harnesses both produce plausible outputs, what evidence
   should the composer trust most: final files, trajectories, deterministic
   checks, or a separate judge?

4. What is the safe boundary for editor-proposed scripts and plugins? Which
   parts should be sandboxed, allowlisted, or reviewed by a human before a
   probe run?

5. How should we measure whether a harness change is worth its cost in extra
   model calls, context tokens, and complexity, especially as the recursion
   budget `k` grows?
