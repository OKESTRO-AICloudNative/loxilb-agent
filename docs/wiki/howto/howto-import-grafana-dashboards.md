---
id: howto-import-grafana-dashboards
title: How to import the bundled Grafana dashboards
type: howto
audience: [user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/grafana-dashboards]]"
  - "[[prometheus-exporter]]"
  - "[[howto-scrape-prometheus]]"
tags: [howto, prometheus, phase-1]
sources:
  - monitoring/grafana/dashboards
  - monitoring/grafana/provisioning/dashboards/dashboards.yml
  - monitoring/grafana/provisioning/datasources/datasources.yml
phase_introduced: 1
---

## What you will do

Load the 10 prebuilt Grafana dashboards that ship at
`monitoring/grafana/dashboards/` into your Grafana instance. The
dashboards visualize every metric family the agent exposes (GPU
overview, SLO, capacity, vLLM, CUDA, agent-self-metrics,
troubleshooting). The fastest path is Grafana's provisioning mechanism;
the manual `Import JSON` path also works for one-off installs.

## Prerequisites

- A Grafana instance (≥ 9.0).
- A Prometheus data source already wired into Grafana, scraping the
  agent — see `[[howto-scrape-prometheus]]`.
- Filesystem access to the Grafana host (for provisioning) **or**
  Grafana admin web access (for manual import).

## Steps

1. **Locate the bundled dashboards.** All 10 dashboards live at
   `monitoring/grafana/dashboards/`:

   - `agent-health.json`
   - `cuda-monitoring.json`
   - `gpu-capacity-planning.json`
   - `gpu-overview.json`
   - `gpu-processes.json`
   - `gpu-slo.json`
   - `gpu-troubleshooting.json`
   - `network-monitoring.json`
   - `vllm-inference.json`
   - `vllm-markers.json`

   The catalog overview is at `[[integrations/grafana-dashboards]]`.

2. **(Provisioning path, recommended) Copy provisioning configs and
   dashboards into Grafana's `/etc/grafana/provisioning/` tree.** The
   canonical provisioning configs live at
   `monitoring/grafana/provisioning/`:

   ```bash
   sudo cp monitoring/grafana/provisioning/dashboards/dashboards.yml \
     /etc/grafana/provisioning/dashboards/
   sudo cp monitoring/grafana/provisioning/datasources/datasources.yml \
     /etc/grafana/provisioning/datasources/
   sudo mkdir -p /var/lib/grafana/dashboards
   sudo cp monitoring/grafana/dashboards/*.json /var/lib/grafana/dashboards/
   sudo systemctl restart grafana-server
   ```

   The dashboards appear under their assigned folder (defined in
   `monitoring/grafana/provisioning/dashboards/dashboards.yml`) on
   the next Grafana load.

3. **(Manual path, alternative) Import each JSON via the UI.** In
   Grafana:

   - Navigate to `Dashboards → New → Import`.
   - Upload the dashboard JSON file (or paste its contents).
   - Pick your Prometheus data source.
   - Click `Import`.

   Repeat for each of the 10 dashboards.

4. **(Kubernetes alternative) Mount the dashboards via a
   ConfigMap.** If you run Grafana via the
   `grafana/grafana` Helm chart, create a ConfigMap per dashboard
   with the label the chart's sidecar watches
   (`grafana_dashboard: "1"`). The sidecar copies the JSON into
   the dashboard provisioning directory at runtime — no Grafana
   restart needed.

## Verification

- The 10 dashboards appear in the Grafana sidebar under the folder
  the provisioning config specifies (or under `General` for manual
  imports).
- Opening `GPU overview` renders panels with non-empty data within
  one scrape interval. Empty panels usually mean the data source is
  pointed at the wrong Prometheus or the agent is not being scraped
  — re-check `[[howto-scrape-prometheus]]`.
- `vLLM inference` only populates after the agent's
  `[[vllm-lifecycle-metrics]]` family is live — i.e. after
  `[[howto-enable-vllm-monitoring]]` is wired end-to-end.
- Each dashboard's PromQL panels reference the same metric names
  the agent emits (no recording rules required). The exporter
  surface is documented at `[[prometheus-exporter]]`.

## See also

- [[integrations/grafana-dashboards]] — overview of the 10 bundled dashboards
- [[prometheus-exporter]] — the metric surface the dashboards consume
- [[howto-scrape-prometheus]] — wire Prometheus before you wire Grafana
