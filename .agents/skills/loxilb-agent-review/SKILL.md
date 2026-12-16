---
name: loxilb-agent-review
description: Review loxilb-agent changes against the approved base, evaluate Linux evidence, close a phase, prepare commit and PR drafts, or decide whether paired worktrees can be retired.
---

# Review and close the work

Read AGENTS.md and the approved brief for the active checkout. Respect the host boundary throughout. Keep review-only requests read-only.

## Inspect the actual change

Compare the whole task against its approved base. Include staged, unstaged and explicitly intended untracked files. Inspect ignored paths for missing inputs, particularly module files and scripts. Review generated inputs and outputs together. Map each file to a requirement and identify unrelated changes without reverting another person's edits.

Prioritize concrete regressions with path, line, impact and the smallest useful check. For relevant changes inspect BPF/Go layout agreement, resource release on partial startup, dropped events, session identity, GPU attribution, cardinality, units, API compatibility and rollout safety. When implementation is authorized, fix in-scope findings and rerun affected checks on Linux.

## Report evidence

Use an English phase report for campaigns. Keep ordinary summaries proportional. Report completed steps, file-to-brief trace, assumptions, risks, CI gaps, **Noticed, not touched** and numbered **OWNER DECISIONS**. Include a pre-flight table when relevant.

| Scope and input revision | Linux host and environment | Command or experiment | Expected and observed | Result and evidence |
|---|---|---|---|---|
| Identify the exact delta and stage | Include required device and runtime | Record what actually ran | Include counts or outcomes | PASS, FAIL, SKIPPED, BLOCKED or NOT RUN |

Use Verified only for an observed check. Distinguish a harness from a release candidate. Missing hardware, absent tests and skipped checks remain visible. Never infer product readiness from a successful build alone.

## Publish and retire worktrees

1. Before publication, resolve in-scope findings and repeat exit checks on the exact candidate. Draft the commit message and PR description. Use Fixed or Changed for customer-visible release notes. Omit AI and model names, co-author credits and session links from commits. The owner supplies trailers. Preserve them verbatim.
2. Require separate explicit approval for each action in order — commit, push, PR creation. Default to a draft PR. Never treat a workflow setting or approval for one action as permission for the next.
3. Inventory task-owned worktrees and outputs on each host. Preserve changes and evidence at approved destinations first. For a disposable replay, establish which deltas are task-owned and preserved before any authorized cleanup. Never force-remove dirty worktrees or discard unexpected changes.
4. Remove eligible linked checkouts with `git worktree remove <path>` from the owning repository on the host that created them. Remove only disposable task-owned outputs within scope. Inspect `git worktree list` and residual paths on both hosts. Inspect a dry run before any scoped prune. Record anything retained, why and when to revisit it.
