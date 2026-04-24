---
phase: 02-critical-bug-fixes
plan: 04
type: execute
wave: 2
depends_on: [00, 01, 02, 03]
files_modified:
  - main.go
  - main_test.go
autonomous: true
requirements: [BUG-03]
tags: [bugfix, networking, air-gap, startup, testability]

must_haves:
  truths:
    - "Air-gapped startup succeeds — agent boots, detectInstanceID returns hostname/localhost without panicking, even when no default route and no up non-loopback interfaces exist"
    - "Interface enumeration is tried FIRST, DNS dial is tried SECOND — exact order per D-06"
    - "Bridge-like interface names (docker*, veth*, br-*) are skipped per D-06 filter list"
    - "Multiple non-loopback interfaces → deterministic first-match by net.Interfaces() order (D-07)"
    - "Both-path failure emits slog.Warn('local IP unresolved — some metrics and endpoint-reporting will be unlabeled') and returns (nil, nil) — agent still starts (D-08)"
    - "detectLocalIP signature is injectable for tests: accepts lister + dialer function params (D-09)"
    - "Bootstrap slog.SetDefault runs BEFORE detectInstanceID so the D-08 warn has a handler"
    - "Four unit tests pass: SingleIface / MultiIface / NoNet / BridgeFilter"
  artifacts:
    - path: "main.go"
      provides: "detectLocalIP(lister, dialer) helper + updated detectInstanceID orchestrator; getExternalIP and getInternalIP deleted (folded into detectLocalIP)"
      contains: "func detectLocalIP"
    - path: "main_test.go"
      provides: "Four BUG-03 tests exercising injected fakes; zero real network I/O"
      contains: "TestDetectLocalIP_NoNet"
  key_links:
    - from: "main.go detectInstanceID"
      to: "main.go detectLocalIP"
      via: "ip, _ := detectLocalIP(net.Interfaces, dialUDPGoogle)"
      pattern: "detectLocalIP\\(net\\.Interfaces"
    - from: "main.go detectLocalIP both-fail branch"
      to: "slog default handler installed in main()"
      via: "slog.Warn('local IP unresolved — ...')"
      pattern: "slog\\.Warn.*local IP unresolved"
---

<objective>
Fix BUG-03: the agent fails to detect its own IP on an air-gapped system because today's `main.go:197-246` tries DNS-dial FIRST (no default route → returns ""), then falls through to interface enumeration (works — but by then `detectInstanceID` has already treated the DNS failure as authoritative and moved on wrongly, or more subtly, the ordering conflicts with the D-06 contract).

Refactor the startup IP-detection path per D-06..D-09:
1. Create a new `detectLocalIP(lister ifaceLister, dialer udpDialer) (net.IP, error)` helper that tries interface enumeration first (with bridge-prefix filtering), DNS dial second, and emits `slog.Warn` + returns `(nil, nil)` on both-fail.
2. Delete `getExternalIP` and `getInternalIP` (folded into `detectLocalIP`).
3. Replace `detectInstanceID`'s two-step helper chain with a single `detectLocalIP` call.
4. Install a minimal `slog.SetDefault(...)` BEFORE `detectInstanceID` runs so the D-08 warn has a live handler (RESEARCH Open Question 2 — interpreted as "bootstrap slog in BUG-03 commit").
5. Wire up the four Wave 0 tests with injected fakes — no real network I/O.

**Symbol-drift correction (RESEARCH Drift #3):** CONTEXT.md's D-09 references `detectLocalIP` as if it existed — it does not. Real current targets are `detectInstanceID` (line 195-215), `getExternalIP` (line 217-229), `getInternalIP` (line 231-246). The refactor CREATES `detectLocalIP` and CONSOLIDATES the helpers underneath.

Purpose: Observability agents MUST boot; bricking the agent on a benign air-gap edge case is worse than a labeled-empty metric. This fix makes the failure visible (warn log) without being fatal.
Output: 1 production file modified, 1 test file extended. Commit: `fix(net): interface enumeration primary, DNS fallback (BUG-03)`.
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
<!-- Current main.go shape (VERIFIED lines 195-246) -->
```go
func detectInstanceID() string {
    if externalIP := getExternalIP(); externalIP != "" { return externalIP }
    if internalIP := getInternalIP(); internalIP != "" { return internalIP }
    if hostname, err := os.Hostname(); err == nil { return hostname }
    return "localhost"
}

func getExternalIP() string {
    conn, err := net.Dial("udp", "8.8.8.8:80")
    if err != nil { return "" }
    defer conn.Close()
    localAddr := conn.LocalAddr().(*net.UDPAddr)
    return localAddr.IP.String()
}

func getInternalIP() string {
    addrs, err := net.InterfaceAddrs()
    if err != nil { return "" }
    for _, addr := range addrs {
        if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
            if ipnet.IP.To4() != nil {
                return ipnet.IP.String()
            }
        }
    }
    return ""
}
```

<!-- NEW surface this plan creates -->
```go
type ifaceLister func() ([]net.Interface, error)
type udpDialer   func() (net.IP, error)

func detectLocalIP(lister ifaceLister, dialer udpDialer) (net.IP, error)
func dialUDPGoogle() (net.IP, error)

// detectInstanceID() — SIGNATURE UNCHANGED, body refactored
```

<!-- Bootstrap slog pattern -->
```go
slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
    Level: slog.LevelInfo,
})))
```
</interfaces>
</context>

<tasks>

<task type="auto" tdd="true">
  <name>Task 1: Refactor main.go — add detectLocalIP, delete getExternalIP/getInternalIP, install slog.SetDefault bootstrap</name>
  <files>main.go</files>
  <read_first>
    - main.go (lines 1-30 for header + imports; lines 70-130 for startup region — pinpoint where LoadConfig finishes and detectInstanceID is called; lines 195-246 for the three target functions)
    - options/options.go (confirm Options struct does NOT have `LogFormat` field — RESEARCH Drift #4. This task deliberately does NOT add LogFormat — that is the BUG-06 plan's concern. Here we hardcode NewTextHandler per research recommendation.)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`main.go (MOD — BUG-03 + BUG-06 init)` section
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §BUG-03 Source Audit (critical drift §Drift #3)
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §Code Examples → BUG-03 (injected-fake pseudocode)
  </read_first>
  <behavior>
    - Before: DNS-dial first, iface-enum second; no bridge filtering; no air-gap visibility; helpers not injectable.
    - After: iface-enum first (with bridge filtering), DNS fallback, `slog.Warn` on both-fail, injectable via function parameters.
    - `detectInstanceID()` signature unchanged — external callers see no diff.
    - Side effect: minimal `slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, ...)))` installed near startup top (before `detectInstanceID`) so `slog.Warn` has a handler. BUG-06 will later formalize this from config (and may replace TextHandler with JSONHandler based on a future `LogFormat` key — deferred out of scope here).
  </behavior>
  <action>
**Step 1: Add imports.** In `main.go`'s import block, add `"log/slog"` and `"strings"` in sorted order. Keep existing imports. (`net`, `os`, `context`, etc. should already be there.)

**Step 2: Install slog.SetDefault bootstrap.** Locate where `options.LoadConfig(opts)` returns (around line 85-87 per RESEARCH). Immediately AFTER `LoadConfig` (and BEFORE any `logrus.ParseLevel(opts.LogLevel)` block — which can come after), add:

```go
// Bootstrap slog default handler so detectInstanceID's BUG-03 slog.Warn
// (and any other slog call before BUG-06 formalizes this) has a live sink.
// TextHandler on stderr at Info level is the Phase 2 default; Phase 3/5
// may replace with config-driven selection (LogFormat / LogLevel).
slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
    Level: slog.LevelInfo,
})))
```

**Step 3: Delete `getExternalIP` and `getInternalIP`.** These become dead code once `detectLocalIP` absorbs their logic. Remove the full function bodies from `main.go:217-246`.

**Step 4: Add the new types + helpers.** Insert (replacing the deleted region, or anywhere in the file — convention is near `detectInstanceID`):

```go
// ifaceLister abstracts net.Interfaces so tests can inject fake interfaces.
type ifaceLister func() ([]net.Interface, error)

// udpDialer abstracts the "dial a UDP address, observe local IP" trick so
// tests can inject a deterministic response (and avoid hitting 8.8.8.8 in CI).
type udpDialer func() (net.IP, error)

// detectLocalIP returns the local IPv4 using two best-effort strategies.
// Strategy 1 (air-gap-safe): enumerate non-loopback, up, non-bridge interfaces
// and return the first IPv4 address found (D-06). Iteration order is the
// kernel's net.Interfaces() order — deterministic per boot (D-07).
// Strategy 2 (fallback): dial a UDP socket to a public DNS and read the
// local address the kernel chose.
// Both fail: emit slog.Warn and return (nil, nil) — agent still boots (D-08).
// Parameter injection per D-09 keeps tests hermetic.
func detectLocalIP(lister ifaceLister, dialer udpDialer) (net.IP, error) {
    if ifaces, err := lister(); err == nil {
        for _, iface := range ifaces {
            if iface.Flags&net.FlagLoopback != 0 {
                continue
            }
            if iface.Flags&net.FlagUp == 0 {
                continue
            }
            // Skip bridge-like names by prefix (D-06 seed list). Operators
            // who need a specific interface can override in Phase 5 CONF-02.
            if strings.HasPrefix(iface.Name, "docker") ||
                strings.HasPrefix(iface.Name, "veth") ||
                strings.HasPrefix(iface.Name, "br-") {
                continue
            }
            addrs, _ := iface.Addrs()
            for _, a := range addrs {
                if ipnet, ok := a.(*net.IPNet); ok &&
                    !ipnet.IP.IsLoopback() &&
                    ipnet.IP.To4() != nil {
                    return ipnet.IP, nil
                }
            }
        }
    }
    if ip, err := dialer(); err == nil && ip != nil {
        return ip, nil
    }
    slog.Warn("local IP unresolved — some metrics and endpoint-reporting will be unlabeled")
    return nil, nil
}

// dialUDPGoogle is the production udpDialer — dials Google DNS and reads
// the local address the kernel chose. Used when interface enumeration yields
// nothing. No data is sent; the UDP socket is closed immediately.
func dialUDPGoogle() (net.IP, error) {
    conn, err := net.Dial("udp", "8.8.8.8:80")
    if err != nil {
        return nil, err
    }
    defer conn.Close()
    return conn.LocalAddr().(*net.UDPAddr).IP, nil
}
```

**Step 5: Rewrite `detectInstanceID`.** Replace the existing body (lines 197-215) with:

```go
func detectInstanceID() string {
    ip, _ := detectLocalIP(net.Interfaces, dialUDPGoogle)
    if ip != nil {
        return ip.String()
    }
    if hostname, err := os.Hostname(); err == nil {
        return hostname
    }
    return "localhost"
}
```

**Step 6: Run `goimports -w main.go`** and `gofmt -w main.go`.

**Step 7: Compile-check.** `make build` + `GOOS=darwin go vet ./...` must stay green.

**Important sequencing note (RESEARCH Open Question 2):** D-26 orders BUG-06 last. BUG-03 needs slog available. This plan interprets D-26 as "bulk BUG-06 rewrites last" and installs the minimal `slog.SetDefault` bootstrap HERE (in BUG-03 commit) because D-08 requires it. Wave 3 BUG-06 plan will LATER replace this TextHandler with a config-driven handler; do not pre-empt that here.

**Do NOT migrate the rest of main.go's log.Printf / logrus calls.** BUG-06 (Wave 3) owns that.
  </action>
  <acceptance_criteria>
    - `grep -c 'func detectLocalIP' main.go` equals 1
    - `grep -c 'func dialUDPGoogle' main.go` equals 1
    - `! grep -n 'func getExternalIP' main.go` (deleted)
    - `! grep -n 'func getInternalIP' main.go` (deleted)
    - `grep -c 'type ifaceLister func' main.go` equals 1
    - `grep -c 'type udpDialer func' main.go` equals 1
    - `grep -c 'slog\.SetDefault' main.go` equals 1 (one install site per D-05)
    - `grep -c 'slog\.Warn."local IP unresolved' main.go` equals 1
    - `grep -c 'strings\.HasPrefix(iface\.Name, "docker")' main.go` equals 1
    - `grep -c 'strings\.HasPrefix(iface\.Name, "veth")' main.go` equals 1
    - `grep -c 'strings\.HasPrefix(iface\.Name, "br-")' main.go` equals 1
    - `grep -c 'detectLocalIP(net\.Interfaces, dialUDPGoogle)' main.go` equals 1 (production wire-up)
    - `make build` exit 0
    - `GOOS=darwin go vet ./...` exit 0
    - `go test -race ./... -run TestGoldenFixtures` exit 0 (unchanged schema)
  </acceptance_criteria>
  <verify>
    <automated>make build && GOOS=darwin go vet ./... && grep -c 'func detectLocalIP' main.go | grep -q '^1$' && grep -c 'slog\.SetDefault' main.go | grep -q '^1$' && ! grep -q 'func getExternalIP' main.go && ! grep -q 'func getInternalIP' main.go</automated>
  </verify>
  <done>main.go has new detectLocalIP + dialUDPGoogle helpers; detectInstanceID routes through them; slog default handler is installed before detectInstanceID runs; old helpers deleted; build + vet green.</done>
</task>

<task type="auto" tdd="true">
  <name>Task 2: Wire the four TestDetectLocalIP_* tests in main_test.go</name>
  <files>main_test.go</files>
  <read_first>
    - main_test.go (Wave 0 scaffold with four t.Skip tests)
    - main.go (Task 1 output — confirm `detectLocalIP` signature and `ifaceLister`/`udpDialer` types are package-visible)
    - .planning/phases/02-critical-bug-fixes/02-PATTERNS.md §`main_test.go (NEW)` — specifically core table-driven pattern + the "Addrs() is a method" gotcha
    - .planning/phases/02-critical-bug-fixes/02-RESEARCH.md §BUG-03 Source Audit → Test placement recommendation
  </read_first>
  <behavior>
    - Each test passes a `lister` closure that returns a specific `[]net.Interface` + error combination.
    - Each test passes a `dialer` closure that returns a specific `(net.IP, error)` outcome.
    - Assertions: check the returned IP matches expected, or is nil.
    - Zero real network I/O.
  </behavior>
  <action>
**Gotcha: `net.Interface.Addrs()` is a METHOD** (not a field). Test cannot pre-populate it from outside unless the production `detectLocalIP` either:
  (a) accepts a separate `addrsOf func(net.Interface) ([]net.Addr, error)` injector, OR
  (b) uses interfaces with synthetic IP config that the kernel sees via `net.InterfaceAddrs()` (not feasible in pure unit tests).

Per PATTERNS.md, the cleanest fix is option (a): **add a third parameter to `detectLocalIP`**:

```go
// MODIFY main.go's detectLocalIP signature to accept a third injector:
type addrsLister func(iface net.Interface) ([]net.Addr, error)

func detectLocalIP(lister ifaceLister, addrsOf addrsLister, dialer udpDialer) (net.IP, error) {
    // ... inside the iface loop, replace `addrs, _ := iface.Addrs()` with:
    //     addrs, _ := addrsOf(iface)
}

// Update production call site in detectInstanceID:
ip, _ := detectLocalIP(net.Interfaces, func(iface net.Interface) ([]net.Addr, error) {
    return iface.Addrs()
}, dialUDPGoogle)
```

If you are executing Task 1 AND Task 2 together (you are — both are in this plan), land the three-parameter signature in Task 1 as a signature tweak so Task 2 can use it. Go back and adjust Task 1's detectLocalIP signature before running vet. Update the acceptance_criteria line `grep -c 'detectLocalIP(net\.Interfaces, dialUDPGoogle)' main.go equals 1` to match the three-arg form. Simpler to fix at Task 1 than fight the net.Interface.Addrs() method constraint here.

**After signature is three-arg, write the tests:**

Open `main_test.go` (Wave 0 scaffold). Keep Apache header + `package main` + no-build-tag. Update imports:

```go
import (
    "errors"
    "net"
    "testing"

    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"
)
```

Replace the four `t.Skip(...)` test bodies with real tests:

```go
func TestDetectLocalIP_SingleIface(t *testing.T) {
    ifaces := []net.Interface{
        {Index: 1, Name: "eth0", Flags: net.FlagUp},
    }
    addrsOf := func(iface net.Interface) ([]net.Addr, error) {
        if iface.Name == "eth0" {
            return []net.Addr{
                &net.IPNet{IP: net.ParseIP("10.0.0.5"), Mask: net.CIDRMask(24, 32)},
            }, nil
        }
        return nil, errors.New("unexpected iface")
    }
    lister := func() ([]net.Interface, error) { return ifaces, nil }
    dialer := func() (net.IP, error) { return nil, errors.New("should not be called") }

    ip, _ := detectLocalIP(lister, addrsOf, dialer)
    require.NotNil(t, ip, "single non-loopback up iface must return its IP")
    assert.Equal(t, "10.0.0.5", ip.String())
}

func TestDetectLocalIP_MultiIface(t *testing.T) {
    // Two non-loopback up ifaces; first-match wins (D-07).
    ifaces := []net.Interface{
        {Index: 1, Name: "eth0", Flags: net.FlagUp},
        {Index: 2, Name: "eth1", Flags: net.FlagUp},
    }
    addrsOf := func(iface net.Interface) ([]net.Addr, error) {
        switch iface.Name {
        case "eth0":
            return []net.Addr{&net.IPNet{IP: net.ParseIP("10.0.0.5"), Mask: net.CIDRMask(24, 32)}}, nil
        case "eth1":
            return []net.Addr{&net.IPNet{IP: net.ParseIP("172.16.0.9"), Mask: net.CIDRMask(16, 32)}}, nil
        }
        return nil, nil
    }
    lister := func() ([]net.Interface, error) { return ifaces, nil }
    dialer := func() (net.IP, error) { return nil, errors.New("should not be called") }

    ip, _ := detectLocalIP(lister, addrsOf, dialer)
    require.NotNil(t, ip)
    assert.Equal(t, "10.0.0.5", ip.String(), "first-match (eth0) wins per D-07")
}

func TestDetectLocalIP_NoNet(t *testing.T) {
    // Air-gap: iface lister returns error, dialer also fails.
    lister := func() ([]net.Interface, error) { return nil, errors.New("permission denied") }
    dialer := func() (net.IP, error) { return nil, errors.New("no route to host") }
    // addrsOf won't be called because lister errored; pass a noop.
    addrsOf := func(net.Interface) ([]net.Addr, error) { return nil, nil }

    ip, err := detectLocalIP(lister, addrsOf, dialer)
    assert.Nil(t, ip, "both-fail must return nil IP per D-08")
    assert.NoError(t, err, "D-08: return nil error, NOT propagate — agent must continue starting")
}

func TestDetectLocalIP_BridgeFilter(t *testing.T) {
    // Only bridge-like ifaces exist → all skipped → fall through to dialer.
    ifaces := []net.Interface{
        {Index: 1, Name: "docker0", Flags: net.FlagUp},
        {Index: 2, Name: "veth1abc", Flags: net.FlagUp},
        {Index: 3, Name: "br-bridge0", Flags: net.FlagUp},
    }
    addrsOf := func(iface net.Interface) ([]net.Addr, error) {
        // docker0 has an IP, but the filter should skip it before Addrs() runs.
        return []net.Addr{&net.IPNet{IP: net.ParseIP("172.17.0.1"), Mask: net.CIDRMask(16, 32)}}, nil
    }
    lister := func() ([]net.Interface, error) { return ifaces, nil }
    dialer := func() (net.IP, error) { return nil, errors.New("no route") }

    ip, _ := detectLocalIP(lister, addrsOf, dialer)
    assert.Nil(t, ip, "all ifaces filtered out (docker/veth/br-) AND dialer fails → nil per D-06+D-08")
}
```

Run `goimports -w main_test.go`. Verify `go test -run TestDetectLocalIP ./...` exits 0 with 4 PASS.
  </action>
  <acceptance_criteria>
    - `! grep -n 't\.Skip' main_test.go` (scaffolds lit up)
    - `grep -c 'func TestDetectLocalIP_SingleIface' main_test.go` equals 1
    - `grep -c 'func TestDetectLocalIP_MultiIface' main_test.go` equals 1
    - `grep -c 'func TestDetectLocalIP_NoNet' main_test.go` equals 1
    - `grep -c 'func TestDetectLocalIP_BridgeFilter' main_test.go` equals 1
    - `grep -c 'require\.NotNil' main_test.go` ≥ 2 (iface-match tests)
    - `grep -c 'assert\.Nil' main_test.go` ≥ 2 (NoNet + BridgeFilter tests)
    - `grep -c 'eth0' main_test.go` ≥ 2 (SingleIface + MultiIface use eth0)
    - `grep -c 'docker0' main_test.go` ≥ 1 (BridgeFilter uses docker0)
    - `go test -run TestDetectLocalIP ./...` exit 0; 4 PASS, 0 SKIP, 0 FAIL
    - `go test -race -run TestDetectLocalIP ./...` exit 0
    - Test runtime < 100ms (PATTERNS.md Pitfall 4 — no real network I/O)
  </acceptance_criteria>
  <verify>
    <automated>go test -race -run TestDetectLocalIP ./... 2>&1 | tee /tmp/bug03_test.log; grep -q 'PASS' /tmp/bug03_test.log && ! grep -q 'FAIL' /tmp/bug03_test.log && ! grep -q 'SKIP' /tmp/bug03_test.log</automated>
  </verify>
  <done>Four BUG-03 tests pass with injected fakes. No real network I/O. Test suite completes in &lt;100ms for this group.</done>
</task>

</tasks>

<threat_model>
## Trust Boundaries

BUG-03 is a startup-path concern — runs once at process init. The DNS dial to `8.8.8.8:80` is outbound only, not inbound. No attacker-controllable data crosses any boundary.

## STRIDE Threat Register

| Threat ID | Category | Component | Disposition | Mitigation Plan |
|-----------|----------|-----------|-------------|-----------------|
| T-02-03-01 | Information disclosure | air-gap warn log leaks network topology | mitigate | D-08 warn message is literal `"local IP unresolved — some metrics and endpoint-reporting will be unlabeled"` with NO interface names, IPs, or topology hints. Leakage prevented at message design. |
| T-02-03-02 | Denial of Service | DNS dial fallback hangs indefinitely on some air-gap configs | accept | `net.Dial("udp", "8.8.8.8:80")` has default timeout behavior inherited from the OS; on air-gap it fails fast (connection refused / network unreachable). Explicit timeout deferred to Phase 5 CONF-02. |
| T-02-03-03 | Spoofing | malicious interface synthesized via lister fake | accept | Lister is internal API, not attacker-reachable at runtime. Tests use it; production passes `net.Interfaces` directly. |
| T-02-03-04 | Tampering | iface enumeration returns attacker-chosen IPs | accept | Same reasoning — enumeration uses kernel-reported data. Kernel integrity is out of scope. |
</threat_model>

<verification>
After both tasks:
- `make build && GOOS=darwin go vet ./... && go test -race ./...` all green
- `go test -run TestDetectLocalIP ./...` — 4 PASS
- `go test -run TestGoldenFixtures ./pkg/gpumon/...` — PASS (gRPC schema unchanged)
- Static grep gates all pass
- Test suite runtime &lt; 100ms for BUG-03 group
- Manual smoke: start agent in a netns with no default route → confirms agent boots; log shows `"local IP unresolved"` warn; `/metrics` endpoint still serves (deferred to phase-close manual smoke)
</verification>

<success_criteria>
- SUCC-03 from ROADMAP: Agent detects its own IP address on an air-gapped system with no DNS connectivity (via interface enumeration) — verified by `TestDetectLocalIP_SingleIface` + `_BridgeFilter` + `_NoNet` assertions
- Single commit produced: `fix(net): interface enumeration primary, DNS fallback (BUG-03)`
- Includes minimal `slog.SetDefault` bootstrap (RESEARCH OQ 2 — interpreted as allowed given D-08 dependency). Commit body NOTES this and points forward to BUG-06 for formalization.
- `getExternalIP` and `getInternalIP` are dead code — deleted, not deprecated
</success_criteria>

<output>
After completion, create `.planning/phases/02-critical-bug-fixes/02-04-SUMMARY.md` capturing:
- main.go diff summary (lines added / removed / net delta)
- Confirmation `slog.SetDefault` bootstrap is ONE install site (D-05 compliance)
- Test runtime output
- Forward pointer: BUG-06 plan may replace the TextHandler default with config-driven selection (RESEARCH Drift #4 / Open Question 1)
</output>
