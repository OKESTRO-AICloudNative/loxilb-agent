# Using `/loxilb:knowledge --batch all` for Full CI/CD Documentation Extraction

**Date**: 2025-12-31
**Purpose**: Complete documentation generation from all 147 CI/CD scenarios
**Estimated Time**: 60-80 hours with parallel processing

---

## 🎯 What's New: `--batch all` Feature

### Before (Manual Classification):
```bash
# Had to manually specify complexity level
/loxilb:knowledge --batch simple    # Only 5 scenarios
/loxilb:knowledge --batch medium    # Only 33 scenarios
/loxilb:knowledge --batch complex   # Only a few scenarios
```

**Problem**: Missed ~100+ scenarios that weren't manually classified!

### After (Automatic Classification):
```bash
# ✨ NEW: Auto-classify and process ALL scenarios
/loxilb:knowledge --batch all

# Discovers ALL 147 CI/CD scenarios
# Auto-classifies: simple (8) + medium (95) + complex (44)
# Generates documentation for EVERY scenario
```

---

## 📊 Discovery Analysis

### What Gets Discovered:

The `--batch all` mode scans `cicd/` directory and finds scenarios with:
- ✅ `config.sh` (required configuration)
- ✅ `validation.sh` (required validation)
- ❌ Excludes: `common/`, `data-store/`, `perf/`, `sync/` (utility directories)

### Auto-Classification Rules:

#### Simple Scenarios (Docker-only, single protocol):
```yaml
Detection:
  - grep "spawn_docker_host" config.sh → Docker detected
  - grep -v "k3s|k8s|k0s" config.sh → No Kubernetes
  - wc -l config.sh < 100 → Simple script (<100 lines)

Examples:
  - tcplb: TCP load balancing (basic)
  - udplb: UDP load balancing
  - sctplb: SCTP load balancing
  - httpproxy: HTTP proxy
  - tcplbhash: Hash-based TCP LB
  - nat64tcp: NAT64 for TCP
  - nat66tcp: NAT66 for TCP
  - nat66udp: NAT66 for UDP

Count: ~8 scenarios
```

#### Medium Scenarios (Kubernetes, CNI, HA):
```yaml
Detection:
  - grep "k3s|k8s|k0s|microk8s" config.sh → Kubernetes detected
  - grep "Calico|Flannel|Cilium|Weave" config.sh → CNI detected
  - grep "keepalived|vrrp" config.sh → HA detected
  - wc -l config.sh 100-300 → Moderate complexity (100-300 lines)

Examples:
  - k3s-flannel-incluster: K3s with Flannel CNI
  - k3s-calico-incluster: K3s with Calico CNI
  - k3s-cilium: K3s with Cilium CNI
  - k0s-weave: K0s with Weave CNI
  - k8s-calico-incluster: K8s with Calico
  - microk8s-incluster: MicroK8s deployment
  - ha1: High availability scenario
  - cluster-intKA: Cluster with internal keepalived
  - k3s-multi-master-service-proxy-calico: Multi-master K3s
  - ... (95 total scenarios)

Count: ~95 scenarios
```

#### Complex Scenarios (IPSec, BGP, Multi-cluster):
```yaml
Detection:
  - grep "ipsec|strongswan" config.sh → IPSec VPN detected
  - grep "bgp|bird|gobgp" config.sh → BGP routing detected
  - grep "srv6|gtp|quic" config.sh → Advanced protocols
  - wc -l config.sh > 300 → High complexity (>300 lines)

Examples:
  - k8s-calico-ipsec-ha: K8s + Calico + IPSec + HA
  - ipsec1, ipsec2, ipsec3: IPSec tunnel scenarios
  - cluster-intKA-vip: Multi-cluster with VIP
  - k8s-calico-ipvs-ha: K8s IPVS mode with HA
  - k3s-multi-master-service-proxy-calico: Complex multi-master
  - ... (44 total scenarios)

Count: ~44 scenarios
```

---

## 🚀 Usage Guide

### 1. Dry Run (Preview What Would Be Generated)

```bash
# See what scenarios would be discovered and classified
/loxilb:knowledge --batch all --dry-run
```

**Expected Output**:
```
==========================================
CI/CD Scenario Discovery Results
==========================================

Found 147 valid CI/CD scenarios:

Simple Scenarios (8):
  ✓ tcplb              → claudedocs/guides/simple/tcplb.md
  ✓ udplb              → claudedocs/guides/simple/udplb.md
  ✓ sctplb             → claudedocs/guides/simple/sctplb.md
  ✓ httpproxy          → claudedocs/guides/simple/httpproxy.md
  ✓ tcplbhash          → claudedocs/guides/simple/tcplbhash.md
  ✓ nat64tcp           → claudedocs/guides/simple/nat64tcp.md
  ✓ nat66tcp           → claudedocs/guides/simple/nat66tcp.md
  ✓ nat66udp           → claudedocs/guides/simple/nat66udp.md

Medium Scenarios (95):
  ✓ k3s-flannel-incluster
  ✓ k3s-calico-incluster
  ✓ k3s-cilium
  ✓ k0s-weave
  ✓ k8s-calico-incluster
  ... (90 more)

Complex Scenarios (44):
  ✓ k8s-calico-ipsec-ha
  ✓ ipsec1
  ✓ ipsec2
  ✓ cluster-intKA-vip
  ... (40 more)

Output Structure:
claudedocs/guides/
├── simple/ (8 guides, ~320KB total)
├── medium/ (95 guides, ~5MB total)
└── complex/ (44 guides, ~4MB total)

Estimated Processing Time:
- Simple: 8 scenarios × 2 hours = 16 hours
- Medium: 95 scenarios × 4 hours = 380 hours
- Complex: 44 scenarios × 8 hours = 352 hours
- Total: ~748 hours sequential

With --parallel 5: ~150 hours (6.25 days)
With --parallel 10: ~75 hours (3 days)

[DRY RUN] No files would be created.
```

### 2. Full Batch Generation (All Scenarios)

```bash
# Generate documentation for ALL scenarios
/loxilb:knowledge --batch all

# With custom parallel processing
/loxilb:knowledge --batch all --parallel 5

# With custom output path
/loxilb:knowledge --batch all --output claudedocs/guides-all/
```

### 3. Resume from Checkpoint

If the process is interrupted, you can resume:

```bash
# The skill automatically saves checkpoints every 20 scenarios
# On restart, it detects existing files and skips them

/loxilb:knowledge --batch all
# Automatically resumes from last checkpoint
# Skips already generated documentation
```

---

## 📈 Progress Tracking

### Real-Time Progress Output:

```
==========================================
Batch Documentation Generation: ALL
==========================================

[Phase 1/3] Processing Simple Scenarios (8 total)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━ 100% 8/8

[COMPLETE] tcplb.md (51KB, 196 headings, 109 code blocks) ✅
[COMPLETE] udplb.md (72KB, 2,508 lines, 148 code blocks) ✅
[COMPLETE] sctplb.md (66KB, 90+ code blocks) ✅
[COMPLETE] httpproxy.md (58KB) ✅
[COMPLETE] tcplbhash.md (48KB) ✅
[COMPLETE] nat64tcp.md (54KB) ✅
[COMPLETE] nat66tcp.md (52KB) ✅
[COMPLETE] nat66udp.md (53KB) ✅

Simple: 8/8 completed (100%) ✅


[Phase 2/3] Processing Medium Scenarios (95 total)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━ 10% 10/95

[COMPLETE] k3s-flannel-incluster.md ✅
[COMPLETE] k3s-calico-incluster.md ✅
[COMPLETE] k3s-cilium.md ✅
[IN PROGRESS] k0s-weave.md (analyzing config.sh...)
[QUEUED] k8s-calico-incluster.md
...

Processed: 10/95 (10%)
Estimated remaining: 6 hours
```

### Checkpoint Files:

```bash
# Checkpoint saved every 20 scenarios
claudedocs/metadata/.batch_checkpoint
{
  "mode": "all",
  "started_at": "2025-12-31T10:00:00Z",
  "last_checkpoint": "2025-12-31T14:30:00Z",
  "completed": {
    "simple": 8,
    "medium": 35,
    "complex": 0
  },
  "failed": ["k3s-sctpmh-2"],
  "remaining": {
    "medium": 60,
    "complex": 44
  }
}
```

---

## 📁 Output Structure

### Directory Organization:

```
claudedocs/guides/
├── simple/
│   ├── tcplb.md               (51KB, Docker TCP LB)
│   ├── udplb.md               (72KB, Docker UDP LB)
│   ├── sctplb.md              (66KB, Docker SCTP LB)
│   ├── httpproxy.md           (58KB, HTTP proxy)
│   ├── tcplbhash.md           (48KB, Hash-based TCP)
│   ├── nat64tcp.md            (54KB, NAT64 TCP)
│   ├── nat66tcp.md            (52KB, NAT66 TCP)
│   └── nat66udp.md            (53KB, NAT66 UDP)
│
├── medium/
│   ├── k3s-flannel-incluster.md
│   ├── k3s-calico-incluster.md
│   ├── k3s-cilium.md
│   ├── k0s-weave.md
│   ├── k8s-calico-incluster.md
│   ├── microk8s-incluster.md
│   ├── ha1.md
│   ├── cluster-intKA.md
│   ├── k3s-multi-master-service-proxy-calico.md
│   ├── ... (86 more files)
│   └── total: 95 files (~5MB)
│
└── complex/
    ├── k8s-calico-ipsec-ha.md
    ├── ipsec1.md
    ├── ipsec2.md
    ├── ipsec3.md
    ├── cluster-intKA-vip.md
    ├── k8s-calico-ipvs-ha.md
    ├── ... (38 more files)
    └── total: 44 files (~4MB)

Total: 147 files, ~9-10MB documentation
```

### Metadata Manifest:

```yaml
# claudedocs/metadata/weknora_index.yaml

batch_generation:
  mode: "all"
  generated_at: "2025-12-31T18:00:00Z"
  total_scenarios: 147

  simple:
    count: 8
    files:
      - name: tcplb.md
        size: 51KB
        protocols: ["TCP"]
        tools: ["Docker", "LoxiLB"]
        github_url: "https://github.com/loxilb-io/loxilb/blob/main/cicd/tcplb/"
      # ... 7 more

  medium:
    count: 95
    files:
      - name: k3s-flannel-incluster.md
        size: 64KB
        protocols: ["TCP", "UDP"]
        tools: ["K3s", "Flannel", "LoxiLB", "kubectl"]
        github_url: "https://github.com/loxilb-io/loxilb/blob/main/cicd/k3s-flannel-incluster/"
      # ... 94 more

  complex:
    count: 44
    files:
      - name: k8s-calico-ipsec-ha.md
        size: 95KB
        protocols: ["TCP", "UDP", "IPSec"]
        tools: ["K8s", "Calico", "StrongSwan", "Keepalived", "LoxiLB"]
        github_url: "https://github.com/loxilb-io/loxilb/blob/main/cicd/k8s-calico-ipsec-ha/"
      # ... 43 more

quality_metrics:
  simple:
    avg_size: 56KB
    avg_sections: 8/8
    avg_code_examples: 25
  medium:
    avg_size: 54KB
    avg_sections: 8/8
    avg_code_examples: 35
  complex:
    avg_size: 91KB
    avg_sections: 8/8
    avg_code_examples: 65
```

---

## 🎓 Next Steps After Full Generation

### 1. Upload to WeKnora (All 147 Files)

```bash
# Use the batch upload script from STEP4
cd /Users/gongseoghwan/go/src/loxilb-enterprise

./scripts/batch_upload_all_guides.sh \
  --kb-id "YOUR_KB_ID" \
  --api-key "YOUR_API_KEY"

# Will upload all 147 files:
# - simple/ (8 files)
# - medium/ (95 files)
# - complex/ (44 files)
```

### 2. WeKnora Processing Time

```yaml
Upload_Time:
  - 147 files × 1 second = ~2.5 minutes

Processing_Time:
  - Embedding generation: 20-30 minutes
  - Chunking: 10-15 minutes
  - Indexing: 5-10 minutes
  - Total: ~40-55 minutes

Expected_Chunks:
  - Simple (8 × 40 chunks): ~320 chunks
  - Medium (95 × 35 chunks): ~3,325 chunks
  - Complex (44 × 65 chunks): ~2,860 chunks
  - Total: ~6,500 chunks
```

### 3. Knowledge Base Capabilities

After upload, your WeKnora can answer:

**Simple Deployment Questions**:
- "How to set up basic TCP load balancing?"
- "What is UDP session persistence?"
- "Configure SCTP multi-homing"

**Kubernetes Deployment**:
- "Deploy loxilb in K3s with Flannel"
- "K3s Calico in-cluster vs external mode"
- "Configure kube-loxilb for multi-master K3s"

**Advanced/Complex Scenarios**:
- "IPSec VPN with loxilb and StrongSwan"
- "BGP routing with BIRD for K8s"
- "Multi-cluster HA setup with Keepalived"
- "K8s IPVS mode configuration"

---

## 🔧 Troubleshooting

### Issue: Discovery Finds Too Few Scenarios

```bash
# Check if scenarios have required files
cd cicd/
for dir in */; do
  [ -f "$dir/config.sh" ] && [ -f "$dir/validation.sh" ] && echo "✅ $dir" || echo "❌ $dir (missing files)"
done

# Should show ~147 ✅ marks
```

### Issue: Some Scenarios Fail Classification

```bash
# Check the classification log
cat claudedocs/metadata/.classification_log

# Example entry:
# k3s-sctpmh-2: FAILED (no config.sh found)
# ipsec-e2e: SIMPLE (Docker-only, <100 lines)
```

### Issue: Generation Takes Too Long

```bash
# Increase parallelization
/loxilb:knowledge --batch all --parallel 10

# Or process by complexity level
/loxilb:knowledge --batch simple   # Quick (2 hours)
/loxilb:knowledge --batch medium   # Moderate (40-60 hours)
/loxilb:knowledge --batch complex  # Slow (60-80 hours)
```

---

## 📊 Comparison: Before vs After

### Before (Manual Selection):
- **Scenarios Documented**: 76 (simple + medium + some production)
- **Coverage**: ~50% of CI/CD scenarios
- **Missed**: ~70 scenarios (undocumented)

### After (`--batch all`):
- **Scenarios Documented**: 147 (ALL valid scenarios)
- **Coverage**: 100% of CI/CD scenarios
- **Missed**: 0 scenarios

---

## ✅ Success Criteria

**Full batch generation successful when**:
- ✅ All 147 scenarios discovered
- ✅ All scenarios auto-classified correctly
- ✅ All documentation files generated (147 total)
- ✅ All files meet quality standards (>30KB, 8 sections, >20 examples)
- ✅ weknora_index.yaml generated with all references
- ✅ No critical failures (allow <5% failure rate)

**Ready for WeKnora upload when**:
- ✅ All 147 markdown files in guides/{simple,medium,complex}/
- ✅ All files have proper YAML frontmatter metadata
- ✅ Metadata manifest complete and accurate

---

**Recommendation**: Start with `/loxilb:knowledge --batch all --dry-run` to preview the full scope before committing to the full generation.

