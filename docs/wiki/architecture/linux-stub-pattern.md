---
id: linux-stub-pattern
title: Linux-only / !linux stub pattern
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[cgo-bridge-pattern]]"
  - "[[test-seam-discipline]]"
tags: [concept, phase-4]
sources:
  - pkg/drivers/nvidia/nvml_stub.go:1-88
  - pkg/drivers/nvidia/types_stub.go
phase_introduced: 4
---

## What it is

The Linux-only / !linux stub pattern is the Phase 4 STUB-01/02/03 +
BUG-04 invariant that every `//go:build linux` source file in the
agent has a paired `//go:build !linux` stub file carrying identical
exported signatures. The pair lives in the same package and ensures
`go vet`, `go build`, and `go test` all exit 0 on darwin/macOS
without ever attempting to compile the Linux-only code paths.

## Why it matters

The agent's eBPF and NVML code paths are Linux-only by definition:
`cilium/ebpf`, `golang.org/x/sys/unix` BPF syscalls, and NVML all
require Linux at compile time. Without a paired stub, every darwin
developer running `go vet ./...` would see compile errors and the
CI gate that runs vet on darwin would fail. The pattern lets the
agent be fully cross-compilable for tooling (linting, static analysis,
unit tests of platform-agnostic code) without weakening the
correctness contract on Linux.

## How it works

The canonical stub pair example is the NVML monitor
(`pkg/drivers/nvidia/nvml_linux.go` ↔ `pkg/drivers/nvidia/nvml_stub.go`).
The `!linux` stub (`pkg/drivers/nvidia/nvml_stub.go:1-88`) carries:

- Build tag at line 1: `//go:build !linux`.
- Identical exported type and function signatures to the Linux pair:
  `NVMLConfig` struct (`:38-42`), `DefaultNVMLConfig() *NVMLConfig`
  (`:45-49`), `nvmlMonitorImpl` struct (`:56`),
  `NewNVMLMonitorReal(config *NVMLConfig) (*nvmlMonitorImpl, error)`
  (`:62-64`).
- Method receivers that match the Linux pair: `Start`, `Stop`,
  `GetDeviceStats`, `GetDeviceCount`, `GetProcessMetrics`,
  `SetPollingInterval` (`:67-88`).
- Stub bodies return either an unsupported-platform error
  (`fmt.Errorf("NVML monitoring not supported on %s", runtime.GOOS)`
  at `:68`) or an empty/zero value (`map[int]*gpumon.GPUMetrics{}`
  at `:76`, `0` at `:80`).

The `unsupported-platform` error path integrates with degrade-and-
continue (`pkg/drivers/registry.go:127-145`): when the NVIDIA driver's
`Initialize` is called on darwin, the stubbed underlying call returns
the unsupported-platform error, the registry logs `slog.Warn("plugin
disabled", "name", "nvidia", "kind", "driver", "err", ...)`, sets
`agent_plugin_health{state="failed"}`, and the rest of the agent keeps
running (which means: the orchestrator runs with no driver, no
metrics, but no crash). This is the correct darwin behavior — the
agent is a developer-runnable shell.

The pattern recurs in:

- `pkg/drivers/nvidia/types_stub.go` — stubs for darwin-only CGO type
  shapes.
- `pkg/drivers/nvidia/gpuebpf_stub.go` — stub for `ebpfMonitorImpl`.
- `pkg/drivers/nvidia/aux_monitors_stub.go`,
  `common_probe_monitor_stub.go`,
  `vllm_marker_monitor_wrapper_stub.go`,
  `vllm_types_stub.go` — stubs for the Phase 7 PLUG-05 relocated
  monitor families.

Phase 4 BUG-04 enforces "identical signatures" by `go vet` on darwin
plus an explicit `go build` of every package as part of CI. A drift
between the Linux source and the !linux stub is a compile error on
darwin and a hard CI gate.

## See also

- [[cgo-bridge-pattern]] — the Linux-only file the NVML stub pairs with
- [[test-seam-discipline]] — Phase 9.1 test seams that complement this pattern
