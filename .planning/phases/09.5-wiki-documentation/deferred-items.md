# Deferred Items (09.5 wiki-documentation phase)

## 09.5-12 / LRU mislabel sites outside the gap-7 audit list

Wiki-wide `grep -rnE 'cap-with-counter LRU|cardinality LRU|LRU contract' docs/wiki/`
still finds residual LRU mislabel hits in files that were NOT in the
gap-7 audit list (i.e. not in {troubleshoot-cardinality-explosion.md,
troubleshoot-high-cpu-overhead.md, howto-scrape-prometheus.md, llms.txt}):

- `docs/wiki/MOC-apis.md:49` — MOC bullet `[[cardinality-guards]] — Phase 6 PROD-04 cap-with-counter LRU`
- `docs/wiki/MOC-developer.md:115` — MOC bullet (same line, copy-pasted)
- `docs/wiki/apis/gpu-device-metrics.md:63` — "carves this family OUT of the cardinality LRU"
- `docs/wiki/apis/plugin-health-gauge.md:27` — "NOT routed through the Phase 6 PROD-04 cardinality LRU"

These are sibling API-doc references that name the mechanism "LRU" in
prose adjacent to the carve-out rationale, not in `cardinality-guards.md`
or the explicit audit-list files. Out of scope for 09.5-12 (the plan's
must_haves list and the orchestrator-context audit list both terminate at
the five files above). Track for a follow-up audit-extension plan.

## 09.5-12 / _walkthroughs/llm_samples regenerated blob (covered by 09.5-14)

`docs/wiki/_walkthroughs/llm_samples/cardinality-guards.txt` still contains
the pre-edit `loxilb_agent_metrics_dropped_total{reason="cardinality"}`
counter and the LRU mislabel prose at lines 262, 274, 283, 287, 291, 294,
322, 327, 340. This blob is the *generated walkthrough* — plan 09.5-14
explicitly regenerates the blobs from the corrected sources after this
plan + 09.5-11 ship. Confirmed in 09.5-12-PLAN.md objective: "Plan 09.5-14
then regenerates the blobs and re-runs the SC-7-Q7/Q8/Q9 subagent tests
against the corrected source-of-truth." Out of scope for 09.5-12.

## 09.5-12 / wiki-lint pre-existing failure (out of scope)

`make wiki-lint` reports three errors against `docs/wiki/probes/CLAUDE.md`:
- missing or unparseable frontmatter
- only 0 inbound links (need ≥3)
- zero inbound links (orphan)

Confirmed pre-existing — identical errors with and without 09.5-12 edits applied
(stash comparison run 2026-05-18). The file is a `CLAUDE.md` agent-instruction
sidecar inside `docs/wiki/probes/`, which the linter incorrectly treats as a
wiki note. Out of scope for 09.5-12 (gap-closure on cardinality counter +
LRU mislabel). Fix path: either exclude `**/CLAUDE.md` from the wiki-lint
walker, or relocate the file outside `docs/wiki/`. Tracked here for a
follow-up phase.

