---
id: <kebab-case-id>
title: <human title>
type: troubleshooting
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[other-note-id]]"
tags: [troubleshooting, <tech-tag>, phase-<N>]
sources:
  - <repo-relative path-to-relevant-handler-or-probe>:<line-start>-<line-end>
phase_introduced: <N>
---

## What it is

<1-2 sentences naming the symptom. Example: "The agent starts but the probe
log line `attached uprobes` never appears, and `:9090/metrics` does not show
any `cuda_kernel_*` series.">

## Why it matters

<What downstream behavior is broken? Are SLOs at risk? Does this symptom
indicate corrupt state that needs cleanup, or is it transient? Cite the
metric(s) or log line(s) that operators see.>

## How it works

<Diagnostic flow. Walk the reader from symptom to root cause via 3-5 checks
with exact commands and expected output at each branch. Include `path:line`
citations to the code paths the checks exercise so readers can validate the
diagnostic logic.>

1. **Check <hypothesis 1>.** <Command + expected output. Branch on output.>
2. **Check <hypothesis 2>.** <Command + expected output. Branch on output.>
3. **Resolve.** <Action that fixes the most likely root cause.>

Anchor citations:
- handler / probe: `<repo-relative path>:<line-start>-<line-end>`

## See also

- [[<related-troubleshooting>]] — <one-line description>
- [[<related-concept>]] — <one-line description>
- [[<related-howto>]] — <one-line description>
