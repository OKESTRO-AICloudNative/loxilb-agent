---
phase: 02-critical-bug-fixes
plan: 06
type: execute
wave: 3
depends_on: [00, 01, 02, 03, 04, 05]
files_modified:
  - pkg/aimon/vllm/vllm_marker_monitor.go
  - pkg/gpumon/vllm_hello_monitor.go
  - pkg/gpumon/prometheus.go
  - pkg/gpumon/gpuebpf_linux.go
  - pkg/gpumon/nvml_linux.go
  - pkg/gpumon/types_linux.go
  - pkg/gpumon/types_stub.go
  - pkg/gpumon/grpc.go
  - main.go
  - options/options.go
autonomous: true
requirements: [BUG-06]
tags: [bugfix, logging, slog, migration, mechanical]

must_haves:
  truths:
    - "Zero raw log.Printf / log.Println calls remain in any non-test, non-3rdparty Go file (SUCC-05)"
    - "slog.SetDefault is wired exactly once in main.go with config-driven handler selection (text or json) per D-03 + D-05"
    - "options.Config.Log.Format field exists (added in this plan) with validated enum `text`|`json`, default `text`"
    - "logrus calls remain UNTOUCHED across the codebase (Phase 2 D-01 scope: raw log.Printf only)"
    - "Existing gRPC golden fixtures still pass (make test / go test -run TestGoldenFixtures ./pkg/gpumon/... — no wire-format change)"
    - "Three commits produced per RESEARCH-revised D-25: (A) pkg/aimon/vllm 65 sites, (B) pkg/gpumon 75 sites across 7 files, (C) main.go slog.SetDefault formalization + LogFormat field wiring"
  artifacts:
    - path: "options/options.go"
      provides: "New LogFormat string field on Options + validation enum text|json + CLI flag / env var wiring + default 'text'"
      contains: "LogFormat"
    - path: "main.go"
      provides: "slog.SetDefault wired from opts.LogFormat (text → NewTextHandler, json → NewJSONHandler); Level parsed from opts.LogLevel; replaces the temporary bootstrap installed in BUG-03 plan"
      contains: "slog.NewJSONHandler"
    - path: "pkg/aimon/vllm/vllm_marker_monitor.go"
      provides: "65 log.Printf sites replaced with slog per D-04 heuristic + expanded keyword list"
      contains: "slog.Info"
    - path: "pkg/gpumon/*.go"
      provides: "75 log.Printf sites across 7 files replaced with slog"
      contains: "slog.Info"
  key_links:
    - from: "main.go slog.SetDefault"
      to: "options.Config.Log.Format"
      via: "switch on opts.LogFormat to choose TextHandler vs JSONHandler"
      pattern: "slog\\.NewJSONHandler"
    - from: "all migrated sites"
      to: "log/slog stdlib"
      via: "slog.Info/Warn/Error calls"
      pattern: "slog\\.(Info|Warn|Error)"
---

<objective>
Fix BUG-06: migrate all remaining 140 raw `log.Printf` / `log.Println` call sites (post-Phase-1, verified by RESEARCH §BUG-06 Census — not the stale ~202 count in CONTEXT.md D-01/D-25) to `log/slog`. Keep logrus untouched (D-01 scope boundary — Phase 3 DEP-02 handles logrus).

Land three commits per RESEARCH-revised D-25 (supersedes CONTEXT's ~4-6 estimate):
1. `refactor(aimon): migrate log.Printf to slog (BUG-06 part 1)` — `pkg/aimon/vllm/vllm_marker_monitor.go` (65 sites, single file).
2. `refactor(gpumon): migrate log.Printf to slog (BUG-06 part 2)` — `pkg/gpumon/*.go` (75 sites across 7 files).
3. `refactor(main): wire slog.SetDefault + add LogFormat config (BUG-06 part 3)` — formalizes the temporary bootstrap from BUG-03 with config-driven handler; adds `Options.LogFormat` field + flag/env wiring.

Purpose: Single consistent logger, visible at operator scrape level, structured attrs, per-level output. Replaces the 140 unstructured `log.Printf` trace lines that collide with slog output mid-migration.
Output: 10 files modified. Three atomic commits. Zero new deps.
</objective>

<execution_context>
@$HOME/.claude/get-shit-done/workflows/execute-plan.md
@$HOME/.claude/get-shit-done/templates/summary.md
</execution_context>

<context>
@.planning/phases/02-critical-bug-fixes/02-CONTEXT.md
@.planning/phases/02-critical-bug-fixes/02-RESEARCH.md
@.planning/phases/02-critical-bug-fixes/02-PATTERNS.md

<interfaces>
<!-- Migration heuristic (D-04 + RESEARCH expansion) -->
For each `log.Printf(format, args...)` site:
1. If message string contains literal `[ERROR]` / `[WARN]` / `[FATAL]` tag → use that level (OVERRIDES heuristic).
2. Else if message contains `error|failed|cannot|fatal` (case-insensitive) → `slog.Error`.
3. Else if message contains `warn|slow|retry|dropped|drop\b|stale|missing|⚠` (case-insensitive) → `slog.Warn`.
4. Else → `slog.Info`.
For `log.Println(...)` → treat as `log.Printf("%s", ...)` equivalent; same heuristic on the literal string arg.

<!-- Attribute keys (discretion per CONTEXT.md) -->
Snake_case: `pid`, `device_id`, `error_type`, `addr`, `path`, `error`, etc.
`err` interface → pass as `"error", err` (slog handles `.Error()` serialization — keeps structured output clean).

<!-- Verified per-file distribution (RESEARCH §BUG-06 Census) -->
| File | Count | Commit |
|------|-------|--------|
| pkg/aimon/vllm/vllm_marker_monitor.go | 65 | Commit A |
| pkg/gpumon/vllm_hello_monitor.go | 18 | Commit B |
| pkg/gpumon/prometheus.go | 14 | Commit B |
| pkg/gpumon/gpuebpf_linux.go | 14 | Commit B |
| pkg/gpumon/nvml_linux.go | 12 | Commit B |
| pkg/gpumon/types_linux.go | 9 | Commit B |
| pkg/gpumon/types_stub.go | 4 | Commit B |
| pkg/gpumon/grpc.go | 4 | Commit B (note: BUG-02 plan already added slog.Warn decode lines but left the 4 log.Printf lines at 110, 112, 139, 286 — this plan migrates those) |
| (options/options.go — new LogFormat struct field) | 0 log.Printf | Commit C |
| main.go (slog.SetDefault formalization) | 0 log.Printf | Commit C |
| **TOTAL** | **140** | — |
</interfaces>
</context>

<tasks>

<task type="auto" tdd="false">
  <name>Task 1 (Commit A): Migrate 65 sites in pkg/aimon/vllm/vllm_marker_monitor.go</name>
  <files>pkg/aimon/vllm/vllm_marker_monitor.go</files>
  <read_first>
    - pkg/aimon/vllm/vllm_marker_monitor.go (full file — read once, extract all 65 log.Printf sites + context; do not re-read)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §BUG-06 mass-rewrite → sample rewrites + import dance
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §BUG-06 log.Printf Census → expanded heuristic + sample rewrites
  </read_first>
  <action>
Replace every `log.Printf(...)` and `log.Println(...)` call in `pkg/aimon/vllm/vllm_marker_monitor.go` with the slog equivalent.

**Rewrite rule — format string → message + attrs:**
- `log.Printf("%s: %d events", name, count)` → `slog.Info("events counted", "name", name, "count", count)`
  - Strip bracketed prefix tags like `[vllm-marker-monitor]` from the message (they become uninteresting in structured output).
  - Lowercase the message as a short sentence.
  - Each `%s`/`%d`/`%v`/etc. corresponds to one key/value attr pair; derive the key name from the nearby identifier or format string context.

**Level classification (heuristic + overrides — see Interfaces block above):**
- `log.Printf("[vllm-marker-monitor] ⚠️ Process PID=%d loaded library from: %s", pid, path)`
  → `slog.Warn("vLLM process loaded library from unexpected path", "pid", pid, "path", path)` (⚠️ emoji override → Warn)
- `log.Printf("[vllm-marker-monitor] Failed to open marker library: %v", err)`
  → `slog.Error("failed to open marker library", "error", err)` (keyword: failed → Error)
- `log.Printf("[vllm-marker-monitor] Started monitor for PID=%d", pid)`
  → `slog.Info("started monitor", "pid", pid)` (no keyword → Info)

**Error wrap chains:** if the site is `log.Printf("prefix: %v", err); return fmt.Errorf("other: %w", err)` — leave the `fmt.Errorf` wrap untouched. Only replace the `log.Printf` line.

**Import dance:**
1. Add `"log/slog"` to imports.
2. AFTER all rewrites, run `goimports -w pkg/aimon/vllm/vllm_marker_monitor.go`.
3. If no `log.Printf` remains AND no other `log.*` call exists, goimports removes `"log"`. If any remains (e.g., `log.Fatal`), keep `"log"`. Do NOT touch `"github.com/sirupsen/logrus"` even if it's in the file's imports (D-01).

**Compile-check and commit (Commit A):**
```
git add pkg/aimon/vllm/vllm_marker_monitor.go
git commit -m "refactor(aimon): migrate log.Printf to slog (BUG-06 part 1)

65 raw log.Printf/log.Println sites in pkg/aimon/vllm/vllm_marker_monitor.go
replaced with log/slog per D-02..D-05 heuristic:

- error/failed/cannot/fatal keywords → slog.Error
- warn/slow/retry/dropped/stale/⚠ keywords → slog.Warn
- everything else → slog.Info

Format args lifted to slog attribute pairs with snake_case keys.
Message text stripped of bracketed prefixes, lowercased as sentences.
Error values passed as \"error\", err — slog formats via .Error().

logrus imports and calls untouched (Phase 3 DEP-02 scope).

BUG-06 part 1/3."
```

**Verification after commit:**
- `grep -c 'log\.Printf\|log\.Println' pkg/aimon/vllm/vllm_marker_monitor.go` equals 0.
- `go build ./pkg/aimon/vllm/...` exits 0.
- `make build && GOOS=darwin go vet ./...` both green.
- `go test -race ./...` green (no regression).
  </action>
  <acceptance_criteria>
    - `! grep -n 'log\.Printf\|log\.Println' pkg/aimon/vllm/vllm_marker_monitor.go`
    - `grep -c '"log/slog"' pkg/aimon/vllm/vllm_marker_monitor.go` equals 1
    - `grep -c 'logrus' pkg/aimon/vllm/vllm_marker_monitor.go` unchanged from pre-commit count (logrus untouched)
    - `make build` exit 0
    - `GOOS=darwin go vet ./...` exit 0
    - `go test -race ./...` exit 0
    - Commit A exists: `git log -1 --format=%s | grep -q 'BUG-06 part 1'`
  </acceptance_criteria>
  <verify>
    <automated>make build && GOOS=darwin go vet ./... && ! grep -n 'log\.Printf\|log\.Println' pkg/aimon/vllm/vllm_marker_monitor.go && go test -race ./...</automated>
  </verify>
  <done>65 sites rewritten; file compiles; logrus untouched; Commit A landed.</done>
</task>

<task type="auto" tdd="false">
  <name>Task 2 (Commit B): Migrate 75 sites across 7 pkg/gpumon files</name>
  <files>pkg/gpumon/vllm_hello_monitor.go, pkg/gpumon/prometheus.go, pkg/gpumon/gpuebpf_linux.go, pkg/gpumon/nvml_linux.go, pkg/gpumon/types_linux.go, pkg/gpumon/types_stub.go, pkg/gpumon/grpc.go</files>
  <read_first>
    - pkg/gpumon/vllm_hello_monitor.go (read once — 18 sites)
    - pkg/gpumon/prometheus.go (read once — 14 sites)
    - pkg/gpumon/gpuebpf_linux.go (read once — 14 sites)
    - pkg/gpumon/nvml_linux.go (read once — 12 sites)
    - pkg/gpumon/types_linux.go (read once — 9 sites)
    - pkg/gpumon/types_stub.go (read once — 4 sites)
    - pkg/gpumon/grpc.go (read once — 4 sites: lines 110, 112, 139, 286 per RESEARCH)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §BUG-06 mass-rewrite → sample rewrites
  </read_first>
  <action>
Apply the same rewrite rule as Task 1 across all seven files. Heuristic is identical.

**Per-file order (low-risk first):**
1. `pkg/gpumon/types_stub.go` (4 sites) — smallest file, darwin stub, minimal risk. Sample: `log.Printf("[TRACE] NewEBPFMonitor called on non-Linux platform, using mock")` → `slog.Info("NewEBPFMonitor on non-Linux, using mock")`.
2. `pkg/gpumon/grpc.go` (4 sites: lines 110, 112, 139, 286). Sample: `log.Printf("[gRPC] Starting server on %s", s.config.ListenAddr)` → `slog.Info("gRPC server starting", "addr", s.config.ListenAddr)`.
3. `pkg/gpumon/types_linux.go` (9 sites).
4. `pkg/gpumon/nvml_linux.go` (12 sites).
5. `pkg/gpumon/gpuebpf_linux.go` (14 sites). Note: this file has 14 log.Printf — check for any stdlib `"log"` import usage outside log.Printf; keep the import only if still needed.
6. `pkg/gpumon/prometheus.go` (14 sites). Pay attention: this file ALSO was touched by BUG-02 plan (Wave 1) to add the `apiDecodeErrors` counter + `RecordDecodeError` method. Those additions stay intact — only log.Printf migrates.
7. `pkg/gpumon/vllm_hello_monitor.go` (18 sites) — largest in this batch.

**Per file, the cycle is:**
1. Read file (you already did in read_first).
2. Replace each log.Printf with slog equivalent per heuristic.
3. `goimports -w <file>` — adds `"log/slog"`, removes `"log"` if unused.
4. Confirm `grep log.Printf <file>` returns 0.
5. Confirm `go build ./pkg/gpumon/...` exits 0.

Do NOT stage between files — all 7 files go in one commit.

**After all 7 files done, verify globally:**
- `make build && GOOS=darwin go vet ./... && go test -race ./...` all green.
- `go test -run TestGoldenFixtures ./pkg/gpumon/...` green (wire-format unchanged).
- `grep -rn 'log\.Printf\|log\.Println' pkg/gpumon/ --include='*.go'` returns zero test-excluded hits.

**Commit B:**
```
git add pkg/gpumon/vllm_hello_monitor.go pkg/gpumon/prometheus.go \
    pkg/gpumon/gpuebpf_linux.go pkg/gpumon/nvml_linux.go \
    pkg/gpumon/types_linux.go pkg/gpumon/types_stub.go pkg/gpumon/grpc.go
git commit -m "refactor(gpumon): migrate log.Printf to slog (BUG-06 part 2)

75 raw log.Printf/log.Println sites across 7 files in pkg/gpumon/
replaced with log/slog per D-02..D-05 heuristic (same rules as part 1).

Files (sites): vllm_hello_monitor.go (18), prometheus.go (14),
gpuebpf_linux.go (14), nvml_linux.go (12), types_linux.go (9),
types_stub.go (4), grpc.go (4).

grpc.go retains the slog.Warn decode lines added by BUG-02 (Wave 1);
this commit migrates the remaining 4 log.Printf at 110/112/139/286.

logrus imports and calls untouched (Phase 3 DEP-02 scope).

BUG-06 part 2/3."
```
  </action>
  <acceptance_criteria>
    - `! grep -rn 'log\.Printf\|log\.Println' pkg/gpumon/ --include='*.go' | grep -v _test.go`
    - For each of the 7 files: `grep -c '"log/slog"' <file>` equals 1
    - `make build` exit 0
    - `GOOS=darwin go vet ./...` exit 0
    - `go test -race ./...` exit 0
    - `go test -run TestGoldenFixtures ./pkg/gpumon/...` exit 0 (wire format unchanged)
    - Commit B exists: `git log -1 --format=%s | grep -q 'BUG-06 part 2'`
    - `go test -run 'TestHandleHealthDecodeError|TestHandleCapacityDecodeError' ./pkg/gpumon/...` still PASS (BUG-02 tests unaffected)
  </acceptance_criteria>
  <verify>
    <automated>make build && GOOS=darwin go vet ./... && ! grep -rn 'log\.Printf\|log\.Println' pkg/gpumon/ --include='*.go' | grep -v _test.go && go test -race ./... && go test -run TestGoldenFixtures ./pkg/gpumon/...</automated>
  </verify>
  <done>75 sites across 7 files rewritten; golden fixtures still pass; Commit B landed.</done>
</task>

<task type="auto" tdd="false">
  <name>Task 3 (Commit C): Add Options.LogFormat field + wire config-driven slog.SetDefault in main.go</name>
  <files>options/options.go, main.go</files>
  <read_first>
    - options/options.go (read full file — confirm Options struct shape; verify RESEARCH Drift #4 that `LogFormat` does NOT currently exist)
    - main.go (read the slog.SetDefault bootstrap installed by BUG-03 plan — it's the temporary TextHandler-only version we are replacing here; read startup region to confirm ordering)
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §BUG-06 main.go slog.SetDefault placement + Drift #4 LogFormat drift + Open Question 1
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §BUG-06 per-file commit split → commit 3
  </read_first>
  <action>
**Step 1: Add LogFormat field to Options struct.** Open `options/options.go`. Find the existing `LogLevel string` field on the `Options` struct. Add immediately below it:

```go
// LogFormat selects the slog handler for stderr output.
// Values: "text" (default, human-readable) or "json" (structured, ops).
// Added Phase 2 BUG-06 D-03; Phase 3 DEP-02 will reuse for logrus→slog migration.
LogFormat string
```

**Step 2: Wire CLI flag / env var.** In the same file, find where `LogLevel` is bound to a CLI flag (look for the Kingpin/`flag.StringVar`/similar call). Add the parallel wiring for `LogFormat`. Use whatever flag library is already in use — look for "log-level" handling and mirror the shape. Example (if using `flag` stdlib):

```go
flag.StringVar(&opts.LogFormat, "log-format", "text", "log handler format: text | json")
```

If there's a `LoadConfig` viper/env pattern, add `LogFormat` with default `"text"` and env-var binding if other Options fields are env-bound. The exact binding depends on the existing library.

**Step 3: Add validation.** After LoadConfig, add an enum check (anywhere the existing LogLevel is validated, or add a new helper):

```go
switch strings.ToLower(opts.LogFormat) {
case "text", "json", "":
    // valid (empty means use default "text")
default:
    return fmt.Errorf("invalid log-format %q: must be \"text\" or \"json\"", opts.LogFormat)
}
```

If `opts.LogFormat` is empty after parse, set it to `"text"` (default per D-03). Add `"strings"` and/or `"fmt"` imports as needed.

**Step 4: Replace temporary slog.SetDefault bootstrap in main.go.** Locate the TextHandler-only bootstrap installed by the BUG-03 plan (`slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, ...)))`). Replace with the config-driven form:

```go
// Install slog default handler from config.
// Level: parsed from opts.LogLevel ("debug"/"info"/"warn"/"error").
// Format: opts.LogFormat ("text" default, "json" for structured ops output).
// Must run BEFORE detectInstanceID so BUG-03's slog.Warn has a live sink.
slogLevel := parseSlogLevel(opts.LogLevel)
handlerOpts := &slog.HandlerOptions{Level: slogLevel}
var slogHandler slog.Handler
switch strings.ToLower(opts.LogFormat) {
case "json":
    slogHandler = slog.NewJSONHandler(os.Stderr, handlerOpts)
default:
    slogHandler = slog.NewTextHandler(os.Stderr, handlerOpts)
}
slog.SetDefault(slog.New(slogHandler))
```

Also add a `parseSlogLevel` helper (either in main.go or a new file — main.go is fine for phase 2):

```go
func parseSlogLevel(s string) slog.Level {
    switch strings.ToLower(s) {
    case "debug":
        return slog.LevelDebug
    case "warn", "warning":
        return slog.LevelWarn
    case "error":
        return slog.LevelError
    default:
        return slog.LevelInfo
    }
}
```

**Step 5: Verify SUCC-05 + SUCC-03-manual + build gates.**
- `grep -rn 'log\.Printf\|log\.Println' --include='*.go' . | grep -v 3rdparty | grep -v _test.go` returns empty (global SUCC-05).
- `grep -c 'slog\.SetDefault' main.go` equals 1 (D-05 — single install site).
- `grep -c 'slog\.NewJSONHandler' main.go` ≥ 1 (JSON path wired).
- `grep -c 'slog\.NewTextHandler' main.go` ≥ 1 (default path wired).
- `make build && GOOS=darwin go vet ./... && go test -race ./...` all green.

**Commit C:**
```
git add options/options.go main.go
git commit -m "refactor(main): wire slog.SetDefault + add LogFormat config (BUG-06 part 3)

- Adds Options.LogFormat string field with validated enum \"text\"|\"json\"
  (default \"text\"); CLI flag --log-format and any env-var binding that
  mirrors LogLevel. Resolves CONTEXT.md D-03 + RESEARCH Drift #4.

- Replaces the temporary slog.SetDefault bootstrap installed in BUG-03
  commit with the config-driven handler selector. parseSlogLevel maps
  opts.LogLevel to slog.Level; handler choice from opts.LogFormat.

- slog.SetDefault is still invoked exactly once, before detectInstanceID
  runs, satisfying D-05 and keeping BUG-03's D-08 slog.Warn live.

- No other file touched. Zero log.Printf remain anywhere in non-test,
  non-3rdparty code (SUCC-05 gate met).

BUG-06 part 3/3. Closes BUG-06 and Phase 2 SUCC-05."
```
  </action>
  <acceptance_criteria>
    - `grep -c 'LogFormat string' options/options.go` ≥ 1 (field exists)
    - `grep -c 'log-format' options/options.go` ≥ 1 (flag/env wiring)
    - `grep -c 'slog\.SetDefault' main.go` equals 1 (D-05 single site)
    - `grep -c 'slog\.NewJSONHandler' main.go` equals 1
    - `grep -c 'slog\.NewTextHandler' main.go` equals 1
    - `grep -c 'func parseSlogLevel' main.go` ≥ 1
    - `! grep -rn 'log\.Printf\|log\.Println' --include='*.go' . | grep -v 3rdparty | grep -v _test.go` (SUCC-05 gate)
    - `make build` exit 0
    - `GOOS=darwin go vet ./...` exit 0
    - `go test -race ./...` exit 0
    - Commit C exists: `git log -1 --format=%s | grep -q 'BUG-06 part 3'`
    - Three commits landed in sequence: `git log --oneline -3 | grep -c 'BUG-06 part'` equals 3
  </acceptance_criteria>
  <verify>
    <automated>make build && GOOS=darwin go vet ./... && go test -race ./... && [ "$(grep -rn 'log\.Printf\|log\.Println' --include='*.go' . | grep -v 3rdparty | grep -v _test.go | wc -l | tr -d ' ')" = "0" ] && grep -c 'slog\.SetDefault' main.go | grep -q '^1$'</automated>
  </verify>
  <done>LogFormat config wired; slog.SetDefault is config-driven; zero log.Printf remain anywhere; three commits landed; Phase 2 SUCC-05 met.</done>
</task>

</tasks>

<threat_model>
## Trust Boundaries

BUG-06 is purely internal. No external surface added. The only security-adjacent consideration is log output format — both TextHandler and JSONHandler escape attribute values automatically, preventing log-injection from untrusted strings passed as attrs.

## STRIDE Threat Register

| Threat ID | Category | Component | Disposition | Mitigation Plan |
|-----------|----------|-----------|-------------|-----------------|
| T-02-06-01 | Tampering / log integrity | log injection via attacker-controlled string concatenated into message | mitigate | D-04/D-13 design: pass untrusted data as ATTRIBUTE values (auto-escaped), never via format-string concatenation into the message. Re-audited in each migrated site. |
| T-02-06-02 | Information disclosure | verbose DEBUG output leaking PII | accept | Default level is Info; DEBUG requires explicit opts.LogLevel=debug. Operators opt in. |
| T-02-06-03 | Config injection | invalid LogFormat crashes startup | mitigate | Options validation at LoadConfig enum-checks `"text"|"json"|""` and returns error on any other value — fail-fast at startup, not at runtime. |
| T-02-06-04 | DoS | mid-migration log-scraper breakage | accept | Addressed by Pitfall 3 in RESEARCH — slog.SetDefault installed in BUG-03 commit means slog is live before BUG-06 bulk rewrites; operators see mixed format only briefly (single Phase 2 merge window). |
</threat_model>

<verification>
After all three commits:
- `! grep -rn 'log\.Printf\|log\.Println' --include='*.go' . | grep -v 3rdparty | grep -v _test.go` returns empty (SUCC-05)
- `grep -c 'slog\.SetDefault' main.go` equals 1 (D-05 — single install site)
- `make build && GOOS=darwin go vet ./... && go test -race ./...` all green
- `go test -run TestGoldenFixtures ./pkg/gpumon/...` green (no wire-format regression)
- BUG-02 tests still PASS (migration didn't break counter increment behavior)
- BUG-01 test still PASS (aggregation logic untouched)
- BUG-03 tests still PASS (detectLocalIP signature unchanged)
- logrus imports unchanged across codebase (D-01 boundary upheld) — sanity check via `grep -rn "github.com/sirupsen/logrus" --include='*.go' . | wc -l` returns the same count as pre-plan
</verification>

<success_criteria>
- SUCC-05 from ROADMAP: Logging output uses a single consistent logger — no raw log.Printf calls remain
- Three commits produced in order: BUG-06 part 1 → part 2 → part 3
- `Options.LogFormat` field added with default `"text"`, validated enum `text|json`
- slog.SetDefault is the single install site in main.go (D-05 compliance)
- logrus untouched across codebase (D-01 scope boundary respected)
- golden fixtures + BUG-01/02/03 tests all pass (no regression)
</success_criteria>

<output>
After completion, create `.planning/phases/02-critical-bug-fixes/02-06-SUMMARY.md` capturing:
- Per-file count of rewrites (expected: 65 + 18 + 14 + 14 + 12 + 9 + 4 + 4 = 140)
- Final SUCC-05 grep result: 0
- Three commit SHAs + message subject lines
- logrus import-count unchanged check (before vs after)
- Phase 2 close checklist snapshot — all SUCC-01..05 gates now green
</output>
