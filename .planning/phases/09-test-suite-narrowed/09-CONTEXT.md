# Phase 9: Test Suite (narrowed) - Context

**Gathered:** 2026-05-16
**Status:** Ready for planning

<domain>
## Phase Boundary

Phase 9 delivers a fresh unit-test suite for the cleaned-up agent surface (post-Phase-8.5), with the race detector enabled across the full repo and the gRPC golden-fixture contract from Phase 1 TEST-00 preserved as a schema invariant. Coverage on four core categories must clear a 60% hard gate. Three known pre-existing test failures (`pkg/commonmon TestMetricsLabels`, `pkg/probes/memory` compile-fail, `pkg/aimon/vllm TestReadEvents_Reconnects`) are fixed inside this phase before any new tests land so the SC1 baseline can close honestly green.

**Locked requirements (ROADMAP §Phase 9):** TEST-01, TEST-02, TEST-03, TEST-04, TEST-05, TEST-07. TEST-06 (plugin lifecycle) was folded into Phase 8 close via L4 + the `agent_plugin_health` gauge. TEST-08 (config validation) was folded into Phase 5 baseline.

**Out of scope (defended at boundary):**

- Hardware validation beyond unit tests. Phase 9 does not extend `validate-l1-l4.sh` or assert real-inference markers — those carry to Phase 11 CICD or a Phase 8 follow-up.
- Plugin lifecycle integration tests (TEST-06) — closed in Phase 8.
- Config-validation tests (TEST-08) — folded into Phase 5 baseline.
- New eBPF probes, new gRPC methods, new metrics. Phase 9 only tests the surface that already shipped.
- pkg/commonmon network-probe relocation to pkg/probes/network — deferred to Phase 7.x (carried from Phase 7 deferred-items per STATE.md §Pending Todos).

</domain>

<decisions>
## Implementation Decisions

### AWS Testbed Scope

- **D-01:** Phase 9 is **unit-test + Linux remote-gate only**. The L4 real-inference marker assertion (currently only the synthetic ctypes driver is asserted) is logged as a Phase 8 deferred follow-up, NOT pulled into Phase 9. Zero hardware-validation scope.
- **D-02:** **Single AWS sweep at phase close**. The persistent testbed (3.38.94.67) was torn down at Phase 8 close, so every Linux gate now costs a fresh AWS provision cycle. All plans dev on Darwin (`go test -race ./...` + `GOOS=linux go vet ./...` for parity); one AWS provision+teardown cycle near phase close runs the full Linux suite. No per-plan AWS gating.
- **D-03:** **Single g5.xlarge instance for the phase-close sweep.** Matches the loxilb-ebpf-agent's runtime substrate (A10G GPU + NVIDIA drivers + CUDA toolchain + libnvidia-ml). The t3.medium (loxilb) and t3.small (client) nodes from Phase 8 D-01 are not needed — Phase 9 does not exercise the LB or traffic-gen path. Cost target ~$1-2 spot, ~$3-4 on-demand, ~15-20 min wall time.
- **D-04:** **Golden fixture assertion = schema-only field-name + type-name match (additive-tolerant)**. Honors Phase 1 D-03 verbatim: values may drift; new fields in the live response are permitted; missing or type-mismatched fields fail. Phase 9 adds the assertion side; Phase 1's capture-side `TestGoldenFixtures` in `pkg/gpumon/golden_test.go` already produced the baseline JSON in `testdata/golden/`.

### Pre-existing Failure Policy

- **D-05:** **Fix all three known pre-existing failures in Phase 9** so SC1 (`go test -race ./...`) closes honestly green:
  - `pkg/commonmon TestMetricsLabels` — Prometheus label-cardinality panic (4 labels declared, 3 values in `WithLabelValues`)
  - `pkg/probes/memory/memory_test.go:56` — `const -100` overflows uint16 (compile-fail on Linux; carried from Phase 7 deferred-items)
  - `pkg/aimon/vllm TestReadEvents_Reconnects` — goroutine deadlock (reconnect logic does not cycle ringBufFactory after io.EOF)
- **D-06:** **Plan 09-01 = dedicated pre-existing fixes plan, lands FIRST.** All subsequent Plans 09-02..07 build on a green baseline; any later regression is provably from a Phase 9 plan, not pre-existing rot.
- **D-07:** **Each runtime failure gets root-cause analysis + targeted fix** (production-side if real bug, test-side if test drift). Short root-cause writeup in Plan 09-01's SUMMARY. No "minimum change to make test pass" shortcuts.
- **D-08:** **Phase 9 fixes ALL surfaced pre-existing failures, including newly discovered ones from the phase-close AWS sweep.** Plan 09-01 scope may expand if the sweep finds additional rot. No "carry to next phase" option for newly-discovered failures.

### Plan Structure & Cadence

- **D-09:** **7 plans:** 09-01 (pre-existing fixes) + 09-02..06 (one per TEST-01..05) + 09-07 (TEST-07 race-detector audit + phase close). Per-requirement cadence matches Phase 7.
- **D-10:** **Strictly sequential plan execution.** 09-01 → 09-02 → ... → 09-07, one at a time. No parallel waves. Each plan's baseline is the previous plan's HEAD. Eases bisection.
- **D-11:** **Single atomic commit per plan.** Rollback granularity = whole plan. Matches Phase 7 / Phase 8.5 cadence.
- **D-12:** **Plan 09-07's atomic commit covers both TEST-07 race-detector audit AND phase-close housekeeping** (ROADMAP / REQUIREMENTS / STATE / PROJECT.md checkbox flips + 09-VERIFICATION.md scaffolding). No separate doc-alignment plan.

### Coverage Gate Enforcement

- **D-13:** **Core package mapping locked:**
  - vllm lifecycle = `pkg/aimon/vllm` + `pkg/aimon/common`
  - collector = `pkg/commonmon` + `pkg/probes/*`
  - export = `pkg/gpumon` (Prometheus + gRPC)
  - plugin = `pkg/drivers/*` + `pkg/probes/*` (probes appear in both collector and plugin — reference probes ARE plugin interface implementations)
- **D-14:** **Hard gate, per-category aggregate.** Each of the 4 categories must report ≥60% combined coverage measured via `go test -coverpkg=<category packages> ./<category packages>/...`. Plan 09-07 enforces; phase cannot close if any category is <60%.
- **D-15:** **Coverage measured per-plan on Darwin (dev sanity), enforced on the Linux number from the phase-close AWS sweep.** Darwin number is a fast-loop sanity check; canonical 60% measurement is from Linux because it includes `//go:build linux` test files.
- **D-16:** **`make test-coverage` Makefile target** runs `go test -coverpkg -coverprofile` per category, parses the result, and exits non-zero on threshold miss. Phase 11 CICD (CICD-03) inherits by calling the same target. Reusable, scriptable, no external dep.

### Carries from Earlier Phases (already locked, do not re-decide)

- **PROJECT.md §Constraints D-07 (Phase 02.0.5):** Every plan whose `<verify>` block touches `pkg/commonmon/`, `pkg/gpumon/`, `pkg/aimon/`, or any cgo file MUST run `./scripts/remote-gate.sh "make build"` as a binding gate. In Phase 9, the binding gate is the phase-close AWS sweep (per D-02 above).
- **Phase 7 D-13:** `pkg/gpumon` stays as orchestrator+exporter+gRPC. Driver/probe registries route through it. Phase 9 does not refactor package boundaries.
- **Phase 8 D-12:** gRPC schema (`testdata/golden/grpc_*.json`) is the load-bearing contract. No Phase 9 plan may change `pkg/gpumon/grpc.go` response shape.
- **Phase 8.5 doc retraction:** ROADMAP §Phase 9 SC4 already reads `(vllm lifecycle, collector, export, plugin)` — the phantom "correlator" was dropped. D-13 above mirrors that wording.

### Claude's Discretion

- **Fuzz target structure (TEST-03):** Within each parser, fuzz seed corpora and target shape are at the planner's discretion provided they exercise event-parsing edge cases (malformed length prefixes, truncated buffers, invalid type tags).
- **Mock pattern for DeviceDriver / ProbeProvider:** Inline mock pattern from `pkg/gpumon/types.go` (mockEBPFMonitor, mockNVMLMonitor, etc.) extends naturally to DeviceDriver/ProbeProvider. Planner chooses location (types.go vs a new mocks_test.go file).
- **deferred-items.md discipline:** Continue the established pattern from Phases 5/7 — out-of-scope discoveries logged in `.planning/phases/09-test-suite-narrowed/deferred-items.md` with reproducer + verified-pre-existing evidence.
- **Plan executor mode:** Default to GSD executor (single-thread). Background worktree executor (Phase 7 wave pattern) not needed because plans are strictly sequential per D-10.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Project-level (always)

- `.planning/PROJECT.md` — §Constraints D-07 build-discipline binds Phase 9 plans; §Key Decisions Phase 7 + Phase 8.5 rows
- `.planning/REQUIREMENTS.md` — TEST-01 through TEST-07 wording (line 114-122); requirements-to-phase mapping at line 253-260
- `.planning/ROADMAP.md` §Phase 9 — Goal, Depends-on, Success Criteria 1-4 (lines 262-271)
- `.planning/STATE.md` — Pending Todos (lines 192-202); Blockers/Concerns; non-blocking carries from Phase 8

### Phase predecessors (decisions still binding)

- `.planning/phases/01-dead-code-removal/01-CONTEXT.md` §D-03 — Schema-only equivalence golden fixture protocol
- `.planning/phases/02.0.5-phase1-build-gate-closure-inserted/02.0.5-CONTEXT.md` §D-07 — Linux remote-gate binding policy
- `.planning/phases/07-plugin-architecture/07-CONTEXT.md` §D-13 — pkg/gpumon orchestrator+exporter+gRPC role preserved
- `.planning/phases/08-testbed-validation/08-CONTEXT.md` §D-01 (4-node topology, only g5.xlarge nodes relevant to Phase 9), §D-12 (gRPC schema invariant)
- `.planning/phases/08.5-cross-layer-correlation-simplification/08.5-CONTEXT.md` §D-01 (single atomic plan precedent for code+test+doc), §D-04 (Phase 9 SC4 wording locked)

### Pre-existing-failure evidence (for Plan 09-01)

- `.planning/phases/05-dynamic-configuration/deferred-items.md` — TestMetricsLabels reproducer + TestReadEvents_Reconnects reproducer
- `.planning/phases/07-plugin-architecture/deferred-items.md` — pkg/probes/memory uint16 overflow context

### Test infrastructure (read before planning)

- `.planning/codebase/TESTING.md` — Co-located `*_test.go`, testify + goleak, golden fixture protocol
- `pkg/gpumon/golden_test.go` — Existing capture-side `TestGoldenFixtures`; Phase 9 adds the assertion side
- `pkg/gpumon/types.go` — Inline mock pattern (mockEBPFMonitor, mockNVMLMonitor, mockPrometheusExporter, mockGRPCServer)
- `testdata/golden/grpc_GetEndpointHealth.json`, `testdata/golden/grpc_QueryCapacity.json` — Baseline schema fixtures from Phase 1 close
- `scripts/remote-gate.sh` — Sync-and-run wrapper; needs REMOTE_HOST/USER/KEY for the AWS sweep target
- `cicd/loxilb-ebpf-agent-aws-validation/provision-aws-infra.sh` — Reuse for the phase-close g5.xlarge sweep (D-03)

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets

- **Inline mocks** in `pkg/gpumon/types.go` — mockEBPFMonitor, mockNVMLMonitor, mockPrometheusExporter, mockGRPCServer. Extend naturally to DeviceDriver / ProbeProvider surfaces from Phase 7.
- **Platform stubs** (`*_stub.go` for non-Linux) — gpuebpf_stub.go, nvml_stub.go, vllm_types_stub.go. Allow Darwin dev iteration; coverage measured on Darwin uses these.
- **TestGoldenFixtures capture-side** at `pkg/gpumon/golden_test.go` — produces the JSON baseline; Phase 9's TEST-05 plan adds the assertion-side replay.
- **Phase 1 testdata/golden/** — `grpc_GetEndpointHealth.json` + `grpc_QueryCapacity.json` already captured. Phase 9 verifies against them, doesn't regenerate.
- **Phase 8 AWS infra script** at `cicd/loxilb-ebpf-agent-aws-validation/provision-aws-infra.sh` — full 4-node provision (idempotent); Phase 9 sweep can either reuse with --skip-non-gpu flag added, or drop into a simpler single-instance variant.

### Established Patterns

- **Co-located `*_test.go`** in same directory as `*.go` (codebase/TESTING.md). Phase 9 honors this for all new test files.
- **`//go:build linux` gating** for tests that require Linux kernel features (matches their source files). The phase-close AWS sweep is the canonical run.
- **testify (assert + require) + goleak** — standard test toolkit; no new deps needed.
- **Table-driven tests** in pkg/commonmon — natural pattern for TEST-02 (connection_tracker FIFO/EMA edge cases) and TEST-04 (collectors per-CPU aggregation cases).
- **Single atomic commit per plan** (Phase 7, 8.5) — Phase 9 D-11 mirrors.
- **Phase 8.5 doc-retraction pattern** — when Phase 9 close updates PROJECT.md §Active checkboxes, follow the same precedent (in-place edit + dated Key Decisions row if a §Validated claim retracts).

### Integration Points

- **`pkg/gpumon` is the orchestrator** — TEST-05 (gRPC golden) lives here; do not refactor surrounding code.
- **`pkg/probes/*` plugin packages** — each has a self-contained ProbeProvider + bpf2go output + reference probe code. TEST-01 (per-CPU bpf_reader) tests live in pkg/gpumon since the reader is the gpumon-side consumer; TEST-04 (collectors) tests live in pkg/commonmon and pkg/probes/* per Phase 7 D-13 boundary.
- **`pkg/drivers/nvidia`** — most-tested driver; TEST-04 plugin coverage primarily exercises this. Other drivers (amd, intel) are placeholder packages with `doc.go` only.

</code_context>

<specifics>
## Specific Ideas

- **g5.xlarge confirmed as Phase 9 sweep instance type** — user clarified that the loxilb-ebpf-agent is the GPU-side service in Phase 8's 4-node topology; t3.medium runs loxilb (LB only) and t3.small runs the client. Phase 9's agent-side unit tests need the agent's runtime substrate, not the LB or client nodes.
- **The `./scripts/remote-gate.sh` script exists but its target testbed was torn down** at Phase 8 close. Phase 9 plans must either run `./scripts/remote-gate.sh` AFTER provisioning a fresh AWS instance and pointing REMOTE_HOST at it, OR run tests directly on the provisioned instance via the provision script's existing SSH plumbing. Plan 09-07 (or the planner researching the phase) chooses the cleaner mechanic.
- **Phase 1 TEST-00 golden fixtures are not stale** — Phase 8 D-12 explicitly preserved the gRPC schema, and Phase 7 D-13 left pkg/gpumon untouched as orchestrator+exporter+gRPC. Assertion side should match them out of the box.

</specifics>

<deferred>
## Deferred Ideas

- **L4 harness real-inference marker assertion** — extend `validate-l1-l4.sh --with-markers` to assert real-inference marker counts non-zero on Qwen3-0.6B chat completions (currently asserts only the synthetic ctypes driver). ~30 min script work + 1 AWS cycle (~$3-4). Logged as a Phase 8 follow-up, NOT pulled into Phase 9 per D-01.
- **Plugin hot-reload via SIGHUP** — Open question deferred per Phase 5 RESEARCH §7. Phase 9 does not add tests for hot-reload because the v1 surface requires restart for `drivers.X.enabled` / `probes.X.enabled` changes.
- **OpenTelemetry distributed tracing tests** — Out of v1.0 scope per PROJECT.md.
- **AMD/Intel driver tests** — pkg/drivers/{amd,intel} are doc.go placeholders only (Phase 7 D-02 v2 anchor); no test surface exists until v2.
- **GitHub Actions matrix wiring** — Phase 11 CICD-01 inherits the `make test-coverage` target from Phase 9 D-16 and runs it on Linux runners. Not Phase 9's scope.

</deferred>

---

*Phase: 9-test-suite-narrowed*
*Context gathered: 2026-05-16*
