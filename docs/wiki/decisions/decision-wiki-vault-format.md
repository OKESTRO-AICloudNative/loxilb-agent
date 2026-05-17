---
id: decision-wiki-vault-format
title: Wiki ships as an Obsidian vault (Phase 9.5 meta-decision)
type: decision
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[CONVENTIONS]]"
tags: [decision, phase-9.5]
sources:
  - .planning/phases/09.5-wiki-documentation/09.5-CONTEXT.md
phase_introduced: "9.5"
---

## What was decided

Phase 9.5 ships the agent's knowledge base as a single Obsidian vault at
`docs/wiki/`, with plain Markdown files, YAML frontmatter, `[[wikilink]]`
cross-references, 7 audience- and domain-grouped Maps of Content, and a
root `llms.txt` manifest. The vault combines Karpathy's llm-wiki
conventions (atomic self-contained pages, `path:line` source citations,
LLM-ingestible structure) with Obsidian's vault model (graph view,
backlinks, MOCs). The 14 sub-decisions D-01 through D-14 — captured in
the phase's CONTEXT.md — lock the format details: Markdown plus YAML,
single vault with audience targeting via frontmatter (not folders),
atomic notes, 7 MOC structure, tag taxonomy, source-citation discipline,
the `llms.txt` schema, the wave-based parallel execution model, the
LLM-standalone verification, no-migration policy for the existing
`docs/*` tree, no MkDocs / Docusaurus / godoc generation, and the
iterative pattern for future Phase 10.5 / 11.5 / etc. doc phases.

## Why

The agent has shipped substantial functionality across Phases 1-9.1, but
the knowledge of *why* the code looks the way it does lives in
`.planning/` plan files. Operators and future contributors need a faster
on-ramp; LLM-driven workflows (IDE assistants, RAG-backed agents, "ask
the codebase" tools) need a structured discovery surface. A single
in-repo Markdown vault is the lightest-weight artefact that solves
both: it renders in GitHub without a build step, in Obsidian with the
full graph view, and ingests into LLMs with the `llms.txt` manifest
giving them a deterministic discovery path. Alternative formats —
MkDocs, Docusaurus, hosted documentation portals — all add a build /
deploy pipeline and a maintenance burden the project did not want to
take on.

## Consequences

No site generator, no CI gate for the wiki itself in Phase 9.5 — a wiki
lint script ships in plan 9.5-09 and runs locally; promotion to CI is a
later-phase decision. The existing `docs/*` tree (70 files) stays in
place per D-12 — wiki pages cite those files as historical reference
material. Phase 10.5 (after Phase 10's packaging work) and Phase 11.5
(after Phase 11's CI work) will extend the same vault with their
domain content using the same conventions. The iterative pattern is now
canonical: each shipping phase has a `.5` follow-on doc phase. The
vault contract is captured in [[CONVENTIONS]] at vault root.

## See also

- [[CONVENTIONS]] — vault frontmatter, link rules, tag taxonomy, citation discipline
