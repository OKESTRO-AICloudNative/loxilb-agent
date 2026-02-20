# Time Series AI Infra Monitoring — Ralph Autonomous Loop Design

## 1. Problem Statement

The loxilb-ebpf-agent emits ~50 Prometheus metrics spanning four layers:
GPU hardware (NVML), CUDA runtime (eBPF uprobes), vLLM inference phases, and
network/system health. These metrics are consumed by an AI infra operator for
three operational purposes:

| Use Case | Type | Action |
|---|---|---|
| Anomaly detection | Binary classification | Alert / circuit-breaker |
| Warning trigger | Binary with lookahead | Pre-emptive notification before threshold breach |
| Capacity planning | Regression | Scale GPU nodes, vLLM replicas, KV-cache allocation |

Each use case needs its own model, its own target label construction, and its own
quality gates. The feature space is large (~50 raw + ~200 derived time-series
features), changes weekly as workload patterns shift, and must be retrained daily
at 00:00:00 with the previous 24 hours of Prometheus data.

**The core challenge**: no human can manually tune feature sets, model types, and
quality thresholds across three tasks every day. Ralph provides the autonomous
loop that does this continuously.

---

## 2. Overall Architecture

```
00:00:00 UTC cron
        │
        ▼
┌───────────────────────────────────────────────────────────────────┐
│  Ralph Loop  (ralph.sh --prd prd-timeseries.json)                 │
│                                                                   │
│  Reads experiment_log.jsonl → decides next experiment params      │
│  Spawns Claude Code session per story → implements + runs         │
│  Appends result → convergence check → next day                   │
└───────────────┬───────────────────────────────────────────────────┘
                │ submits
                ▼
┌───────────────────────────────────────────────────────────────────┐
│  Kubeflow Pipeline: h2o_automl_timeseries_pipeline                │
│                                                                   │
│  [C1] fetch_prometheus_data                                       │
│    └─ Prometheus range query → wide-format CSV (one row/15s)      │
│                                                                   │
│  [C2] engineer_time_features                                      │
│    └─ lag, rolling stats, z-score, derived ratios, target label   │
│    └─ task_type param: "anomaly" | "warning" | "capacity"         │
│                                                                   │
│  [C3] select_features          ← REUSE from features pipeline     │
│    └─ rf_importance / rfe / random_subset                         │
│    └─ TimeSeriesSplit (no random CV)                              │
│                                                                   │
│  [C4] train_h2o_automl         ← EXTEND from features pipeline    │
│    └─ feature_list from C3, random_seed from Ralph                │
│    └─ varimp → output_metrics JSON                                │
│                                                                   │
│  [C5] register_model_mlflow    ← REUSE as-is                      │
│                                                                   │
│  [C6] validate_model_with_cond ← EXTEND from features pipeline    │
│    └─ existing: accuracy, AUC, logloss, latency                   │
│    └─ new: FPR, anomaly recall, forecast MAE, data staleness      │
└───────────────────────────────────────────────────────────────────┘
                │
                ▼
┌───────────────────────────────────────────────────────────────────┐
│  MLflow Registry                                                  │
│  Three registered models:                                         │
│    loxilb_anomaly_detector   (binary classifier)                  │
│    loxilb_warning_trigger    (binary classifier, 30-min horizon)  │
│    loxilb_capacity_forecast  (regressor, 4-hr horizon)            │
└───────────────────────────────────────────────────────────────────┘
                │
                ▼
┌───────────────────────────────────────────────────────────────────┐
│  Operator / Inference Layer                                       │
│    - Grafana alert rule calls anomaly model REST endpoint         │
│    - Capacity planner reads forecast model output every 4 hours   │
│    - Warning trigger fires Slack/PagerDuty 30 min before breach   │
└───────────────────────────────────────────────────────────────────┘
```

---

## 3. Data Flow: Prometheus → Training Features

### 3.1 Raw Metrics Fetched (C1: fetch_prometheus_data)

```
Prometheus HTTP API
  range_query(start=today-24h, end=today, step=15s)
  ├─ GPU layer  (per device_id, instance)
  │    gpu_temperature_celsius
  │    gpu_power_usage_milliwatts
  │    gpu_memory_used_bytes / total_bytes
  │    gpu_utilization_percent
  │    gpu_throttling
  │    gpu_health_score_overall / temperature / memory / utilization
  │
  ├─ CUDA layer (per device_id, pid)
  │    ebpf_kernel_launches          → rate() in pandas
  │    cuda_active_alloc_bytes
  │    cuda_alloc_count / free_count
  │    cuda_sync_duration_total_ns   → rate() → avg kernel exec time
  │    cuda_memcpy_h2d_bytes         → rate()
  │    cuda_memcpy_d2h_bytes         → rate()
  │
  ├─ vLLM layer (per instance, namespace)
  │    requests_active
  │    requests_total                → rate()
  │    schedule_waiting_requests
  │    schedule_batch_size
  │    schedule_preemptions_total    → rate()
  │    kv_cache_hit_ratio
  │    kv_cache_blocks{state="used"} / total
  │    decode_tokens_per_second
  │    prefill_duration_seconds      → histogram_quantile proxy
  │    decode_duration_seconds       → histogram_quantile proxy
  │
  └─ Network layer (per source, destination)
       network_latency_p99_ms
       network_retransmission_rate
       network_connections_active
       common_probe_events_dropped_total → rate()
```

**Output**: wide-format CSV, one row per (timestamp, instance, device_id).
Counter metrics pre-converted to per-15s rates.
Missing scrape gaps: forward-fill ≤ 2 min, flag > 2 min as `scrape_gap=1`.

### 3.2 Derived Features (C2: engineer_time_features)

**Per raw signal** across three time windows (5min=20pts, 15min=60pts, 1hr=240pts):

| Feature | Formula | Purpose |
|---|---|---|
| `*_lag_1` | value at t-1 | Short-term momentum |
| `*_lag_4` | value at t-4 (1 min ago) | Medium momentum |
| `*_lag_20` | value at t-20 (5 min ago) | Longer trend |
| `*_rollmean_5m` | rolling mean 20pts | Smoothed level |
| `*_rollstd_5m` | rolling std 20pts | Volatility / spike detection |
| `*_rollmean_1h` | rolling mean 240pts | Hourly baseline |
| `*_zscore_1h` | (x - rollmean_1h) / rollstd_1h | Deviation from normal |
| `*_delta` | x[t] - x[t-1] | Rate of change |

**Cross-metric derived ratios** (most important for anomaly detection):

| Feature | Formula | Detects |
|---|---|---|
| `gpu_memory_pressure` | `used / total` | OOM approach |
| `h2d_d2h_ratio` | `memcpy_h2d_rate / (memcpy_d2h_rate + 1e-9)` | Transfer stall |
| `queue_depth_ratio` | `waiting / (waiting + running + 1)` | Scheduler overload |
| `kv_cache_saturation` | `1 - kv_cache_hit_ratio` | Context reuse degradation |
| `kernel_per_request` | `kernel_launches_rate / (requests_active + 1e-9)` | GPU efficiency |
| `sync_per_kernel` | `sync_duration_rate / (kernel_launches_rate + 1e-9)` | Kernel latency proxy |
| `alloc_leak_rate` | `deriv(alloc_count - free_count)` | Memory leak signal |
| `probe_drop_rate` | `rate(events_dropped_total)` | Agent overload |

**Time encoding** (cyclical):

```
hour_sin = sin(2π * hour / 24)     hour_cos = cos(2π * hour / 24)
dow_sin  = sin(2π * dow / 7)       dow_cos  = cos(2π * dow / 7)
```

**Target label construction** — driven by `task_type` parameter:

```
task_type = "anomaly"
  → is_anomaly = 1 if ANY of:
      gpu_health_score_overall < 0.6
      gpu_throttling == 1
      probe_drop_rate > 0
      alloc_leak_rate > 1e6 (bytes/s)
      kv_cache_saturation > 0.95
      gpu_temperature_celsius > 85

task_type = "warning"
  → will_breach_30min = 1 if within next 30 min (120 rows):
      gpu_memory_pressure > 0.90, OR
      queue_depth_ratio > 0.80, OR
      gpu_temperature_celsius > 80
  (shift target 120 rows forward, align with current features)

task_type = "capacity"
  → target = requests_total_rate 4 hours ahead (240-row shift)
  → regression task, not binary
```

---

## 4. Ralph Autonomous Loop — Updated for Time Series

### 4.1 What Changes vs. OPTION3-RALPH-DESIGN.md

The original design targeted a generic wine/iris dataset with a single
classification task. For time series AI infra monitoring, Ralph must additionally:

1. **Manage three task types** — one pipeline run per task type per day
2. **Track concept drift** — compare yesterday's accuracy vs. last-7-days average
3. **Manage feature engineering hyperparameters** — not just feature subset ratio,
   but also lag window lengths, rolling window sizes
4. **Handle data staleness** — detect if Prometheus returned < 2 hours of data
   and abort rather than train on incomplete data
5. **Select comparison metric per task** — anomaly uses recall not accuracy;
   capacity uses MAE not AUC

### 4.2 Updated prd-timeseries.json Story Structure

Three story groups run per daily cron invocation (one per task type):

```
GROUP A: anomaly detector
  A1 → Fetch Prometheus data quality report (scrape coverage %)
  A2 → Abort if coverage < 80% (write abort reason to log)
  A3 → Select feature engineering config (lag windows, rolling windows)
  A4 → Select feature subset method (bandit: rf_importance / rfe / random)
  A5 → Submit h2o_automl_timeseries_pipeline --task-type anomaly
  A6 → Fetch result: recall@anomaly_class, FPR, AUC
  A7 → Compare vs Production loxilb_anomaly_detector
  A8 → Append to experiment_log_anomaly.jsonl
  A9 → Drift check: yesterday vs 7-day avg recall

GROUP B: warning trigger  (same structure, different quality metric = F1)

GROUP C: capacity forecast (same structure, different quality metric = MAE%)

GROUP D: Convergence + Reporting
  D1 → Cross-task summary: were any models promoted today?
  D2 → Identify most stable features (appear in top-10 for ≥5 consecutive days)
  D3 → Write daily_report_YYYY-MM-DD.md
  D4 → If all three tasks converged (5-day no-improve): alert operator
```

### 4.3 Feature Engineering Config — Ralph's New Exploration Space

In addition to the existing `selection_method` and `feature_subset_ratio` levers,
Ralph now also explores **feature engineering hyperparameters**:

| Parameter | Schedule / Bandit | Rationale |
|---|---|---|
| `lag_steps` | `[[1,4,20], [1,8,40], [1,4,8,20,40]]` | Short vs. long memory |
| `rolling_windows_min` | `[[5,15], [5,15,60], [15,60]]` | Granularity of statistics |
| `zscore_baseline_min` | `[60, 120, 240]` | Hourly vs. shift-long baseline |
| `feature_subset_ratio` | `[1.0, 0.8, 0.7, 0.6, 0.5]` | (same as before) |
| `selection_method` | bandit | (same as before) |

This means `engineer_time_features` becomes a configurable component, not
hard-coded, receiving these hyperparameters from Ralph via pipeline parameters.

### 4.4 run_config.json — Time Series Extensions

```json
{
  "prometheus_endpoint": "http://prometheus.monitoring.svc.cluster.local:9090",
  "training_window_hours": 720,
  "query_step_seconds": 15,
  "min_coverage_pct": 80.0,
  "task_types": ["anomaly", "warning", "capacity"],
  "active_task_type": "anomaly",
  "lag_steps": [1, 4, 20],
  "rolling_windows_min": [5, 15, 60],
  "zscore_baseline_min": 60,
  "selection_method": "rf_importance",
  "feature_subset_ratio": 0.7,
  "random_seed": 42,
  "comparison_metric_by_task": {
    "anomaly":  "recall",
    "warning":  "f1",
    "capacity": "mae_pct"
  },
  "quality_gates_by_task": {
    "anomaly":  { "min_recall": 0.85, "max_fpr": 0.10 },
    "warning":  { "min_f1": 0.75, "max_fpr": 0.15 },
    "capacity": { "max_mae_pct": 15.0 }
  }
}
```

### 4.5 experiment_log Schema (per task type)

```jsonl
{
  "timestamp": "2026-02-19T00:15:00Z",
  "task_type": "anomaly",
  "run_id": "abc-123",
  "data_coverage_pct": 98.5,
  "training_rows": 5520,
  "lag_steps": [1, 4, 20],
  "rolling_windows_min": [5, 15, 60],
  "zscore_baseline_min": 60,
  "selection_method": "rf_importance",
  "feature_subset_ratio": 0.7,
  "n_features_used": 42,
  "top_features": ["gpu_memory_pressure_zscore_1h", "alloc_leak_rate_rollstd_5m", "queue_depth_ratio_lag_1"],
  "recall_anomaly": 0.912,
  "fpr": 0.043,
  "auc": 0.967,
  "prod_recall": 0.887,
  "improvement_delta": 0.025,
  "was_promoted": true,
  "drift_score": 0.02,
  "abort_reason": null
}
```

---

## 5. Component Map: Reuse vs. New vs. Extend

| Component | Status | Change Required |
|---|---|---|
| `prepare_data` | **Replace** with `fetch_prometheus_data` | Full rewrite; Prometheus API, wide-format pivot, counter→rate |
| `engineer_time_features` | **New** | Lag, rolling, zscore, derived ratios, target label construction |
| `select_features` | **Reuse** | Add `TimeSeriesSplit` CV; remove random train/test split |
| `train_h2o_automl` | **Extend** | Add `task_type` param; regression mode for capacity; `feature_list` + `random_seed` already done |
| `register_model_mlflow` | **Reuse as-is** | Tag with `task_type` label |
| `validate_model_with_cond` | **Extend** | Add gates: `max_fpr`, `min_anomaly_recall`, `max_mae_pct`, `max_data_staleness_hours` |
| Pipeline orchestration | **Extend** | New `h2o_automl_timeseries_pipeline` + `--task-type` CLI flag |
| Ralph `prd.json` | **Replace** | Updated stories for Prometheus fetch, three task types, drift check |
| `run_config.json` | **Extend** | Add Prometheus endpoint, task config, lag/window params |
| `experiment_log.jsonl` | **Extend** | Add task_type, coverage_pct, drift_score, abort_reason |

---

## 6. Implementation Phases

### Phase 1 — Data Foundation (Week 1)
**Goal**: Replace wine dataset with real Prometheus data in the existing pipeline structure.

1. Implement `fetch_prometheus_data` component
   - Prometheus range query with label pivoting
   - Counter-to-rate conversion
   - Scrape gap detection and flagging
   - Output: `raw_metrics.csv` (wide format, ~5760 rows/day at 15s step)

2. Implement `engineer_time_features` component
   - Fixed lag/rolling config first (lag=[1,4,20], windows=[5,15,60])
   - Anomaly target label only
   - TimeSeriesSplit-compatible chronological split

3. Wire into existing `h2o_automl_pipeline_with_feature_selection`
   - Replace `prepare_data` call with `fetch_prometheus_data` + `engineer_time_features`
   - Submit one manual test run, verify H2O trains successfully

**Validation**: pipeline completes with real Prometheus data; model AUC > 0.7 on anomaly task.

---

### Phase 2 — Three Tasks + Extended Validation (Week 2)
**Goal**: Support all three task types and enforce time-series-specific quality gates.

1. Extend `train_h2o_automl` with `task_type` parameter
   - `anomaly` / `warning` → binary classification (existing H2O path)
   - `capacity` → regression (`aml.leader` evaluated with MAE)

2. Extend `validate_model_with_cond` with new gates
   - `max_fpr: float = -1.0` (anomaly/warning)
   - `min_anomaly_recall: float = 0.0` (anomaly only)
   - `max_mae_pct: float = -1.0` (capacity only)
   - `max_data_staleness_hours: float = -1.0` (all tasks)
   - `min_training_rows: int = 0` (catches Prometheus outage)

3. New pipeline `h2o_automl_timeseries_pipeline` with `--task-type` CLI flag

**Validation**: three separate daily runs (one per task type), all reach Production stage in MLflow.

---

### Phase 3 — Configurable Feature Engineering (Week 3)
**Goal**: Make `engineer_time_features` parameter-driven so Ralph can tune it.

1. Add parameters to `engineer_time_features`:
   - `lag_steps: str = "[1,4,20]"` (JSON list)
   - `rolling_windows_min: str = "[5,15,60]"` (JSON list)
   - `zscore_baseline_min: int = 60`

2. Propagate these from pipeline parameters → `run_config.json` fields

3. Update `select_features` to use `TimeSeriesSplit(n_splits=5)` for CV

**Validation**: two runs with different lag configs produce different feature importance rankings.

---

### Phase 4 — Ralph Integration (Week 4)
**Goal**: Replace manual cron submission with the full Ralph autonomous loop.

1. Write `prd-timeseries.json` (Stories A1–A9, B1–B9, C1–C9, D1–D4)

2. Write `run_state.py` helper scripts that each story calls:
   - `fetch_prometheus_coverage.py` (story A1/B1/C1)
   - `select_feature_config.py` (bandit + schedule logic, stories A3/B3/C3)
   - `submit_and_poll.py` (story A5/B5/C5)
   - `fetch_mlflow_results.py` (stories A6–A7)
   - `append_log.py` (stories A8/B8/C8)
   - `drift_check.py` (story A9/B9/C9)
   - `daily_report.py` (story D3)

3. Test Ralph loop manually for one full day cycle

4. Set up cron: `0 0 * * * ralph --prd prd-timeseries.json`

**Validation**: three days of autonomous runs, at least one model promoted per task.

---

### Phase 5 — Hardening (Week 5)
**Goal**: Production-grade reliability.

1. Abort guard: if Prometheus coverage < `min_coverage_pct`, Ralph writes abort reason and skips training (prevents training on stale data)

2. Drift alert: if 3 consecutive days show recall degradation > 5%, Ralph adds a new story to `prd-timeseries.json` that increases `training_window_hours` by 168 (adds one more week of data)

3. Feature stability report: stories D2 identifies features appearing in top-10 for ≥ 5 days — these become locked features in `run_config.json` to reduce variance

4. Multi-GPU support: pivot by `(instance, device_id)` and flatten into feature columns with prefixes: `gpu0_*`, `gpu1_*` — or train per-device if devices show different workload patterns

---

## 7. Key Design Decisions

### Why H2O AutoML and not a dedicated time series model (LSTM, Prophet)?

H2O AutoML wins here for three reasons specific to your setup:

1. **Tabular representation works** — with lag + rolling features, gradient-boosted trees (GBMs, XGBoost) routinely match LSTM accuracy on infrastructure metrics while being 10–100× faster to train daily
2. **H2O server is already deployed** in your ml-platform namespace — zero additional infrastructure
3. **AutoML handles multi-task switching** — same codebase runs anomaly (binary), warning (binary), and capacity (regression) by just changing the target column

Revisit LSTM/Transformer-based models in Phase 6 only if capacity forecast MAE > 20% after Phase 4 convergence.

### Why one model per task type, not one multi-output model?

The three tasks have fundamentally different horizons (now / +30min / +4hr) and different cost asymmetries (missing anomaly >> false positive for anomaly; the reverse for capacity planning). Separate models allow separate quality gates, separate promotion criteria, and independent rollback.

### Why `TimeSeriesSplit` instead of random split in `select_features`?

Random split in time series leaks future information into training, artificially inflating feature importance scores. `TimeSeriesSplit` with 5 folds respects temporal order: fold N always trains on data before fold N's test window.

### Why three `experiment_log.jsonl` files (one per task)?

Cross-task convergence is independent — anomaly detection may converge in 10 days while capacity forecasting takes 20. Separate logs allow independent convergence checks and simplify the bandit logic (no need to condition on task type in Counter queries).

### Ralph story granularity — one story per script call

Each story maps to exactly one Python helper script. This keeps Claude Code sessions short and focused, reduces token usage per session, and makes failures easy to diagnose (which script failed, why).

---

## 8. File Structure After Full Implementation

```
examples/
  h2o-automl-pipeline-features.py   ← existing, extended
  h2o-automl-timeseries-pipeline.py ← new, time series variant

  prd-timeseries.json                ← Ralph stories (replaces prd-feature-search.json for TS)
  run_config.json                    ← Ralph-managed config
  run_config.json.template           ← existing template

  experiment_log_anomaly.jsonl       ← append-only, per task
  experiment_log_warning.jsonl
  experiment_log_capacity.jsonl

  scripts/
    fetch_prometheus_coverage.py     ← Phase 4 helper
    select_feature_config.py
    submit_and_poll.py
    fetch_mlflow_results.py
    append_log.py
    drift_check.py
    daily_report.py

docs/
  TIMESERIES-RALPH-DESIGN.md         ← this file
  OPTION3-RALPH-DESIGN.md            ← original generic design
  loxilb-agent/
    METRICS_REFERENCE.md
    METRICS_QUALITY_VALIDATION.md
```
