# User Walkthrough — Debug Missing Prometheus Metrics

**Scenario:** You deployed the agent and metrics aren't showing up in Prometheus. You need to debug.

**Hop budget:** ≤3 hops from `MOC-user.md` to a runnable diagnostic command.

**How to use this script:** Open [[MOC-user]] in Obsidian. Follow the hops below. The destination note must give you a concrete diagnostic command (a `curl`, `kubectl logs`, `bpftool`, or similar) that you can paste into a terminal to make progress. If any hop fails to deliver an actionable next step within 3 clicks, that is a navigation failure to record in `09.5-VERIFICATION.md`.

If you do not have Obsidian, run the walkthrough on GitHub web view — `[[wikilinks]]` will appear as literal text rather than clickable links. The hop count is unchanged.

## Expected hops

1. **`MOC-user.md`** — In the **"Troubleshooting"** section you see [[troubleshoot-missing-metrics]] listed directly. (Alternatively the section header itself implicitly groups troubleshooting notes — operator can scan for "missing metrics" or "prometheus" keywords.) Click [[troubleshoot-missing-metrics]]. (1 hop)
2. **`troubleshooting/troubleshoot-missing-metrics.md`** — read the **Symptom** + **Likely cause** sections. The note explicitly lists three root causes and links them: probe-not-attaching, vllm-markers-not-loading, and bpf-load failures. From here you have already reached an actionable diagnostic — the **Diagnostic steps** section gives you `curl :9090/metrics | head -5`, `curl -s :9090/metrics | grep -c '^# HELP'`, and follow-on cross-links to the BPF-load + cap-bpf-missing failure modes. (2 hops)
3. **`troubleshooting/troubleshoot-cap-bpf-missing.md`** (optional 3rd hop if the symptom is BPF-load related) OR **`troubleshooting/troubleshoot-bpf-load-failed.md`** — both notes give you the root-cause fix: add `CAP_BPF` to the DaemonSet `securityContext.capabilities.add` (or run with `privileged: true` for development), then `kubectl rollout restart daemonset/loxilb-ebpf-agent`. (3 hops, only if needed)

Outcome: at hop 2 the operator already has a runnable command. If the root cause is a missing capability, hop 3 provides the manifest patch.

## What to record in 09.5-VERIFICATION.md

- **Total hops taken:** ____ (PASS if ≤ 3)
- **Did the destination note give a runnable diagnostic command?** (PASS / FAIL)
- **Any dead-ends:** ____
- **Notes visited (in order):** MOC-user → ____ → ____ → ____?
- **Did the operator reach a fix (not just a diagnostic) within the budget?** (Bonus PASS / FAIL)

## Why this scenario was chosen

"Metrics aren't showing up" is the single most common Prometheus-side complaint after a fresh deploy. The diagnostic path crosses three clusters: troubleshooting (the symptom note), integrations (Kubernetes deployment surface), and APIs (the Prometheus exporter contract). If the wiki cannot guide an operator from the MOC to a runnable command in ≤ 3 hops, the troubleshooting cluster is either under-cross-linked or the MOC-user link list misses the entry point.
