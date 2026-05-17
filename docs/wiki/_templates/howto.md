---
id: <kebab-case-id>
title: <human title>
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[other-note-id]]"
tags: [<domain-tag>, <tech-tag>, phase-<N>]
sources:
  - <repo-relative path-to-manifest-or-script>
  - <repo-relative path>:<line-start>-<line-end>
phase_introduced: <N>
---

## What you will do

<1-2 sentences naming the operational outcome. Example: "Deploy the agent as a
DaemonSet on a GPU node pool with CAP_BPF and watch metrics appear at
`:9090/metrics`.">

## Why it matters

<When does a reader reach for this how-to? What problem does it solve, and what
related how-tos cover adjacent problems? Note prerequisites
(kernel version, GPU driver, K8s cluster), and link to the relevant concept
notes that explain why the steps are needed.>

## How it works

<Numbered steps. Each step is a single, verifiable action. Include exact
commands and exact file paths. Cite the source-of-truth manifests / scripts via
`path:line` so a reader can audit the recipe.>

1. <Step 1 — exact command or action.>
2. <Step 2 — exact command or action.>
3. <Step 3 — exact command or action.>
4. <Verification — how the reader confirms it worked. Include the expected
   output or the metric value to look for.>

Anchor citations:
- manifest:    `<repo-relative path>`
- script:      `<repo-relative path>:<line-start>-<line-end>`

## See also

- [[<related-howto>]] — <one-line description>
- [[<related-concept>]] — <one-line description>
- [[<related-troubleshooting>]] — <one-line description>
