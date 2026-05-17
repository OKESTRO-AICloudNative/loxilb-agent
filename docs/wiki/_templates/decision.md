---
id: <kebab-case-id>
title: <human title>
type: decision
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[other-note-id]]"
tags: [decision, <tech-tag>, phase-<N>]
sources:
  - .planning/phases/<NN-phase-name>/<NN>-CONTEXT.md
  - <repo-relative path>:<line-start>-<line-end>
phase_introduced: <N>
---

## What it is

<1-2 sentences naming the decision. Restate the question that was asked and
the answer that was chosen. Reference the phase decision ID (e.g., Phase 7
D-09) so readers can find the full planning record.>

## Why it matters

<Why was this decision load-bearing? What alternatives were considered? What
constraints forced the choice? Cite the constraints (PROJECT.md sections,
phase CONTEXT.md decisions, or upstream library limitations) via repo-relative
paths.>

## How it works

<How the decision was applied in code. Cite the implementation via `path:line`
so readers can see the decision realized. If the decision was later amended
(e.g., Phase 7 D-06 amended Phase 6 D-11), note the amendment chain and cite
each amendment.>

Anchor citations:
- decision record:  `.planning/phases/<NN-phase-name>/<NN>-CONTEXT.md`
- implementation:   `<repo-relative path>:<line-start>-<line-end>`

## See also

- [[<related-decision>]] — <one-line description>
- [[<related-concept>]] — <one-line description>
