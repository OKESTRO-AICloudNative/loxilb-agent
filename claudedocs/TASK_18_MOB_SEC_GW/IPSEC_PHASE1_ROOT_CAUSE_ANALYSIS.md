# IPsec Root Cause Analysis: secgw1 vs ipsec2

## Executive Summary

**Problem:** API-based IPsec configuration (secgw1) fails while manual configuration (ipsec2) works.

**Root Cause:** The issue is NOT in the strongSwan configuration itself, but in the **daemon lifecycle management** and **VTI interface + XFRM policy interaction** during reload operations.

---

## Detailed Analysis

### 1. **strongSwan Daemon Management Difference**

#### ipsec2 (WORKING):
```bash
# Uses systemd to manage the daemon
systemctl restart strongswan-starter
```

**What happens:**
- Systemd stops the old charon daemon gracefully
- Systemd starts a new charon daemon
- The new daemon reads all config files from scratch
- **Critical:** VTI interfaces remain UP and routing tables intact during restart

#### secgw1 (NOT WORKING):
```bash
# Manually stops daemon, then relies on loxilb API to reload
ipsec stop
# ... later ...
ipsec reload   # Called by loxilb API
```

**What happens:**
- `ipsec stop` terminates the charon daemon
- When first tunnel API call comes in, **no daemon is running**
- `ipsec reload` requires a running daemon - **it fails silently!**
- Even if `ipsec start` is called first, `ipsec reload` has issues (see #2 below)

---

### 2. **Critical Difference: `ipsec reload` vs `systemctl restart`**

| Aspect | `ipsec reload` | `systemctl restart strongswan-starter` |
|--------|----------------|----------------------------------------|
| **Daemon Process** | Sends SIGHUP to existing charon | Stops old process, starts new process |
| **XFRM Policies** | Keeps existing policies, adds new ones | **Clears ALL XFRM policies and recreates** |
| **XFRM States (SAs)** | Attempts to preserve active SAs | Clears and recreates from scratch |
| **VTI Interface** | Remains bound to old policies | Gets fresh policy binding |
| **Risk Level** | **HIGH - Can accumulate stale state** | Low - Clean slate |

---

### 3. **The Network Disconnect Issue (XFRM Policy Accumulation)**

When you call `ipsec reload` multiple times without full daemon restart:

```bash
# Iteration 1: Initial tunnel creation
ipsec reload  → Creates XFRM policy: mark=100 for 0.0.0.0/0 → 0.0.0.0/0

# Iteration 2: Tunnel deletion + new tunnel
ipsec reload  → Tries to update, but old policy remains
              → Creates NEW policy: mark=100 for 0.0.0.0/0 → 0.0.0.0/0
              → **Now you have 2 policies with same mark!**

# Iteration 3+: More API calls
ipsec reload  → Policy table gets corrupted
              → VTI routing breaks
              → **Network completely disconnected**
```

**Why does this happen?**
- strongSwan's `ipsec reload` uses **incremental updates** to XFRM
- It tries to be smart and preserve existing SAs
- But it's **not atomic** - if config changes significantly, old policies linger
- With `mark=100` on VTI interface, conflicting XFRM policies break routing

**Why doesn't ipsec2 have this problem?**
- `systemctl restart` does a **full stop + start**
- Kernel automatically **clears ALL XFRM policies and states** on daemon stop
- Fresh start ensures no policy accumulation

---

### 4. **The VTI + XFRM Policy Interaction**

```
┌─────────────────────────────────────────────────────────┐
│ Packet Flow in LoxiLB with IPsec                        │
└─────────────────────────────────────────────────────────┘

1. Packet arrives at llb1: dst=20.20.20.1
   ↓
2. LoxiLB eBPF load balancer: Selects backend (25.25.25.1 or 26.26.26.1)
   ↓
3. Routing decision: "25.25.25.0/24 via 77.77.77.1 dev vti100"
   ↓
4. **CRITICAL:** Packet enters VTI interface with mark=100
   ↓
5. Kernel checks XFRM policy: "mark=100, 0.0.0.0/0 → 0.0.0.0/0"
   ↓
6. Matches! Apply ESP encryption
   ↓
7. Encapsulated packet: outer(7.7.7.1 → 7.7.7.2) + ESP + inner(...)
   ↓
8. Transmit to remote peer

┌─────────────────────────────────────────────────────────┐
│ What happens during "ipsec reload" when policy corrupt?  │
└─────────────────────────────────────────────────────────┘

1-3. Same as above
   ↓
4. Packet enters VTI interface with mark=100
   ↓
5. Kernel checks XFRM policies:
   - Policy #1 (old): mark=100, 0.0.0.0/0 → 0.0.0.0/0, SA=STALE
   - Policy #2 (new): mark=100, 0.0.0.0/0 → 0.0.0.0/0, SA=ACTIVE
   ↓
6. **CONFLICT:** Kernel confused about which policy to use
   ↓
7. Options:
   a) Uses stale SA → Decryption fails at peer → Packet dropped
   b) No SA match → "XFRM policy block" → Packet dropped
   c) Wrong policy order → Routing loop → Network hang
```

---

### 5. **Why `ipsec start` Command Exists But Isn't Enough**

The `ipsec` command has several subcommands:

| Command | Purpose | When to Use |
|---------|---------|-------------|
| `ipsec start` | Start charon daemon | Initial setup ONLY |
| `ipsec stop` | Stop charon daemon | Shutdown or maintenance |
| `ipsec restart` | Stop + Start (like systemctl restart) | **Use this instead of reload!** |
| `ipsec reload` | SIGHUP to reload config | Small config changes (risky) |
| `ipsec up <tunnel>` | Initiate specific tunnel | After config loaded |
| `ipsec status` | Show tunnel status | Monitoring |

**Problem with current implementation:**
- We use `ipsec reload` thinking it's safe
- It's designed for **minor config tweaks** (add 1-2 tunnels)
- **Not designed for API-driven dynamic tunnel management**
- Should use `ipsec restart` or systemctl

---

### 6. **Production-Grade Solution Comparison**

#### Option A: Use `systemctl restart` (Recommended)

```go
func (h *IPsecH) reloadStrongSwan() error {
    tk.LogIt(tk.LogDebug, "[IPsec] Executing: systemctl restart strongswan-starter\n")
    cmd := exec.Command("systemctl", "restart", "strongswan-starter")
    output, err := cmd.CombinedOutput()
    
    if err != nil {
        tk.LogIt(tk.LogError, "[IPsec] strongSwan restart failed: %v, output: %s\n", err, string(output))
        return fmt.Errorf("strongSwan restart failed: %v", err)
    }
    
    tk.LogIt(tk.LogInfo, "[IPsec] strongSwan restarted successfully\n")
    
    // Wait for daemon to be ready
    time.Sleep(1 * time.Second)
    
    return nil
}
```

**Pros:**
- ✅ Clean slate every time
- ✅ No XFRM policy accumulation
- ✅ Reliable and predictable
- ✅ Same behavior as ipsec2

**Cons:**
- ❌ Briefly drops existing tunnels (~1-2 seconds)
- ❌ Requires systemd (not available in all environments)

---

#### Option B: Use `ipsec restart` command

```go
func (h *IPsecH) reloadStrongSwan() error {
    tk.LogIt(tk.LogDebug, "[IPsec] Executing: ipsec restart\n")
    cmd := exec.Command(IPsecCommandPath, "restart")
    output, err := cmd.CombinedOutput()
    
    if err != nil {
        tk.LogIt(tk.LogError, "[IPsec] strongSwan restart failed: %v, output: %s\n", err, string(output))
        return fmt.Errorf("strongSwan restart failed: %v", err)
    }
    
    tk.LogIt(tk.LogInfo, "[IPsec] strongSwan restarted successfully\n")
    time.Sleep(1 * time.Second)
    
    return nil
}
```

**Pros:**
- ✅ Works without systemd
- ✅ Clean XFRM state like systemctl
- ✅ Portable across distros

**Cons:**
- ❌ Still drops tunnels briefly
- ❌ `ipsec restart` is just wrapper for `stop` + `start`

---

#### Option C: Smarter reload (Advanced)

```go
func (h *IPsecH) reloadStrongSwan() error {
    // Check if this is first tunnel (daemon not running)
    cmd := exec.Command(IPsecCommandPath, "status")
    _, err := cmd.CombinedOutput()
    
    if err != nil {
        // Daemon not running, start it
        tk.LogIt(tk.LogInfo, "[IPsec] Starting strongSwan daemon...\n")
        cmd = exec.Command(IPsecCommandPath, "start")
        if output, err := cmd.CombinedOutput(); err != nil {
            return fmt.Errorf("start failed: %v, output: %s", err, output)
        }
        time.Sleep(1 * time.Second)
        return nil
    }
    
    // Daemon running - check if major changes require restart
    if h.requiresFullRestart() {
        // Full restart for major changes
        tk.LogIt(tk.LogInfo, "[IPsec] Major config change, performing full restart...\n")
        cmd = exec.Command(IPsecCommandPath, "restart")
    } else {
        // Minor changes, safe to reload
        tk.LogIt(tk.LogInfo, "[IPsec] Minor config change, reloading...\n")
        cmd = exec.Command(IPsecCommandPath, "reload")
    }
    
    if output, err := cmd.CombinedOutput(); err != nil {
        return fmt.Errorf("reload/restart failed: %v, output: %s", err, output)
    }
    
    return nil
}

func (h *IPsecH) requiresFullRestart() bool {
    // Detect if we're deleting/modifying tunnels (not just adding)
    // or if we have > 0 tunnels (any deletion happened)
    return true  // For Phase 1, always restart to be safe
}
```

---

### 7. **Recommended Production Guidelines**

#### For Phase 1 (Current):
```go
// Use systemctl restart for reliability
func (h *IPsecH) reloadStrongSwan() error {
    cmd := exec.Command("systemctl", "restart", "strongswan-starter")
    output, err := cmd.CombinedOutput()
    if err != nil {
        // Fallback to ipsec restart if systemctl not available
        cmd = exec.Command(IPsecCommandPath, "restart")
        output, err = cmd.CombinedOutput()
    }
    if err != nil {
        return fmt.Errorf("restart failed: %v, output: %s", err, output)
    }
    time.Sleep(1 * time.Second)
    return nil
}
```

#### For Phase 2 (Future):
- Implement XFRM netlink monitoring to detect policy conflicts
- Add tunnel health checks before/after reload
- Implement graceful reload strategies:
  - Keep old tunnels up during config generation
  - Atomic switchover after new config loaded
  - Fallback to old config if new one fails

---

## Summary Table

| Aspect | ipsec2 (Manual) | secgw1 (API - Current) | secgw1 (API - Fixed) |
|--------|----------------|------------------------|----------------------|
| **Setup** | Pre-created config files | API generates config | API generates config |
| **Daemon Start** | `systemctl restart` | `ipsec stop` (no start!) | `ipsec start` on init |
| **Config Reload** | N/A (one-time) | `ipsec reload` (broken) | `systemctl restart` |
| **XFRM Cleanup** | ✅ Full (on restart) | ❌ Incremental (accumulates) | ✅ Full (on restart) |
| **Network Stability** | ✅ Stable | ❌ Degrades over time | ✅ Stable |
| **Tunnel Drops** | ✅ One-time only | ❌ Silent failures | ⚠️ Brief drops on reload |

---

## Test Validation Steps

### Verify the Fix:

```bash
# 1. Start fresh environment
cd cicd/secgw1
./rmconfig.sh
./config.sh

# 2. Check daemon status
docker exec llb1 systemctl status strongswan-starter
docker exec llb1 ipsec status

# 3. Create tunnel via API
# (validation-simple.sh does this)

# 4. Verify XFRM policies (should have exactly 2 entries)
docker exec llb1 ip xfrm policy
# Expected: 2 policies (src → dst, dst → src) with mark=100

# 5. Delete and recreate tunnel multiple times
for i in {1..5}; do
    echo "Iteration $i"
    docker exec llb1 curl -X DELETE http://localhost:11111/netlox/v1/config/ipsec/tunnels/test-tunnel
    sleep 2
    # Check policy count - should return to 0
    docker exec llb1 ip xfrm policy | wc -l
    
    # Create again
    docker exec llb1 curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels ...
    sleep 2
    # Check policy count - should be 2
    docker exec llb1 ip xfrm policy | wc -l
done

# 6. Verify network still works
docker exec lh1 curl --max-time 10 20.20.20.1:2020
# Should return "server1" or "server2", NOT timeout
```

---

## Conclusion

The root cause is **NOT a configuration error**, but an **operational lifecycle issue**:

1. **`ipsec reload` is designed for minor config updates, not dynamic API-driven tunnel management**
2. **XFRM policy accumulation** from repeated reloads corrupts the VTI routing
3. **`systemctl restart strongswan-starter` provides clean state** by fully restarting the daemon

**Fix:** Replace `ipsec reload` with `systemctl restart strongswan-starter` (or `ipsec restart` as fallback).

This matches the behavior of ipsec2 and ensures stable operation in production.
