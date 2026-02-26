# Ralph Progress Log

This file tracks progress across iterations. Agents update this file
after each iteration and it's included in prompts for context.

## Codebase Patterns (Study These First)

*Add reusable patterns discovered during development here.*

- **unsafe.Sizeof for BPF struct constants**: Use `const aiEventHeaderSize = int(unsafe.Sizeof(EventHeader{}))` to derive header sizes from Go struct layout at compile time. Cross-check with C via `make check-sizes` in `gpu-ebpf/`. Zero runtime cost — `unsafe.Sizeof` is a compile-time constant expression.
- **remote-gate.sh rsync exclusion**: Symlinks that point outside the repo (e.g., `3rdparty/vllm -> ../../vllm`) must be excluded from rsync sync to avoid "cannot delete non-empty directory" errors when the remote has a real directory where the local has a symlink. Use `--exclude='3rdparty/vllm'` (without trailing slash for symlink matching).

---

## 2026-02-26 - US-201
- What was implemented: All acceptance criteria were already implemented in prior iterations. Verified correctness and ran remote-gate validation.
- Files changed:
  - `gpu-ebpf/utils/check_sizes.c` — prints sizeof(ai_event_header) and offsetof(ai_framework_event, payload)
  - `gpu-ebpf/Makefile` — `check-sizes` target added
  - `pkg/aimon/vllm/vllm_marker_monitor.go` — `aiEventHeaderSize` constant via `unsafe.Sizeof(EventHeader{})`, replacing hardcoded `payloadOffset := 24`
  - `pkg/aimon/vllm/parse_test.go` — `TestParseEventRequestArrive`, `TestParseEventAllTypes` (ScheduleEnd, PrefillEnd, DecodeEnd, KVCacheAlloc), `TestAIEventHeaderSizeMatchesC`, `TestParseEventTooShort`
  - `scripts/remote-gate.sh` — added `--exclude='3rdparty/vllm'` to fix rsync symlink conflict
- Remote-gate ACs executed:
  - `./scripts/remote-gate.sh 'go test ./pkg/aimon/vllm/ -run TestParse -v'` — PASS
  - `./scripts/remote-gate.sh 'make build'` — PASS (exit code 0, no new warnings)
- **Learnings:**
  - rsync `--delete` with `-a` (symlink-preserving) fails when local has a symlink but remote has a real directory at the same path; exclude pattern must match symlink as file not directory
  - The `EventHeader` Go struct matches the C `ai_event_header` packed struct exactly at 24 bytes (8+4+4+1+1+1+1+4) due to matching field order and explicit padding field
  - All warnings in `make build` output are pre-existing (unused variables in BPF C sources), not introduced by US-201
---

