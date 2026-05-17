---
id: <kebab-case-id>
title: <human title>
type: reference
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[other-note-id]]"
tags: [<domain-tag>, <tech-tag>, phase-<N>]
sources:
  - <repo-relative path-to-canonical-source>
  - <repo-relative path>:<line-start>-<line-end>
phase_introduced: <N>
---

## What it lists

<1-2 sentences naming the lookup table this note provides. Example: "Every
Prometheus metric the agent emits, grouped by category, with the label
schema and the source-of-truth declaration site.">

## Why it matters

<Who consumes this reference? Operators wiring dashboards? Developers
implementing a new metric? Note any cardinality / naming constraints that the
reference enforces (e.g., Phase 6 D-11 component allow-list).>

## How it works

<The actual reference table or list. Cite each row's source-of-truth via
`path:line` in the table. Example structure:>

| Name | Type | Labels | Declared at |
|------|------|--------|-------------|
| <name> | <type> | <labels> | `<repo-relative path>:<line>` |

Anchor citations:
- canonical source:  `<repo-relative path>`

## See also

- [[<related-reference>]] — <one-line description>
- [[<related-concept>]] — <one-line description>
