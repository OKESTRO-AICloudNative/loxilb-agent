# Codex working agreement for loxilb-agent

Applies only inside this repository and its worktrees. Read the active checkout's instructions and the owner's current brief first. Never install these rules globally or change another repository to satisfy this one. Treat local workflow settings, including `.planning/config.json` auto-advance and commit preferences, as subordinate to the owner's approvals.

## How to work

Apply the [Karpathy guidelines](https://github.com/multica-ai/andrej-karpathy-skills/blob/main/skills/karpathy-guidelines/SKILL.md) through four habits.

1. **Think before coding.** Trace the actual caller, producer and consumer. State consequential assumptions and compare the simplest alternative. Ask the owner interactively in Korean when scope, contracts, safety or irreversible operations hinge on a choice. Give a recommendation, tradeoff and concrete options. Continue independent approved work.
2. **Prefer the smallest solution.** Reuse existing Go and eBPF mechanisms. Add an interface, dependency, configuration key or service only for an approved use case. Match effort to risk.
3. **Keep changes surgical.** Map each changed file to the request. Preserve unrelated edits and local conventions. Remove only code orphaned by this change or explicitly slated for removal. Report other findings under **Noticed, not touched**.
4. **Work toward observable results.** For multi-step work, pair each step with a check. For bugs, reproduce first where feasible. Add focused regression coverage. Repeat affected checks after the last edit. Distinguish source inspection, lab evidence and product results.

## Choose the right workflow

| When | Project skill |
|---|---|
| Starting a campaign, evaluating feasibility or preparing an owner decision | [$loxilb-agent-plan](.agents/skills/loxilb-agent-plan/SKILL.md) |
| Setting up isolated work, transferring edits or running approved Linux checks | [$loxilb-agent-linux](.agents/skills/loxilb-agent-linux/SKILL.md) |
| Reviewing a diff, closing a phase, preparing publication or retiring worktrees | [$loxilb-agent-review](.agents/skills/loxilb-agent-review/SKILL.md) |

Use the relevant procedure even when skill discovery is unavailable. Ordinary tasks do not need a campaign report. A read-only question never implies permission to edit.

## Branches and worktrees

- **Never use `codex/` as a branch prefix** in this project, including temporary branches, automated workflows, local branches, remote branches and PR heads. Override tool defaults before creating a branch. Never substitute the tool or author's name for the purpose.
- Use `<purpose>/<short-kebab-case-topic>`. Examples include `feat/cuda-driver-probes`, `fix/idle-reader-shutdown`, `docs/agent-project-policy`, `test/graph-replay`, `refactor/monitor-lifecycle`, `build/pin-bpf2go` and `chore/retire-fixtures`. Choose the primary intent. Follow any owner-specified purpose prefix.
- Use a separate task-owned Git worktree for edits. Leave the main checkout and other tasks untouched. Prefer a suitable existing linked worktree. Inspect `git worktree list`, branch ownership and the agreed base before creating one. Use `git worktree add` with an explicit purpose-based branch and base. Never reset or rename someone else's branch.
- For remote execution, pair the Mac editing worktree with an isolated Linux worktree at the **same full base SHA**. Transfer only authorized changes. No implicit commit, push, clone, dependency upgrade or full-directory mirror.

## Host boundary

- **Operator Mac** — edit files, read source and Git state, manage the editing worktree and use SSH transport. Do not run generation, dependency installation, compilation, formatting tools, lint, tests, validators, benchmarks, containers, VMs or daemons locally. This includes documentation and skill validation.
- **Remote Linux** — run all checks, builds and rehearsals on the owner-designated testbed within its approved scope. No default host. If no host is assigned, continue permitted editing and report checks as BLOCKED. Never infer a target from SSH aliases, examples or another project.
- Carry these restrictions into every handoff. Follow stricter host limits for any applicable LoxiLB fork campaign. A workflow or skill cannot expand authorization.

## Campaign and publication gates

- For an owner-designated campaign or campaign brief, begin with read-only Phase 0. Report assumptions, a simpler option and tradeoffs, risks, an ordered plan with checks and numbered OWNER DECISIONS. Stop for explicit approval before creating worktrees or editing. Respect any owner-prepared checkout.
- For the xpu-perf modernization, approval A covers isolated feasibility experiments only. Product edits, including build recovery, require every signed check to pass and separate owner approval B. A missing host, skipped test or lab result cannot be treated as product verification.
- Keep private campaign material in a confirmed ignored location, normally `docs-dev/internal/<topic>-<yyyymmdd>/*.en.md`. Refer to an ignored brief by its exact authorized path. Write campaign analyses and phase reports in English. Keep private evidence and machine-specific settings out of tracked files.
- Use **Verified** only for a command actually run with observed results. Include the Linux host, environment, tested revision and change set, command and outcome. Identify failures, skips, missing prerequisites and CI gaps.
- Review the full base diff and rerun exit checks before publication. Obtain explicit approvals individually in order — commit, then push, then PR. Keep worktrees containing unpublished changes, review dependencies or needed evidence until safe cleanup.
- Follow [CONTRIBUTING.md](CONTRIBUTING.md) and [GOVERNANCE.md](GOVERNANCE.md). Each contribution commit requires its author's DCO sign-off. The owner supplies trailers. Preserve them verbatim and never sign on another person's behalf. Before merge, require approvals from two distinct developers other than the PR author and record any required council decision.
