---
status: partial
phase: 02-critical-bug-fixes
source: [02-VERIFICATION.md]
started: 2026-04-24T20:50:00Z
updated: 2026-04-24T20:50:00Z
---

## Current Test

[awaiting human testing on a Linux host with GPU + eBPF access]

## Tests

### 1. BUG-02 live Prometheus counter scrape (SUCC-02)

expected: Running the agent on a Linux host, sending malformed JSON POST to `/health` and `/capacity`, then scraping `:9090/metrics`, emits:
  - `loxilb_agent_api_decode_errors_total{endpoint="health",error_type="decode"} 1`
  - `loxilb_agent_api_decode_errors_total{endpoint="capacity",error_type="decode"} 1`
And agent stderr contains matching `slog.Warn "decode error" endpoint=health error=...` lines.

result: [pending]

why_human: Task 4 of plan 02-02 was an explicit `checkpoint:human-verify, gate:blocking` step that was auto-approved in `--auto` chain mode. The programmatic assertion via `prometheus/testutil.ToFloat64` confirms in-process counter increment; only operator-visible live scrape format remains. This darwin dev host cannot run `make build` (llvm-strip missing) and requires sudo + eBPF for the agent.

repro:
```
# On a Linux host with GPU:
sudo ./gpu-agent --prometheus-only --test-mode &
curl -XPOST -d '{not-json' http://localhost:<grpc-port>/health
curl -XPOST -d '{not-json' http://localhost:<grpc-port>/capacity
curl -s http://localhost:9090/metrics | grep api_decode_errors_total
```

## Summary

total: 1
passed: 0
issues: 0
pending: 1
skipped: 0
blocked: 0

## Gaps
