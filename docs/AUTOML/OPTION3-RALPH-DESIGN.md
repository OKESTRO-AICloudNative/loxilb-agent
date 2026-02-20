# Option 3: Autonomous Feature & Model Search with Ralph

## Overview

**Ralph** is an AI coding agent loop at `/Users/gongseoghwan/go/src/ralph`.  
It reads a `prd.json` file (product requirements), spawns Claude Code / Amp sessions
to implement each user story, and loops until all stories are marked `done`.

In Option 3, Ralph drives **closed-loop, autonomous pipeline development**:

```
Cron trigger
    │
    ▼
Ralph reads prd-feature-search.json
    │
    ▼
Claude Code implements next user story
  (fetch metrics → edit pipeline params → submit run → wait → compare)
    │
    ▼
Ralph marks story done, loops to next story
    │
    ▼
Repeat until best feature set is converged
```

This means the **pipeline code itself evolves** across runs.  
Ralph doesn't just run the pipeline — it rewrites the pipeline script arguments,
records results, and designs the next experiment.

---

## Architecture

```
┌─────────────────────────────────────────────────────────────────────┐
│  Cron Job (daily 02:00)                                             │
│  cd /path/to/ml-pipeline/examples                                   │
│  ralph --prd prd-feature-search.json                                │
└─────────────────────────┬───────────────────────────────────────────┘
                          │
              ┌───────────▼──────────┐
              │  Ralph Loop          │
              │  ralph.sh            │◄──── prd-feature-search.json
              └───────────┬──────────┘
                          │  spawns
              ┌───────────▼──────────────────────────────────┐
              │  Claude Code / Amp session (per story)        │
              │                                               │
              │  Story 1: Fetch last run metrics from MLflow  │
              │  Story 2: Compute next random_seed            │
              │  Story 3: Select exploration strategy         │
              │  Story 4: Update run_config.json              │
              │  Story 5: Submit pipeline, poll for result    │
              │  Story 6: Compare vs Production model         │
              │  Story 7: Write experiment log entry          │
              └───────────────────────────────────────────────┘
```

---

## Files

| File | Purpose |
|------|---------|
| `prd-feature-search.json` | Ralph user stories for one search iteration |
| `run_config.json` | Current experiment parameters (auto-updated by Ralph) |
| `experiment_log.jsonl` | Append-only log of all runs and outcomes |
| `h2o-automl-pipeline-features.py` | Pipeline with Options 1+2 (already implemented) |

---

## prd-feature-search.json

```json
{
  "project": "H2O AutoML Autonomous Feature Search",
  "version": "1.0",
  "description": "Closed-loop feature subset and model search using H2O AutoML + MLflow. Each iteration selects a different feature subset, trains AutoML, compares against the Production model, and auto-promotes the winner.",
  "stories": [
    {
      "id": "S1",
      "title": "Fetch last run metrics",
      "status": "todo",
      "description": "Read experiment_log.jsonl. If it exists, parse the last entry to get previous run's accuracy, AUC, random_seed, selection_method, and feature_list_json. If the file does not exist, use defaults: accuracy=0.0, random_seed=42, selection_method='rf_importance'.",
      "acceptance_criteria": [
        "Script reads experiment_log.jsonl without crashing if file is missing",
        "Extracts last_accuracy, last_seed, last_method from last log entry",
        "Stores values in memory or a temp dict for use by next stories"
      ],
      "code_hint": "Python script: parse JSONL, get last line, json.loads() it."
    },
    {
      "id": "S2",
      "title": "Compute next random_seed",
      "status": "todo",
      "description": "Increment the previous run's random_seed by 1 (or use epoch seconds if no previous run exists). Write the new seed to run_config.json under the key 'random_seed'.",
      "acceptance_criteria": [
        "run_config.json is created or updated with new random_seed",
        "seed is monotonically increasing across runs"
      ],
      "code_hint": "import json, time; seed = last_seed + 1; write run_config.json"
    },
    {
      "id": "S3",
      "title": "Select exploration strategy",
      "status": "todo",
      "description": "Implement a bandit-style strategy selector. Track how many times each selection_method has been used in experiment_log.jsonl. Pick the method that has been used least often (UCB-style exploration). Available methods: 'rf_importance', 'rfe', 'random_subset'. Write chosen method to run_config.json under 'selection_method'.",
      "acceptance_criteria": [
        "Counts usage of each method from experiment_log.jsonl",
        "Selects least-used method (ties broken alphabetically)",
        "Writes selection_method to run_config.json"
      ],
      "code_hint": "Counter({'rf_importance':3,'rfe':2,'random_subset':1}) → choose 'random_subset'"
    },
    {
      "id": "S4",
      "title": "Compute feature_subset_ratio",
      "status": "todo",
      "description": "Based on the current run count from experiment_log.jsonl, cycle through a schedule of feature_subset_ratio values: [1.0, 0.8, 0.7, 0.6, 0.5]. This ensures different proportions of features are explored across runs. Write to run_config.json under 'feature_subset_ratio'.",
      "acceptance_criteria": [
        "Ratio cycles through the schedule based on run_count % len(schedule)",
        "Written to run_config.json"
      ],
      "code_hint": "schedule=[1.0,0.8,0.7,0.6,0.5]; ratio=schedule[run_count % len(schedule)]"
    },
    {
      "id": "S5",
      "title": "Submit pipeline run",
      "status": "todo",
      "description": "Read run_config.json. Submit h2o-automl-pipeline-features.py with --with-feat using the parameters in run_config.json. Capture the KFP run_id from the submission output. Poll KFP every 30 seconds until run status is 'Succeeded' or 'Failed' (max 60 minutes). Write the final status and run_id to run_config.json.",
      "acceptance_criteria": [
        "Pipeline is submitted with correct parameters from run_config.json",
        "Script polls and waits for completion",
        "run_id and final_status written to run_config.json"
      ],
      "code_hint": "Use subprocess to run: python h2o-automl-pipeline-features.py --submit --with-feat --selection-method <method> --random-seed <seed> --feature-subset-ratio <ratio> --monitor"
    },
    {
      "id": "S6",
      "title": "Fetch run results from MLflow",
      "status": "todo",
      "description": "Using the MLflow REST API, fetch the latest registered version of the model named 'h2o_automl_model'. Read its metrics (accuracy, auc, logloss). Also fetch the Production stage model metrics. Compare new vs Production. Record: new_accuracy, prod_accuracy, improvement_delta, was_promoted (True if new model is now in Production).",
      "acceptance_criteria": [
        "Connects to MLflow at mlflow_endpoint from run_config.json",
        "Reads new model version metrics",
        "Reads Production model metrics (if exists)",
        "Computes improvement_delta = new_accuracy - prod_accuracy",
        "Determines was_promoted from model stage in registry"
      ],
      "code_hint": "Use requests to call MLflow REST API: GET /api/2.0/mlflow/registered-models/get-latest-versions"
    },
    {
      "id": "S7",
      "title": "Append experiment log entry",
      "status": "todo",
      "description": "Append a JSON line to experiment_log.jsonl containing: timestamp, run_id, random_seed, selection_method, feature_subset_ratio, new_accuracy, new_auc, prod_accuracy, improvement_delta, was_promoted, features_used (from MLflow run tags or metrics). This log is the source of truth for future iterations.",
      "acceptance_criteria": [
        "One new JSON line appended to experiment_log.jsonl",
        "All required fields present",
        "File created if it does not exist"
      ],
      "code_hint": "with open('experiment_log.jsonl','a') as f: f.write(json.dumps(entry) + '\\n')"
    },
    {
      "id": "S8",
      "title": "Convergence check",
      "status": "todo",
      "description": "Read experiment_log.jsonl. If the last 5 consecutive runs all have was_promoted=False AND improvement_delta < 0.001, write a summary report 'convergence_report.md' stating that feature search has converged. List the top-3 feature configurations by accuracy. Otherwise write 'convergence: false' to run_config.json.",
      "acceptance_criteria": [
        "Checks last 5 entries for convergence condition",
        "Writes convergence_report.md if converged",
        "Writes convergence:false to run_config.json if not converged"
      ],
      "code_hint": "last_5 = entries[-5:]; converged = all(not e['was_promoted'] and e['improvement_delta'] < 0.001 for e in last_5)"
    }
  ]
}
```

---

## run_config.json (auto-managed, do not hand-edit)

```json
{
  "mlflow_endpoint": "mlflow.ml-platform.svc.cluster.local",
  "kfp_endpoint": "192.168.x.x",
  "model_name": "h2o_automl_model",
  "dataset_name": "wine",
  "max_models": 10,
  "max_runtime_secs": 180,
  "random_seed": 42,
  "selection_method": "rf_importance",
  "feature_subset_ratio": 0.7,
  "n_features_to_select": 0,
  "min_variance_threshold": 0.01,
  "max_correlation": 0.95,
  "enable_production_comparison": true,
  "promote_if_better": true,
  "comparison_metric": "accuracy",
  "run_id": null,
  "final_status": null,
  "convergence": false
}
```

---

## experiment_log.jsonl (append-only, one JSON object per line)

```jsonl
{"timestamp":"2025-01-01T02:05:00Z","run_id":"abc123","random_seed":42,"selection_method":"rf_importance","feature_subset_ratio":0.7,"new_accuracy":0.9500,"new_auc":0.9821,"prod_accuracy":null,"improvement_delta":null,"was_promoted":true,"n_features_used":9,"features_used":["alcohol","malic_acid","ash","alcalinity_of_ash","magnesium","total_phenols","flavanoids","nonflavanoid_phenols","proanthocyanins"]}
{"timestamp":"2025-01-02T02:07:00Z","run_id":"def456","random_seed":43,"selection_method":"rfe","feature_subset_ratio":0.8,"new_accuracy":0.9667,"new_auc":0.9934,"prod_accuracy":0.9500,"improvement_delta":0.0167,"was_promoted":true,"n_features_used":10,"features_used":["alcohol","malic_acid","ash","magnesium","total_phenols","flavanoids","proanthocyanins","color_intensity","hue","od280_od315_of_diluted_wines"]}
```

---

## Cron Setup

```bash
# /etc/cron.d/h2o-automl-feature-search
# Run daily at 02:00, autonomous feature search loop
0 2 * * * ubuntu cd /path/to/ml-pipeline/examples && \
    /usr/local/go/bin/ralph --prd prd-feature-search.json \
    >> /var/log/ralph-feature-search.log 2>&1
```

Or with Docker:

```bash
# Add to docker-compose.yaml service section for the ralph runner:
# ralph:
#   image: ghcr.io/your-org/ralph:latest
#   volumes:
#     - ./examples:/workspace
#   environment:
#     - ANTHROPIC_API_KEY=${ANTHROPIC_API_KEY}
#   command: ["--prd", "prd-feature-search.json"]
```

---

## Convergence Strategy

Each Ralph iteration selects parameters using a multi-armed bandit approach:

| Run | selection_method | feature_subset_ratio | random_seed | Outcome |
|-----|-----------------|---------------------|-------------|---------|
| 1   | rf_importance   | 1.0 (all features)  | 42          | Baseline promoted |
| 2   | rfe             | 0.8                 | 43          | +1.7% → promoted |
| 3   | random_subset   | 0.7                 | 44          | -0.3% → skipped  |
| 4   | rf_importance   | 0.6                 | 45          | +0.5% → promoted |
| 5   | rfe             | 0.5                 | 46          | -0.1% → skipped  |
| 6-10| ...             | ...                 | ...         | ...     |
| N   | *converged*     | *best found*        | *N*         | Report generated |

Convergence is declared when 5 consecutive runs fail to improve the Production model by ≥0.1%.  
At that point `convergence_report.md` lists the top configurations for human review.

---

## How This Differs From Manual Operation

| Aspect | Manual (Options 1+2 only) | Autonomous (Option 3 + Ralph) |
|--------|--------------------------|-------------------------------|
| Feature set selection | Human picks method + ratio | Ralph auto-selects via bandit |
| Scheduling | Cron runs fixed config | Cron triggers Ralph which evolves config |
| Result recording | MLflow only | MLflow + experiment_log.jsonl |
| Convergence detection | Human reviews MLflow UI | Automatic after 5 no-improvement runs |
| Code evolution | Fixed pipeline code | Ralph can rewrite pipeline arguments and even add new stories |
| Seed management | Manual or static | Auto-incremented by Ralph |

---

## Getting Started

```bash
# 1. Copy run_config template and fill in your endpoints
cp run_config.json.template run_config.json
# Edit: mlflow_endpoint, kfp_endpoint, model_name, dataset_name

# 2. Run first iteration manually to verify
cd /Users/gongseoghwan/go/src/ralph
./ralph.sh --prd /path/to/ml-pipeline/examples/prd-feature-search.json

# 3. Check the log
cat /path/to/ml-pipeline/examples/experiment_log.jsonl | python3 -m json.tool

# 4. Add to cron once verified
crontab -e
# 0 2 * * * /Users/gongseoghwan/go/src/ralph/ralph.sh --prd /path/to/prd-feature-search.json
```

---

## Relation to Options 1 and 2

```
Option 1 (H2O varimp in train_h2o_automl)
    └─► Records which features the best model used
    └─► Stored in output_metrics.json under "variable_importance"
    └─► Ralph Story S6 reads this from MLflow run tags

Option 2 (select_features component)
    └─► Explores different feature subsets each run
    └─► Ralph Stories S3+S4 decide the method and ratio
    └─► Ralph Story S5 submits the pipeline with those params

Option 3 (Ralph autonomous loop)
    └─► Orchestrates repeated Option 2 runs with evolving parameters
    └─► Uses Option 1 output to guide future feature selection
    └─► Converges to the best feature configuration automatically
```
