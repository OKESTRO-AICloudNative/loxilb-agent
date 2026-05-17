# Wiki Conventions

This file is the **contract** enforced by `scripts/wiki_lint.py` (shipped in Plan 9.5-09). Every atomic note, every Map of Content (MOC), and `llms.txt` MUST comply with the rules below. Treat this document as the single source of truth: when the lint script and a downstream plan disagree about format, this file wins. Edits to this file are themselves a Wave-2-style change — propose a PR, update lint rules in the same commit, and re-run the lint sweep across the vault.

## Scope

This document governs the wiki at `docs/wiki/`. It covers folder layout, frontmatter schema, tag taxonomy, link rules, source-citation discipline, note skeleton, MOC structure, Wave-2 insertion markers, the `llms.txt` convention, and the exclusions list. Anything outside `docs/wiki/` is out of scope. The lint script enforces every rule in this file; deviations require a PR that updates both this file and the lint rules in the same commit.

## Folder Layout

| Path | Purpose |
|------|---------|
| `docs/wiki/` (vault root) | Holds `CONVENTIONS.md`, `README.md`, `llms.txt`, and the 7 `MOC-*.md` hubs. No atomic notes. |
| `concepts/` | Foundational ideas (eBPF data plane, CGO bridge, per-CPU aggregation, etc.) |
| `architecture/` | System-level designs and component diagrams |
| `probes/` | Per-probe deep dives (CUDA uprobe, vLLM markers, scheduler/memory/thermal probes) |
| `apis/` | gRPC RPCs, REST endpoints, MCP tools, Prometheus metric definitions |
| `integrations/` | vLLM, Triton, CUDA runtime, Kubernetes, loxilb integration hubs |
| `hardware/` | NVIDIA driver internals (NVML interface, ECC, throttling, process metrics) |
| `howto/` | Operational recipes (deploy as DaemonSet, add a probe, add a driver, configure Grafana) |
| `troubleshooting/` | Diagnostic guides (probe not attaching, high CPU overhead, missing metrics, etc.) |
| `decisions/` | Distilled ADRs cross-referencing `.planning/` phase decisions |
| `reference/` | Hand-authored lookup tables (all-metrics, all-config, kernel/Go matrix) |
| `_templates/` | Note-type skeletons; **excluded** from atomic-note count + lint conformance (Pitfall 5) |
| `_walkthroughs/` | Plan 9.5-10's developer + user walkthrough scripts; excluded from atomic-note count |

The vault has **exactly 11 top-level directories** under `docs/wiki/` (10 domain folders + `_walkthroughs/`) plus `_templates/`. Adding a new domain folder requires editing this section + the lint script in the same PR.

## Frontmatter Schema

Every atomic note begins with YAML frontmatter using the D-05 schema:

```yaml
---
id: <kebab-case-stable-id>           # REQUIRED — must match filename without .md
title: <human title>                  # REQUIRED — sentence-case, no trailing period
type: concept | api | howto | troubleshooting | decision | reference | moc
                                      # REQUIRED — restricted to whitelist
audience: [developer, user, integrator]
                                      # REQUIRED — array of 1-3 values
status: stable | experimental | deprecated
                                      # REQUIRED — restricted to whitelist
created: YYYY-MM-DD                   # REQUIRED — ISO 8601 date
updated: YYYY-MM-DD                   # REQUIRED — ISO 8601 date
related:                              # REQUIRED — list (may be empty)
  - "[[other-note-id]]"
tags: [domain-tag, tech-tag, ...]     # REQUIRED — values from D-07 whitelist; audience NOT in tags
sources:                              # REQUIRED for concept/api/howto/troubleshooting
                                      # MAY be empty for moc/decision/reference
  - <repo-relative path>              # OR <repo-relative path>:<line>
  - <repo-relative path>:<line-range> # OR <repo-relative path>:<line-start>-<line-end>
phase_introduced: <int-or-decimal>    # REQUIRED — phase number when the concept first shipped
                                      # e.g., 7 or "2.1" (string form preserves decimal)
---
```

### Field rules

- **`id`** MUST match the filename without `.md`. Example: `cuda-uprobe-monitor.md` → `id: cuda-uprobe-monitor`.
- **`audience`** is a list of 1-3 distinct values from `{developer, user, integrator}`. Multi-audience is allowed and encouraged when accurate (Pitfall 3).
- **`type`** restricts the note skeleton (see "Note Skeleton" below). `type: moc` is only valid for files matching `MOC-*.md` at vault root.
- **`status`** lifecycle marker: `stable` (shipped + supported), `experimental` (shipped but interface may move), `deprecated` (still present but slated for removal).
- **`sources`** is a list of repo-relative paths. Each entry is either `<path>`, `<path>:<line>`, or `<path>:<line-start>-<line-end>`. NO absolute paths, NO `~/`, NO file:// URIs. Lint script verifies (a) the path exists in the repo and (b) the cited line ≤ the file's line count.
- **`phase_introduced`** captures provenance. Integer for whole phases (e.g., `7`), quoted string for decimal phases (e.g., `"2.1"`, `"8.5"`, `"9.1"`).
- **`related`** lists explicit cross-references that Obsidian renders as graph edges. Each entry uses `[[wikilink]]` syntax inside quotes.

## Tag Taxonomy (whitelist — lint enforces)

The four-axis taxonomy below is the complete tag namespace. Adding a tag outside this list is a lint failure. Audience is NEVER a tag — it lives in the `audience:` frontmatter field.

### Domain tags

| Tag | Use when the note is about | Example note |
|-----|----------------------------|--------------|
| `probe` | a probe (eBPF or uprobe) implementation | `cuda-uprobe-monitor` |
| `api` | a gRPC/REST/MCP API surface or Prometheus metric | `grpc-health-check` |
| `metric` | a Prometheus metric definition or schema | `kernel-execution-time-seconds` |
| `integration` | an external system integration | `vllm-integration` |
| `hardware` | hardware driver internals (NVML, ROCm, Level-Zero) | `nvml-interface` |
| `troubleshooting` | a diagnostic guide | `troubleshoot-probe-not-attaching` |
| `decision` | a distilled architecture decision record | `decision-event-correlator-simplification` |
| `concept` | a foundational idea (everything else) | `ringbuf-streaming` |

### Tech tags

| Tag | Use when the note discusses | Example note |
|-----|------------------------------|--------------|
| `ebpf` | eBPF programs / maps / verifier behavior | `per-cpu-map-aggregation` |
| `cuda` | CUDA runtime API surface | `cuda-launch-sync-pairing` |
| `nvml` | NVIDIA Management Library | `nvml-throttling-decode` |
| `grpc` | gRPC server/client behavior | `grpc-health-check` |
| `prometheus` | Prometheus metrics or registry | `prometheus-exporter` |
| `vllm` | vLLM inference engine | `vllm-marker-monitor` |
| `triton` | Triton inference server | `triton-integration-planned` |
| `kubernetes` | K8s pod/device-plugin/DaemonSet | `k8s-pod-to-gpu-mapping` |
| `go-cgo` | Go ↔ C bridge via CGO | `cgo-bridge-pattern` |
| `linux-kernel` | kernel-level mechanisms (kprobes, perf, sched) | `scheduler-bpf-hooks` |

### Status tags

| Tag | Use when the subject is | Example note |
|-----|--------------------------|--------------|
| `stable` | shipped and supported | most notes |
| `experimental` | shipped but interface unstable | `mcp-integration` |
| `deprecated` | still present but slated for removal | (no current examples) |

### Phase tags

| Tag | Use when the concept first shipped in | Example note |
|-----|----------------------------------------|--------------|
| `phase-1` | Phase 1 (Dead Code Removal) | `bpftime-removal` |
| `phase-2` | Phase 2 (Critical Bug Fixes) | `per-cpu-aggregation-bug-fix` |
| `phase-2.0.5` | Phase 2.0.5 (Build-Gate Closure) | `cgo-cflags-pin` |
| `phase-2.1` | Phase 2.1 (Kernel Metrics Recovery) | `kernel-symbolizer-lru` |
| `phase-3` | Phase 3 (Dependency Modernization) | `go-nvml-dlopen` |
| `phase-4` | Phase 4 (Build + Stub Consistency) | `linux-stub-pattern` |
| `phase-5` | Phase 5 (Dynamic Configuration) | `sighup-reload-allowlist` |
| `phase-6` | Phase 6 (Production Hardening) | `component-allowlist` |
| `phase-7` | Phase 7 (Plugin Architecture) | `plugin-architecture` |
| `phase-8` | Phase 8 (Testbed Validation) | `validation-l1-l4` |
| `phase-8.5` | Phase 8.5 (Cross-Layer Simplification) | `event-correlator-slim` |
| `phase-9` | Phase 9 (Test Suite — narrowed) | `race-detector-gate` |
| `phase-9.1` | Phase 9.1 (Coverage Closure) | `test-seam-discipline` |

## Link Rules

- **Intra-vault links** MUST use Obsidian `[[wikilink]]` syntax. The bracket content is the target note's `id` (filename without `.md`). Example: `[[cuda-uprobe-monitor]]`.
- **External URLs** use standard CommonMark: `[text](https://example.com)`.
- **Code citations** inside note bodies use `path:line` or `path:line-range`. They are NOT wikilinks — they are inline prose references (see "Source-Citation Discipline" below).
- **Every atomic note MUST be linked from ≥1 MOC.** This is the no-orphans invariant (Pitfall 2). The lint script enforces this.
- **`related:` frontmatter** SHOULD list ≥3 inbound-or-outbound cross-references per note (DOC-04). Targeted notes can satisfy this via a combination of MOC links + `related:` entries + inline `[[wikilinks]]`.
- GitHub's CommonMark renderer renders `[[wikilinks]]` as literal text, not links (Pitfall 6). The README.md tells readers to clone and open in Obsidian for the full experience.

## Source-Citation Discipline

Per D-08 (Karpathy "show your work"), every code claim cites `path:line` or `path:line-range`. Discipline rules:

- **Repo-relative paths only.** NO absolute paths (`/Users/...`), NO `~/`, NO `file://`, NO URL hosts. The path resolves from the repo root.
- **Both `sources:` frontmatter AND inline body references** use the same `path:line` format. Frontmatter lists the primary files; body narrows to the specific symbol.
- **Range form preferred over single-line.** A range like `pkg/drivers/nvidia/cuda_uprobe.go:206-260` accommodates small edits without breaking the citation. Single-line form is acceptable for symbol declarations.
- **Lint script verifies** (a) the cited path exists in the repo, (b) the cited line number ≤ the file's actual line count, (c) for ranges, both endpoints are valid.
- **Blocklist** (T-09.5-02): notes MUST NOT cite files matching `*.env*`, `*credentials*`, `*secret*`, `*token*`, `*.pem`, `*.key`. The lint script rejects citations matching these globs even if the path exists.
- **Symbol naming in prose.** When citing a function, mention the function name in the surrounding prose so future maintainers can recover the symbol if the line number drifts after a refactor (Pitfall 1).

## Note Skeleton (Karpathy convention per D-02)

Every atomic note has these H2 sections in order:

1. `## What it is` — 1-2 paragraph definition. Reference templates substitute `## What it lists`; how-to notes substitute `## What you will do`.
2. `## Why it matters` — consumer / load-bearing role. Who or what depends on this?
3. `## How it works` — mechanism with `path:line` citations. How-to notes use this section for an explicit numbered step list.
4. `## See also` — bulleted list of `[[wikilinks]]` to related notes.

The 4-section skeleton makes notes self-contained for LLM ingestion (D-11): a fresh LLM loading just one note plus the notes referenced in `related:` can answer "what is this", "how does it work", "when would I use it" without any other context.

MOC notes follow a different skeleton (see "MOC Structure" below).

The canonical templates live at `_templates/concept.md`, `_templates/api.md`, `_templates/howto.md`, `_templates/troubleshooting.md`, `_templates/decision.md`, `_templates/reference.md`, and `_templates/moc.md`. When in doubt, copy `_templates/concept.md` and edit.

## MOC Structure (D-06)

The vault root holds **exactly 7 MOCs**, each with `type: moc` frontmatter:

| MOC | Audience filter | Primary purpose |
|-----|------------------|-----------------|
| `MOC-developer.md` | `audience` contains `developer` | Entry point for internal contributors |
| `MOC-user.md` | `audience` contains `user` | Entry point for operators / SREs deploying the agent |
| `MOC-architecture.md` | system-level slice (developer audience) | Architecture and design hub |
| `MOC-probes.md` | probes slice (developer + user) | Every probe with cross-links to its concepts / APIs / troubleshooting |
| `MOC-apis.md` | api slice (developer + integrator) | Every gRPC method, REST endpoint, MCP tool, Prometheus metric |
| `MOC-integrations.md` | integrations slice (developer + integrator + user) | vLLM, Triton, CUDA, Kubernetes, loxilb integration hubs |
| `MOC-troubleshooting.md` | troubleshooting slice (developer + user) | Diagnostic flow + every troubleshooting note |

Each MOC body is structured as **audience-grouped H2 sections**:
- Single-audience MOCs (developer-only, user-only) use a single `## Notes` section.
- Multi-audience MOCs use one H2 per audience: `## For developers`, `## For users`, `## For integrators`.

Within each audience H2, links are bulleted: `- [[note-id]] — one-line description`.

Every atomic note MUST be linked from at least one MOC. This is the SC-1 invariant.

## Wave-2 Insertion Markers (operational rule)

Wave 2 of Phase 9.5 (Plans 9.5-02 through 9.5-08) writes content into 7 disjoint domain clusters. Each plan inserts links into the shared MOCs and into `llms.txt`. To prevent merge conflicts in parallel worktree execution (Pitfall 4), every shared file ships explicit insertion markers of the form:

```
<!-- WAVE-2-INSERT cluster-N -->
```

Wave-2 plans grep for their assigned marker and insert `[[wikilink]] — description` rows immediately after the marker (replacing the placeholder line `_(empty — populated by plan 9.5-0N)_`). Cluster assignments:

| Cluster | Plan | Folders owned | Primary MOC(s) |
|---------|------|---------------|----------------|
| cluster-2 | 9.5-02 | `architecture/`, `concepts/` (arch slice), `decisions/` (arch slice) | MOC-architecture, MOC-developer |
| cluster-3 | 9.5-03 | `probes/` | MOC-probes, MOC-developer |
| cluster-4 | 9.5-04 | `hardware/`, `howto/add-*` | MOC-developer, MOC-user |
| cluster-5 | 9.5-05 | `apis/`, `reference/` | MOC-apis, MOC-developer, MOC-user |
| cluster-6 | 9.5-06 | `integrations/` | MOC-integrations, MOC-developer, MOC-user |
| cluster-7 | 9.5-07 | `troubleshooting/`, `decisions/` (distilled ADRs) | MOC-troubleshooting, MOC-developer, MOC-architecture, MOC-probes, MOC-apis |
| cluster-8 | 9.5-08 | `howto/deploy-*`, `howto/install-*`, `howto/configure-*` | MOC-user, MOC-developer, MOC-integrations, MOC-troubleshooting |

Marker assignment per MOC:

| File | Markers it carries |
|------|--------------------|
| `MOC-developer.md` | cluster-2, cluster-3, cluster-4, cluster-5, cluster-6, cluster-7, cluster-8 (7 markers) |
| `MOC-user.md` | cluster-5, cluster-6, cluster-7, cluster-8 (4 markers) |
| `MOC-architecture.md` | cluster-2, cluster-7 (2 markers) |
| `MOC-probes.md` | cluster-3, cluster-5, cluster-7 (3 markers) |
| `MOC-apis.md` | cluster-5, cluster-7 (2 markers) |
| `MOC-integrations.md` | cluster-6, cluster-8 (2 markers) |
| `MOC-troubleshooting.md` | cluster-7, cluster-8 (2 markers) |
| `llms.txt` | cluster-2 (Concepts), cluster-3 (Probes), cluster-4 (Hardware), cluster-5 (APIs), cluster-6 (Integrations), cluster-7 (Troubleshooting + Decisions), cluster-8 (How-tos) (8 markers across the 8 sections — Concepts marker also covers architecture content) |

Marker syntax is **exactly** `<!-- WAVE-2-INSERT cluster-N -->` (one space inside the comment text on each side). Marker presence is invariant: removing or renaming a marker between Wave-1 and Wave-2 is a lint failure.

## llms.txt Convention (D-09)

`docs/wiki/llms.txt` follows the emerging Karpathy llms.txt convention. The file has exactly:

- Line 1: `# loxilb-ebpf-agent`
- Line 2: blank
- Line 3: `> <one-sentence project summary>`
- Line 4: blank
- Eight H2 sections in this fixed order: `## Concepts`, `## Probes`, `## APIs`, `## Integrations`, `## Hardware`, `## How-tos`, `## Troubleshooting`, `## Decisions`. Each section contains a `<!-- WAVE-2-INSERT cluster-N -->` marker followed by `_(empty — populated by plan 9.5-0N)_` placeholder. Wave-2 replaces the placeholder with bulleted `- [<title>](<path>): <one-line description>` rows.
- A final `## Optional` section with rows pointing at the 7 MOCs plus a row pointing at `.planning/` for source-of-truth specs. This section is **stable** — populated entirely by this plan, NOT inserted by Wave-2.

The Optional section is the LLM's discovery surface for the MOCs and planning docs; the eight mandatory sections are the depth surface for the atomic notes.

## Exclusions from atomic-note count

The following files are **excluded** from the DOC-03 ≥100 atomic notes count, from frontmatter conformance, and from orphan checks:

- `_templates/*.md` — note-type skeletons (Pitfall 5)
- `_walkthroughs/*.md` — Plan 9.5-10 walkthrough scripts
- `MOC-*.md` (the 7 MOCs at vault root) — navigation hubs, not atomic notes
- `llms.txt` — LLM manifest
- `README.md` — vault intro
- `CONVENTIONS.md` — this file

All other `.md` files inside `docs/wiki/` count toward the atomic-note total and MUST pass frontmatter + link + citation lints.
