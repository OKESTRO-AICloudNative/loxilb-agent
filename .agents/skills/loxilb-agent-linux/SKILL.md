---
name: loxilb-agent-linux
description: Pair an isolated loxilb-agent Mac editing worktree with an approved Linux testbed, transfer only task changes and collect remote build, Go, eBPF, GPU or deployment evidence.
---

# Work across the editing and execution hosts

Read AGENTS.md. Establish the approved stage and scope before setup. Stay read-only during campaign Phase 0. The operator Mac is for editing, worktree administration, inspection and transport only. All validation, including validation of this skill, belongs on remote Linux.

## Establish the pair

1. Inspect the active repository, `git worktree list --porcelain`, `git --no-optional-locks status --short --branch` and the agreed base SHA. Work in an isolated task-owned editing worktree on a purpose-prefixed branch. Never use the `codex/` prefix. Preserve other worktrees and pre-existing edits.
2. Use only the assigned Linux host, account, repository, worktree area and approved capabilities. If any required assignment is missing, stop the dependent steps. Do not probe a list of potential hosts or substitute a Mac build.
3. Inspect remote instructions and existing worktrees. In the approved remote repository, reuse a suitable task-owned worktree or create a clean linked worktree at the same full base SHA. A detached remote worktree is suitable for replay alone. If a remote branch is required, use a purpose prefix. A missing base or dirty destination blocks transfer until resolved.
4. Read the relevant Makefiles and scripts at this revision before execution. Separate source, lab and build output paths. Check CPU architecture, toolchain, kernel/BTF, privileges and GPU runtime only as relevant to this check and host authorization.

## Transfer without publication

- Use an explicit path list. From the Mac editing worktree, stream the tracked delta against the agreed base, including staged and unstaged changes, for example with `git diff --binary --no-ext-diff --no-textconv <base-sha> -- <approved-paths>`. Inspect renames, deletions and file modes. This diff excludes new untracked files.
- Transfer explicitly approved new files by relative path, preserving file modes. Exclude Git metadata, credentials, private briefs, unrelated edits, generated artifacts and caches. Do not mirror a directory, delete destination extras or push a temporary commit to move changes.
- On Linux, check the base, target paths and cleanliness, then use `git apply --check` before applying the patch. Refuse collisions or path escapes. For a new-files-only change, omit the empty patch. Record the received file list and remote content hashes, including newly added files, and compare the applied delta against the authorized input.
- Replay each revision on a known clean base. Never stack a complete patch over an older replay. Stop if the previous worktree has unexpected edits. Keep generator output on Linux, returning only approved tracked outputs to the editing worktree.

## Select meaningful checks

| Change | Candidate checks on the assigned Linux host |
|---|---|
| Policy or skill only | Inspect instruction scope, branch examples, skill names and references. Run the approved skill validator on each changed skill if available. Report unavailable tooling. |
| Go behavior | Run the affected package tests and regression case, then the applicable suite and race checks. Review actual test names and skips. |
| BPF program or Go decoder | Inspect generation inputs and versions. Use the repository generator, check event layout, load and attach on the target kernel and exercise the real event path. Include idle shutdown and loss handling. |
| GPU, network or deployment | Confirm required hardware and isolation. Compare known input and observed counts, restart behavior and off-target traffic. Exercise the signed matrix where applicable. |

At the reviewed baseline, `make build` depends on `generate-ebpf` and `subsys`. Targets may install tools, update submodules or invoke sudo. Check for the module manifest, dependency pins and real tests before relying on those targets. Do not run privileged setup, change the host or repair product inputs outside the approved phase. A successful command with no tests provides no behavioral coverage.

Record the host, exact input, commands, outcomes, skips and evidence locations. An edit after testing invalidates affected results. Hand off residual worktrees and their ownership for closeout.
