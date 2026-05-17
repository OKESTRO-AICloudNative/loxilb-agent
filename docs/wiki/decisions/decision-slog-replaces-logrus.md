---
id: decision-slog-replaces-logrus
title: slog replaces logrus and log.Printf
type: decision
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[startup-banner]]"
tags: [decision, phase-3]
sources:
  - .planning/phases/03-dependency-modernization/03-02-SUMMARY.md
  - .planning/REQUIREMENTS.md
phase_introduced: 3
---

## What was decided

Phase 3 DEP-02 migrated every logging call site in the agent to the Go 1.21+
standard library `log/slog` package. ~140 `log.Printf` call sites + every
remaining `logrus.*` call were rewritten to `slog.Info` / `slog.Warn` /
`slog.Error` with key-value attribute pairs. The agent exposes a
`LogFormat` config knob accepting `text` (the default human-readable form)
or `json` (for log shippers that ingest structured JSON).

## Why

The pre-Phase-3 agent mixed three logging styles: legacy `log.Printf`
inherited from very early code, `logrus` introduced for structured logging
in Phase 1, and a small amount of `fmt.Println` debug residue. The mix made
log-line parsing in production fragile — Grafana Loki queries had to
account for three formats. The Go 1.21 standard library landed `log/slog`
with first-class structured-logging support, a documented format, no
external dependency, and direct interoperability with `context.Context`
attribute propagation. Adopting slog removed a dependency (logrus), gave
the agent a single canonical logging style, and enabled the JSON output
format that downstream log shippers prefer.

## Consequences

All 140+ call sites emit structured key-value pairs. The startup banner
(see [[startup-banner]]) is a single `slog.Info("effective_configuration",
...)` call that captures the resolved configuration as a flat attribute
list — Loki and Elastic queries can filter on individual config keys
without parsing free-form text. Future code MUST use `slog`; introducing
`log.Printf` or `logrus` is a code-review block. The `LogFormat` config
knob is in the SIGHUP allow-list (see [[decision-sighup-allowlist]]), so
operators can switch text↔json at runtime without restart.

## See also

- [[startup-banner]] — `effective_configuration` emit site
