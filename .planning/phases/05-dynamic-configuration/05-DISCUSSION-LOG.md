# Phase 5: Dynamic Configuration - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in 05-CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-04-27
**Phase:** 05-dynamic-configuration
**Mode:** `/gsd-discuss-phase 5 --auto` — gray areas auto-resolved with recommended (first/standard) options without interactive prompting per `--auto` mode contract.
**Areas discussed:** Library path discovery, Numeric constants & schema scope, K8s endpoint env-var support, Validation depth & failure mode, Startup banner format & redaction, SIGHUP scope & semantics, Cross-cutting design (package layout, backward compat, commit discipline)

---

## Library Path Discovery (CONF-01)

| Option | Description | Selected |
|--------|-------------|----------|
| Tiered discovery (config → defaults → /proc/maps probe) | New `PathsConfig` group; existing `findCUDARuntimeLibrary` discovery retained as Tier 3 fallback; defaults preserve current literals verbatim for backward compat (D-01, D-02). | ✓ |
| Mandatory explicit config (no fallback) | Force operators to specify all paths; reject startup if any unspecified. Brittle and breaks current zero-config deployments. | |
| Pure auto-detect (no config option) | Keep status quo — operator can never override discovery. Violates CONF-01 wording. | |

**Auto-selected:** Tiered discovery — matches Kubernetes/libcontainer norms, preserves backward compat (D-19), satisfies CONF-01 verbatim.
**Notes:** Same model applied uniformly to `CUDALibSearchPaths` (8 hardcoded paths in `cuda_uprobe.go:957–986`), `MarkerLibPath` (4 hardcoded sites for `/usr/local/lib/libvllm_markers.so`), and `BPFObjectPath` (3 hardcoded sites for `cuda_runtime_trace.bpf.o`).

---

## Numeric Constants & Schema Scope (CONF-02)

| Option | Description | Selected |
|--------|-------------|----------|
| Targeted `ThresholdsConfig` for cutoffs only | Externalize the *cutoff* sites of `0.4` (3 binding sites) + MCP analysis `100` MB. Existing `EBPFConfig` and timing tunables already configurable — just add bounds validation (D-05, D-06, D-07). | ✓ |
| Externalize every numeric literal | Walk the codebase, hoist every `int`/`float64` literal to config. Massive scope creep, breaks coherent default behavior. | |
| Hardcoded with documented rationale | Leave literals; document why each is hardcoded. Violates CONF-02 wording. | |

**Auto-selected:** Targeted config — REQUIREMENTS.md CONF-02 names the three target literals explicitly (health threshold, shared memory sizes, lag thresholds); D-07 audits the third and accepts honest-nil-fix close if no current literal exists (Phase 4 D-12 precedent).
**Notes:** Five `0.4` literals in `health_score.go` are split into 1 *cutoff* (binds to `Thresholds.HealthScoreMin`) + 4 *band-edge coefficients* (math constants — stay).

---

## K8s Endpoint Configurability (CONF-03)

| Option | Description | Selected |
|--------|-------------|----------|
| Existing config override + new CLI flag + narrow env-var | `Loxilb.GRPCEndpoint` already YAML-overridable; add `--loxilb-grpc-endpoint` CLI flag + `LOXILB_AGENT_LOXILB_GRPC_ENDPOINT` env-var; tighten `Kubernetes.Kubeconfig` default to `""` (D-08, D-13). | ✓ |
| Generic env-var precedence layer over all Options | Add `LOXILB_AGENT_*` prefix support over every leaf field. ~40 fields × validation + tests = scope explosion; not in CONF-03 wording. | |
| Add viper for unified flag/env/file precedence | Heavyweight new dep; rejected per D-19 / STACK.md no-new-dep stance. | |

**Auto-selected:** Targeted change — honors literal CONF-03 wording without scope explosion. Generic env-var support deferred to v2.
**Notes:** Kubeconfig default disagreement (Go: `/etc/kubernetes/admin.conf`, YAML: `""`) was a latent bug; D-08 aligns Go default to `""` (in-cluster).

---

## Validation Depth & Failure Mode (CONF-04)

| Option | Description | Selected |
|--------|-------------|----------|
| Inline validators in `Validate()` + `errors.Join` aggregation | Extend existing `Options.Validate()` with port/URL/duration/path/enum/traversal blocks; collect all errors before exit so operators see complete remediation list (D-09, D-10). | ✓ |
| JSON Schema / cuelang validation | New top-level dep, schema-drift risk, slow startup; rejected per D-19 / STACK.md no-new-dep stance. | |
| Warn-and-continue with degraded operation | Silently degrades on bad config; hides operator mistakes. Violates "fail fast" success criterion 3. | |
| `hashicorp/go-multierror` accumulation | Equivalent to `errors.Join` but new dep. `errors.Join` is stdlib (Go 1.20+). | |

**Auto-selected:** Inline + `errors.Join` — minimal-dep, matches existing Validate() shape, gives operator complete error list per restart.
**Notes:** Library path traversal validator uses hardcoded allowlist (`/usr`, `/opt`, `/var/lib/loxilb-agent`, `/etc/loxilb-agent`); configurable allowlist (`paths.allowed_roots`) deferred unless real ops demand surfaces.

---

## Startup Banner Format & Redaction (CONF-05)

| Option | Description | Selected |
|--------|-------------|----------|
| Single `slog.Info("effective_configuration", ...)` with sorted keys + redaction stub | One log line, deterministic key order, empty redaction allow-list as Phase 6 SEC-01 hook (D-11, D-12). | ✓ |
| Dump entire YAML to log | Leaks future secrets; no redaction control. | |
| Multi-line human-readable banner | Pretty but inconsistent with structured-logging design (Phase 2/3 slog discipline). | |
| Per-field individual log lines | ~30 separate log calls; clutter, breaks ops grep-by-line patterns. | |

**Auto-selected:** Single slog.Info + redaction stub — matches BUG-06 D-05 single-install discipline; Phase 6 SEC-01 drops `tls.cert_password` into the allow-list with a one-line PR.
**Notes:** Banner re-emitted on SIGHUP (D-16) so post-reload state is visible.

---

## SIGHUP Scope & Semantics (CONF-06)

| Option | Description | Selected |
|--------|-------------|----------|
| Allow-list of safely-reloadable keys; unsafe = warn & ignore | Hardcoded `reloadableKeys` table; LogLevel/LogFormat/TraceLevel/intervals/thresholds reload live; addresses/eBPF paths/map sizes/`Enable*` toggles warn until restart (D-14, D-15, D-16, D-17). | ✓ |
| All keys reloadable | Requires teardown/reload of every subsystem (listener rebind, BPF map reallocation, probe re-attach). Phase 6/7 lifecycle work; out of scope. | |
| SIGHUP triggers full restart (`exec`) | Defeats the purpose; same as `systemctl restart`. | |
| No SIGHUP support | Violates CONF-06 explicit requirement. | |

**Auto-selected:** Allow-list — conservative, ships safely-reloadable subset (log/threshold/interval keys), defers subsystem-toggle keys to Phase 6/7 lifecycle work.
**Notes:** Read sites for reloadable keys must switch from "read once at boot" to "read via accessor" (D-14 refactor surface, ~10–25 line changes across 8–12 files).

---

## Cross-Cutting Design

| Sub-area | Recommended | Selected |
|----------|-------------|----------|
| Package layout | Single `options/` package; split into `options.go`/`loader.go`/`validate.go`/`reload.go`/`banner.go` only if file grows past ~600 lines (D-18). | ✓ |
| Backward compatibility | Hard contract: every new field defaults to today's hardcoded value, no rename/remove of existing fields, regression test loads `manifests/configmap.yaml` verbatim (D-19). | ✓ |
| ConfigMap update | Append new sections to `manifests/configmap.yaml` in same atomic commit as Go schema additions (D-20). | ✓ |
| Wave 0 t.Skip scaffolds | Required (Phase 5 adds new code paths). 4 new test files with stdlib-only imports, skip-reason encodes un-gating plan number (D-21). | ✓ |
| Commit discipline | 8 atomic commits: Wave 0 + 6 work commits (one per CONF-XX requirement) + 1 phase-close docs commit (D-22). | ✓ |
| Build-discipline gate | D-07 binds commits 02/03/06/07 (touch `pkg/gpumon/`/`pkg/aimon/`); commits 01/04/05/08 are options/docs-only — Darwin fast-loop sufficient (D-23). | ✓ |
| Regression baseline | All four prior-phase test files (`golden_test.go`, `kernel_metrics_test.go`, `nvml_graceful_test.go`, `monitor_errgroup_test.go`) MUST stay green at every commit (D-24). | ✓ |
| In-phase docs alignment | Single doc commit at phase close flips PROJECT/REQUIREMENTS/ROADMAP checkboxes (D-25; mirrors Phase 1/2.1/3/4 closure pattern). | ✓ |

---

## Claude's Discretion

The following sub-decisions were noted as Claude's discretion in CONTEXT.md `<decisions>` and not auto-resolved here:
- Whether `paths.allowed_roots` is configurable (recommended: hardcoded allowlist for v1)
- Banner key-value renderer shape (recommended: reflection-based recursive walk)
- Whether `LogEffectiveConfig` is method or free function (recommended: method)
- SIGHUP atomicity strategy (recommended: copy-then-swap via `atomic.Pointer[Options]`)
- Whether config-reload warnings surface as Prometheus counter (defer to Phase 6 PROD-03)
- Eight-commit count flexibility (7 if CONF-04+05 trivial; 9 if CONF-06 needs accessor pre-refactor commit)
- CONF-04 ordering (after CONF-01..03 — code first, then validate)
- `MarkerLibPath` site consolidation in single commit 02 vs spread
- `make check-deps` extension to validate config (recommended: NO — keep build-time and runtime separate)

---

## Deferred Ideas

Captured in 05-CONTEXT.md `<deferred>` section. Includes:
- Generic environment-variable precedence layer (v2)
- fsnotify-based auto-reload (v2; SIGHUP is the named trigger)
- `paths.allowed_roots` configurable escape hatch (Phase 5.x amendment if demand surfaces)
- `Enable*` subsystem-toggle live-reload (Phase 6/7 lifecycle work)
- JSON Schema / cuelang validation (revisit in v2 if config grows past ~80 fields)
- `loxilb_agent_config_reload_warnings_total` Prometheus counter (Phase 6 PROD-03)
- Phase 6 SEC-01 redaction allow-list contents (Phase 5 ships empty stub)
- Roadmap progress-table sync for prior phases (Phase 5 D-25 may fold opportunistically)

---

*Phase: 05-dynamic-configuration*
*Discussion logged: 2026-04-27*
