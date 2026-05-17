---
id: <kebab-case-id>
title: <human title>
type: api
audience: [developer, integrator]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[other-note-id]]"
tags: [api, <tech-tag>, phase-<N>]
sources:
  - <repo-relative path-to-handler>:<line-start>-<line-end>
  - <repo-relative path-to-proto-or-schema>
phase_introduced: <N>
---

## What it is

<1-2 paragraph description of the API surface. State the protocol (gRPC, REST,
MCP, Prometheus), the endpoint name or RPC name, and the input / output
contract in one sentence.>

## Why it matters

<Who calls this API? loxilb? Internal tooling? External integrators? What
behavior depends on its contract? Note backward-compatibility constraints if
they apply (e.g., the gRPC contract with loxilb is locked per Phase 8 D-12).>

## How it works

<Request / response flow with `path:line` citations. Cover:
- Input validation
- The handler's main code path
- Error handling and the error codes returned
- Side effects (metrics emitted, state mutated, gRPC streaming behavior)>

Anchor citations:
- handler:    `<repo-relative path>:<line-start>-<line-end>`
- schema:     `<repo-relative path>` (proto, swagger, or Prometheus registry)

## See also

- [[<related-api>]] — <one-line description>
- [[<related-concept>]] — <one-line description>
- [[<related-troubleshooting>]] — <one-line description>
