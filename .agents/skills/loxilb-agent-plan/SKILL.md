---
name: loxilb-agent-plan
description: Prepare a read-only loxilb-agent campaign assessment, feasibility matrix or owner decision before product work. Use for planning and scope changes affecting the Go agent, eBPF, GPU profiling or deployment.
---

# Plan a change with evidence

Read the project AGENTS.md and current brief. Identify the authorized repository, stage and base revision. Use read-only Git inspection with optional locks disabled. Do not create a worktree, generate files, run experiments or change external state during campaign Phase 0.

## Establish the behavior

Trace the smallest complete path from input to output. Start with the relevant options and monitor wiring, follow the actual Go or BPF producer, and check the consuming exporter, dashboard or client. Label observations, unresolved hypotheses and proposed behavior separately. Source inspection cannot prove that a kernel accepts a program or that GPU timings are accurate.

- For CUDA, distinguish a host call, graph submission and completed device activity. Identify the authoritative source for each quantity, its units and how duplicates, loss and missing data will be handled.
- For deployment, identify who owns each probe, GPU series and capacity response. Account for worker identity, shared libraries, permissions, startup, failure and rollback. Keep workload source changes outside the approved env-and-mount approach.
- For interface changes, inventory existing CLI and YAML, service and metric contracts, BPF map layouts, event ABI and consumer migrations. Identify which behaviors to preserve, correct or retire. Treat xpu-perf as a read-only donor unless separately authorized.

## Report and stop

Provide the decision requested, current evidence with source paths, assumptions, simpler alternative, risk to existing users and numbered OWNER DECISIONS with recommended options. For each step list the affected files, expected observation, control or fixture, testbed requirements, pass criterion and evidence to retain. Ask only for unresolved consequential decisions.

For the xpu-perf campaign use the signed plan's exact matrix and limits. If the private plan is absent in the worktree, obtain its approved location before dependent work. Separate feasibility harness results from product results. Never relax a failed threshold, omit a required cell or promote lab changes into the product without the required owner decision.

End Phase 0 after reporting. A request for a plan does not start the next phase.
