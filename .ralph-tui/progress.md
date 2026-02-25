# Ralph Progress Log

This file tracks progress across iterations. Agents update this file
after each iteration and it's included in prompts for context.

## Codebase Patterns (Study These First)

- **BPF struct ↔ Go struct size verification**: The C header `gpu-ebpf/headers/ai_framework_common.bpf.h` uses `__attribute__((packed))` structs. The Go `EventHeader` in `pkg/aimon/vllm/vllm_marker_monitor.go` mirrors the C layout. Use `unsafe.Sizeof(GoStruct{})` for compile-time constants and `gpu-ebpf/utils/check_sizes.c` (via `make check-sizes`) to cross-verify C sizes.
- **Build tag gating**: All files in `pkg/aimon/vllm/` require `//go:build linux` because they depend on eBPF libraries (cilium/ebpf). Tests must also have this tag. Use `GOOS=linux go vet` / `go test -c` to cross-compile from macOS.
- **parseEvent pattern**: `VLLMMarkerMonitor.parseEvent()` deserializes ring buffer bytes using `encoding/binary.LittleEndian` with manual offset math. Header is always `aiEventHeaderSize` bytes, payload follows immediately after.

---

## 2026-02-25 - US-201
- What was implemented:
  - Created `gpu-ebpf/utils/check_sizes.c` that prints `sizeof(ai_event_header)` and `offsetof(ai_framework_event, ...)` using the actual C header
  - Added `check-sizes` target to `gpu-ebpf/Makefile`
  - Replaced hardcoded `payloadOffset := 24` in `vllm_marker_monitor.go` with `const aiEventHeaderSize = int(unsafe.Sizeof(EventHeader{}))` — a compile-time verified constant
  - Created `pkg/aimon/vllm/parse_test.go` with `TestParseEventRequestArrive`, `TestParseEventAllTypes` (covers ScheduleEnd, PrefillEnd, DecodeEnd, KVCacheAlloc), `TestAIEventHeaderSizeMatchesC`, and `TestParseEventTooShort`
  - Fixed incorrect `_Static_assert` in `ai_framework_common.bpf.h` (claimed 32 bytes, actual packed size is 24)
- Files changed:
  - `gpu-ebpf/utils/check_sizes.c` (new)
  - `gpu-ebpf/Makefile` (added check-sizes target)
  - `gpu-ebpf/headers/ai_framework_common.bpf.h` (fixed comment and _Static_assert: 32→24)
  - `pkg/aimon/vllm/vllm_marker_monitor.go` (added aiEventHeaderSize const, replaced hardcoded 24)
  - `pkg/aimon/vllm/parse_test.go` (new)
- **Learnings:**
  - The C header had `_Static_assert(sizeof(struct ai_event_header) == 32, ...)` but the packed struct is actually 24 bytes. The assert was guarded by `#ifdef __linux__` so it never triggered on macOS dev. Always run `make check-sizes` after modifying BPF headers.
  - Go struct layout for `EventHeader` happens to match the packed C layout at 24 bytes because all fields align naturally (uint64 at 0, uint32 at 8/12, uint8s at 16-19, uint32 at 20). This is coincidental — if fields were reordered, Go padding could diverge from C packed layout.
  - `unsafe.Sizeof` is a compile-time constant expression in Go — zero runtime cost, safe to use in `const` declarations.
---

