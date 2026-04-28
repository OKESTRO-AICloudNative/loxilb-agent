# CONF-02 Grep Audit: "Consumer Lag Thresholds"

**Date:** 2026-04-27
**Plan:** 05-03 (CONF-02 ThresholdsConfig)
**Author:** Plan executor (auto)
**Status:** Closed — no field added.

## Background

REQUIREMENTS.md §Dynamic Configuration CONF-02 wording reads:

> "hardcoded constants (health score threshold 0.4, shared memory sizes,
> consumer lag thresholds) made configurable"

Phase 5 CONTEXT.md D-07 (scope discipline) directs Plan 05-03 to perform a
grep audit BEFORE deciding whether to add a `ThresholdsConfig.EventCorrelatorLagMs`
field (or similar) for the "consumer lag thresholds" surface. If the codebase
contains zero hardcoded lag-threshold literals today, the requirement closes
with HealthScoreMin + MCPAnalysisMemoryMB only and this audit document records
the absence (mirrors Phase 4 STUB-01-AUDIT.md template).

## Audit Method

Per Plan 05-03 Task 1 Step 1, ran the following grep at repository root:

```bash
grep -rn 'consumer lag\|LagThreshold\|lag_threshold\|consumer\.lag\|ConsumerLag' \
  --include='*.go' .
```

Search terms cover the four most likely literal forms:

- `consumer lag` — natural-language phrase in comments
- `LagThreshold` — Go-style camelCase identifier
- `lag_threshold` — YAML / snake_case identifier
- `consumer.lag` — qualified accessor (e.g., `consumer.lag_ms`)
- `ConsumerLag` — exported struct/field name

## Result

**Zero matches.**

```
$ grep -rn 'consumer lag\|LagThreshold\|lag_threshold\|consumer\.lag\|ConsumerLag' \
    --include='*.go' .
(no output — exit code 1)
```

The repository contains no hardcoded "consumer lag" / "lag threshold" /
"event correlator lag" literal today.

## Conclusion

REQUIREMENTS.md CONF-02's "consumer lag thresholds" is forward-looking
language — it described a future surface that was never implemented in
the agent's event-correlation path. Phase 5 closes CONF-02 with the two
fields actually present in the codebase:

- `ThresholdsConfig.HealthScoreMin` (default `0.4`) — three CUTOFF sites in
  pkg/gpumon/health_score.go:242, pkg/gpumon/nvml_linux.go:470, pkg/gpumon/grpc.go:258
- `ThresholdsConfig.MCPAnalysisMemoryMB` (default `100`) — pkg/mcp/tools/analysis.go:379

If a future event-correlator implementation introduces a hardcoded lag
threshold, a Phase 5.x amendment can extend `ThresholdsConfig` with the
new field. The schema is open for additive extension.

## References

- `.planning/phases/05-dynamic-configuration/05-CONTEXT.md` — D-05 (cutoff vs
  band-edge), D-06 (bounds), D-07 (scope discipline)
- `.planning/REQUIREMENTS.md` — CONF-02 requirement wording
- Phase 4 STUB-01-AUDIT.md — template precedent for absence-recording

---

*Closes the "consumer lag thresholds" line of CONF-02. Plan 05-03 ships
HealthScoreMin + MCPAnalysisMemoryMB only.*
