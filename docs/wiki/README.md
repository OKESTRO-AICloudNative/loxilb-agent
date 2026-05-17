# loxilb-ebpf-agent Wiki

`loxilb-ebpf-agent` is a comprehensive GPU and AI-centric observability agent that enables intelligent load balancing for LLM inference workloads. It combines eBPF kernel-space monitoring with a Go userspace control plane to provide real-time correlation between HTTP requests, GPU resource usage, and endpoint health — and exposes that data to the loxilb load balancer via a gRPC API and a Prometheus exporter. This wiki documents everything the agent shipped through Phases 1 through 9.1.

## How to read this wiki

This vault is **Obsidian-compatible**. For the best experience, clone the repository and open `docs/wiki/` as a vault in [Obsidian](https://obsidian.md). Obsidian renders `[[wikilinks]]` as navigable links and shows the **graph view** plus **backlinks panel** that make this kind of dense, atomic-note wiki easy to traverse.

If you are reading this on GitHub, you can still browse every file directly, but `[[wikilinks]]` appear as literal text rather than clickable links. Code citations use `path:line` form so you can jump to the source quickly via GitHub's file browser. See [[CONVENTIONS]] for the full source-citation discipline.

The wiki is organized into 10 domain folders under `docs/wiki/`. Foundational ideas live in `concepts/` and `architecture/`. Per-probe deep dives live in `probes/`. API definitions live in `apis/`. External system integrations live in `integrations/`. Driver internals live in `hardware/`. Operational recipes live in `howto/`. Diagnostic guides live in `troubleshooting/`. Distilled ADRs live in `decisions/`. Lookup tables live in `reference/`.

## Entry points

The 7 Map-of-Content (MOC) hubs are the recommended starting points. Each MOC is audience-filtered: pick the one that matches your role.

- [[MOC-developer]] — for contributors building or extending the agent
- [[MOC-user]] — for operators and SREs deploying the agent
- [[MOC-architecture]] — for system-level design and component overviews
- [[MOC-probes]] — for every probe (CUDA uprobe, vLLM markers, scheduler / memory / thermal probes, network probes)
- [[MOC-apis]] — for gRPC, REST, MCP, and Prometheus metric definitions
- [[MOC-integrations]] — for vLLM, Triton, CUDA, Kubernetes, and loxilb integrations
- [[MOC-troubleshooting]] — for diagnostic flows and per-symptom troubleshooting guides

For machine consumption (LLM clients, RAG pipelines, search indexers), see [`llms.txt`](llms.txt) at the vault root.

## Conventions

The vault follows the conventions documented in [[CONVENTIONS]]:

- Plain Markdown only — no MkDocs, no Docusaurus, no shortcodes (D-13)
- One concept per file (atomic notes per D-04)
- YAML frontmatter with the D-05 schema enforced by `scripts/wiki_lint.py`
- Tag taxonomy from D-07 (audience is in `audience:` frontmatter, NOT a tag)
- Every code claim cites `path:line` per D-08 ("show your work")
- Every atomic note is linked from at least one MOC (no orphans)

If a note breaks one of these rules, the lint script (Plan 9.5-09) will catch it. If you are authoring new notes, copy from one of the `_templates/` skeletons.
