# Developer Walkthrough — Add a New Probe

**Scenario:** You are a new contributor. You want to add a new probe to track GPU power draw.

**Hop budget:** ≤3 hops from `MOC-developer.md` to an actionable answer (note that provides concrete next steps + reference implementations).

**How to use this script:** Open [[MOC-developer]] in Obsidian. Follow the hops below. After each hop, the wiki should provide a clear next step toward your goal. If any hop dead-ends or requires more than 3 clicks, that is a navigation failure to record in `09.5-VERIFICATION.md`.

If you do not have Obsidian, run the walkthrough on GitHub web view — `[[wikilinks]]` will appear as literal text rather than clickable links. The hop count is unchanged; you navigate by clicking the rendered Markdown link or by opening the file directly in the repo.

## Expected hops

1. **`MOC-developer.md`** — Skim the audience-grouped sections. Under **"Probes"** you find probe-related notes. Under **"Hardware and drivers"** you find [[howto-add-new-probe]] listed directly. Either of these is the next hop. Click [[MOC-probes]] under the natural-language tree of probe topics OR click [[howto-add-new-probe]] directly. (1 hop)
2. **`MOC-probes.md`** (if you went via `MOC-probes`) — find the "For developers" / how-to section and click [[howto-add-new-probe]]. (2 hops)
3. **`howto/howto-add-new-probe.md`** — this note contains the actionable 10-step recipe: implement the [[probe-provider-interface]] (`ProbeProvider`'s 6 methods), generate `bpf2go` bindings, wire `probes.Register("<name>", ...)` in `main.go`, add to `options.ProbesConfig`, follow the [[probes/scheduler-probe]] / [[probes/memory-probe]] / [[probes/thermal-probe]] reference implementations, run the `make test-commonmon` harness. Cross-links to the supporting concept notes (probe-provider-interface A10, probe-registry, plugin-lifecycle, test-seam-discipline) and the three reference probes are all reachable from this note in one further hop if needed. (3 hops)

Outcome: at hop 3 the contributor has a complete, ordered checklist with reference implementations and the canonical entry-point file `pkg/probes/probe.go:80-118` cited inline.

## What to record in 09.5-VERIFICATION.md

- **Total hops taken:** ____ (PASS if ≤ 3)
- **Did the destination note answer the question?** (PASS / FAIL)
- **Any dead-ends or missing cross-links:** ____
- **Any audience-tag drift** (a note that should have been visible from MOC-developer but wasn't): ____
- **Notes visited (in order):** MOC-developer → ____ → ____ → howto-add-new-probe?

## Why this scenario was chosen

Adding a new probe touches the full developer contract: the plugin interface (architecture cluster), a reference implementation (probes cluster), the registration entry point (control plane), the test seam (Phase 9.1 discipline), and the Prometheus metric wiring (APIs cluster). If the wiki cannot guide a contributor through this single workflow in ≤ 3 hops, the audience-tagging or the MOC link lists are wrong.
