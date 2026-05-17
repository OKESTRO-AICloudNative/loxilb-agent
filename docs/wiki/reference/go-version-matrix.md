---
id: go-version-matrix
title: Go version matrix
type: reference
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[architecture/graceful-shutdown-errgroup]]"
  - "[[decisions/decision-slog-replaces-logrus]]"
tags: [reference, phase-3]
sources:
  - go.mod
  - .planning/REQUIREMENTS.md
  - .planning/PROJECT.md:74
phase_introduced: 3
---

## What it lists

The Go toolchain version required at each phase of the agent's
evolution, and the language feature each phase pulls in. Phase 3 DEP-05
established the ≥1.21 minimum to access `log/slog`. The current build
declares `go 1.24.0` in `go.mod`.

## Why it matters

Downstream forks pinning older Go releases will fail to compile newer
phases. The minimum version is the contract: anything below it is
explicitly unsupported. The matrix below lets fork maintainers know
which phase landed which feature so they can plan upgrades.

## How it works

| Phase   | Minimum Go | Feature pulled in                                            | Source                          |
|---------|------------|---------------------------------------------------------------|----------------------------------|
| 1       | 1.20       | Generics + `errors.Join`                                      | `go.mod` historical              |
| 3       | 1.21       | `log/slog` from stdlib (DEP-05)                               | `go.mod`, `.planning/REQUIREMENTS.md` DEP-05 |
| 3       | 1.21       | `errgroup` graceful shutdown patterns                         | [[architecture/graceful-shutdown-errgroup]] |
| 5       | 1.21       | `atomic.Pointer[T]` for live Options snapshot                 | `options/options.go:229`        |
| 7       | 1.21       | Interface-based plugin architecture (no new Go feature)       | `pkg/drivers/driver.go`         |
| Current | 1.24.0     | `go.mod` declaration; stdlib improvements (no functional change to agent) | `go.mod:3` |

Downstream forks MUST keep Go ≥1.21 per `.planning/PROJECT.md:74`.
Below 1.21, `log/slog` is unavailable and the Phase 3 DEP-02 logger
migration cannot compile.

The agent does NOT use any `go 1.22` range-over-func features, so a
strict 1.21 fork is feasible if downstream maintainers prefer LTS-style
pinning over keeping pace with current Go releases.

## See also

- [[architecture/graceful-shutdown-errgroup]] — errgroup pattern
- [[decisions/decision-slog-replaces-logrus]] — DEP-02 migration
