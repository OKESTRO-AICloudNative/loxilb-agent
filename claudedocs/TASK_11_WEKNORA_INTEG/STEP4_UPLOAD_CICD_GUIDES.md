# Step 4: Upload CI/CD Guides to WeKnora Knowledge Base

**Date**: 2025-12-31
**Status**: Ready to Execute
**Files to Upload**: 76 documentation files

---

## 📊 Documentation Inventory

### Created Documentation Structure:

```
claudedocs/guides/
├── simple/          (5 files)
│   ├── tcplb_guide.md
│   ├── udplb_guide.md
│   ├── sctplb_guide.md
│   ├── httpproxy_guide.md
│   └── tcplbhash_guide.md
│
├── medium/          (33 files)
│   ├── k3s-calico-incluster.md
│   ├── k3s-cilium.md
│   ├── k8s-calico-incluster.md
│   ├── microk8s-incluster.md
│   ├── k0s-weave.md
│   ├── nat64tcp.md
│   ├── nat66tcp.md
│   ├── nat66udp.md
│   ├── tcplb*.md (various TCP scenarios)
│   ├── udplb-persist.md
│   ├── cluster-*.md (HA scenarios)
│   └── ... (28 more)
│
├── complex/         (TBD)
│   └── (Advanced multi-cluster scenarios)
│
└── production/      (38+ files)
    ├── getting-started/
    │   ├── in-cluster/
    │   ├── external-cluster/
    │   ├── service-proxy/
    │   └── standalone/
    ├── advanced/
    │   └── (HA, multi-AZ, BGP scenarios)
    └── knowledge-base/
        └── (Architecture, troubleshooting)
```

**Total**: 76 markdown files with metadata ready for upload

---

## 🎯 Upload Strategy

### Knowledge Base Organization

WeKnora will organize documents by:

1. **Complexity Level** (from directory structure):
   - Simple → Entry-level, 5-10 min setup
   - Medium → Kubernetes integration, 15-30 min
   - Complex → Multi-cluster, HA, production scenarios
   - Production → Official getting-started guides

2. **Deployment Mode** (detected from filename):
   - in-cluster
   - external-cluster
   - service-proxy
   - standalone
   - flexible

3. **K8s Distribution** (detected from filename):
   - K3s, K8s, K0s, MicroK8s, AWS EKS, Docker

4. **Protocols** (detected from filename):
   - TCP, UDP, SCTP, HTTP, NAT64, NAT66, Multi-Protocol

### Metadata Structure

Each uploaded file will have metadata like:

```json
{
  "category": "medium",
  "complexity": "medium",
  "deployment_mode": "in-cluster",
  "github_url": "https://github.com/loxilb-io/loxilb/blob/main/cicd/k3s-calico-incluster/k3s-calico-incluster.md",
  "k8s_distribution": "K3s",
  "protocols": "TCP",
  "kb_type": "User/Operator KB (Document)",
  "retrieval_threshold": "0.7",
  "chunk_size": "800",
  "tags": "loxilb, medium, TCP, K3s",
  "search_keywords": "loxilb medium TCP in-cluster"
}
```

---

## 🚀 Upload Instructions

### Prerequisites

1. **WeKnora Running**:
   ```bash
   cd /Users/gongseoghwan/go/src/loxilb-enterprise/3rdparty/WeKnora
   ./scripts/local-dev.sh --all --run

   # Wait for services to be ready (~2-3 minutes)
   # UI: http://localhost:80
   # API: http://localhost:80/api/v1
   ```

2. **Get Your API Key**:
   - Open WeKnora UI: http://localhost:80
   - Go to Settings → User Settings → API Key
   - Copy the API key (starts with `sk-`)

3. **Get Knowledge Base ID**:
   ```bash
   # List all knowledge bases
   curl -s -X GET 'http://localhost:80/api/v1/knowledge-bases' \
     -H 'X-API-Key: YOUR_API_KEY' | jq '.data[] | {id, name}'

   # Expected output:
   # {
   #   "id": "6058f1aa-123b-469e-9710-550b0782a015",
   #   "name": "loxilb_production_docs"
   # }

   # Copy the "id" value
   ```

### Upload All Guides (Recommended)

```bash
cd /Users/gongseoghwan/go/src/loxilb-enterprise

# Dry run first (see what would be uploaded)
./scripts/batch_upload_all_guides.sh \
  --kb-id "6058f1aa-123b-469e-9710-550b0782a015" \
  --api-key "sk-YOUR_API_KEY_HERE" \
  --dry-run

# Actual upload (all 76 files)
./scripts/batch_upload_all_guides.sh \
  --kb-id "6058f1aa-123b-469e-9710-550b0782a015" \
  --api-key "sk-YOUR_API_KEY_HERE"

# Expected output:
# ========================================
# LoxiLB Documentation Upload to WeKnora
# ========================================
# Knowledge Base ID: 6058f1aa-123b-469e-9710-550b0782a015
# WeKnora URL: http://localhost:80
# Guides Root: claudedocs/guides
#
# [STEP] Processing simple guides...
#
# [STEP] Uploading: tcplb_guide.md
# [INFO]   Category: simple
# [INFO]   Protocols: TCP
# [INFO]   Deployment: flexible
# [INFO]   K8s: Docker
# [SUCCESS]   ✅ Uploaded successfully (ID: doc-123...)
# ...
# [STEP] Processing medium guides...
# ...
# ========================================
# Upload Summary
# ========================================
# Total files found: 76
# Successfully uploaded: 76
# Failed uploads: 0
# 🎉 All files uploaded successfully!
```

**Upload Time**: ~2-3 minutes (1 second rate limit between uploads)

---

## 🔍 Verification Steps

### 1. Check Upload Status via API

```bash
KB_ID="6058f1aa-123b-469e-9710-550b0782a015"
API_KEY="sk-YOUR_API_KEY_HERE"

# List all uploaded documents
curl -s -X GET \
  "http://localhost:80/api/v1/knowledge-bases/${KB_ID}/knowledge?page=1&page_size=100" \
  -H "X-API-Key: ${API_KEY}" \
  | jq '.data[] | {title, parse_status, chunk_count}'

# Expected output:
# {
#   "title": "tcplb_guide.md",
#   "parse_status": "completed",
#   "chunk_count": 15
# }
# {
#   "title": "k3s-calico-incluster.md",
#   "parse_status": "completed",
#   "chunk_count": 42
# }
# ... (74 more documents)
```

### 2. Check via Web UI

1. **Open WeKnora**: http://localhost:80
2. **Navigate to Knowledge Base**: Click "loxilb_production_docs"
3. **View Documents Tab**: Should see 76 documents
4. **Check Status**: All should show "✅ Completed" status
5. **Verify Chunk Count**: Each document should have chunks (10-50 depending on size)

### 3. Test Retrieval with Sample Queries

Open chat interface and test:

**Query 1: Simple Protocol Question**
```
User: "How do I set up basic TCP load balancing?"

Expected:
- Retrieves: tcplb_guide.md (simple)
- Shows: Docker-based TCP LB setup
- Provides: Step-by-step configuration
```

**Query 2: Kubernetes Deployment**
```
User: "How to deploy loxilb in K3s with Calico?"

Expected:
- Retrieves: k3s-calico-incluster.md (medium)
- Shows: K3s + Calico in-cluster deployment
- Provides: DaemonSet configuration
```

**Query 3: Advanced Scenario**
```
User: "How to configure high availability with BGP?"

Expected:
- Retrieves: ha1_guide.md, cluster-*.md (medium/complex)
- Shows: HA architecture with BGP
- Provides: Multi-master setup
```

**Query 4: Protocol-Specific**
```
User: "What is SCTP multi-homing in loxilb?"

Expected:
- Retrieves: sctplb_guide.md (simple)
- Shows: SCTP fundamentals
- Provides: Multi-homing configuration
```

---

## 📈 Expected Knowledge Base Metrics

After successful upload:

| Metric | Expected Value |
|--------|----------------|
| **Total Documents** | 76 |
| **Simple Guides** | 5 |
| **Medium Guides** | 33 |
| **Complex Guides** | 0 (TBD) |
| **Production Guides** | 38 |
| **Total Chunks** | ~2,000-3,000 |
| **Average Chunks/Doc** | 25-40 |
| **Embedding Vectors** | ~3,000 |
| **Storage Size** | ~15-20 MB |
| **Processing Time** | 10-15 minutes |

---

## 🛠️ Troubleshooting

### Issue 1: Upload Fails with Authentication Error

**Symptoms**:
```json
{
  "success": false,
  "message": "Invalid API key"
}
```

**Fix**:
```bash
# Regenerate API key in WeKnora UI
# Settings → User Settings → API Key → Regenerate
# Copy new key and retry upload
```

### Issue 2: Documents Stuck at "Processing"

**Symptoms**: Documents show "processing" status for >5 minutes

**Check**:
```bash
# Check WeKnora backend logs
docker logs weknora-app-1

# Check for errors in summary generation
kubectl logs -n kube-system deployment/kube-loxilb
```

**Fix**:
```bash
# Restart WeKnora services
cd /Users/gongseoghwan/go/src/loxilb-enterprise/3rdparty/WeKnora
docker-compose down
./scripts/local-dev.sh --all --run
```

### Issue 3: Missing Chunks for Some Documents

**Symptoms**: `chunk_count: 0` for some documents

**Possible Causes**:
- Document too short (<100 characters)
- Invalid markdown format
- Embedding model failure

**Fix**:
```bash
# Re-upload specific document
KB_ID="6058f1aa-123b-469e-9710-550b0782a015"
API_KEY="sk-YOUR_API_KEY"
FILE="claudedocs/guides/medium/k3s-calico-incluster.md"

# Delete and re-upload
curl -X DELETE \
  "http://localhost:80/api/v1/knowledge-bases/${KB_ID}/knowledge/${DOC_ID}" \
  -H "X-API-Key: ${API_KEY}"

# Upload again
./scripts/batch_upload_all_guides.sh --kb-id "$KB_ID" --api-key "$API_KEY"
```

### Issue 4: Search Not Returning Expected Results

**Symptoms**: Queries don't retrieve relevant documents

**Check Retrieval Settings**:
1. Open WeKnora → Settings → Conversation Strategy
2. Navigate to "Retrieval Thresholds"
3. Verify settings:
   - Vector threshold: `0.5`
   - Rerank threshold: `0.5`
   - Embedding Top K: `10`
   - Rerank Top K: `5`

**Adjust if Needed**:
- **Too few results**: Lower vector threshold to `0.4`
- **Too many irrelevant results**: Raise vector threshold to `0.6`
- **Missing specific docs**: Increase Embedding Top K to `15`

---

## 🎓 Next Steps After Upload

### 1. Create Search Keywords Index

Generate search-optimized index:

```bash
# Extract all keywords from metadata
curl -s -X GET \
  "http://localhost:80/api/v1/knowledge-bases/${KB_ID}/knowledge?page=1&page_size=100" \
  -H "X-API-Key: ${API_KEY}" \
  | jq -r '.data[].metadata.search_keywords' \
  | sort | uniq > keywords_index.txt

# Use for query suggestions in UI
```

### 2. Test Advanced Retrieval

Test multi-document synthesis:

```
Query: "Compare in-cluster vs external-cluster deployment modes for K3s"

Expected:
- Retrieves: k3s-calico-incluster.md + k3s-*-external.md
- Synthesizes: Comparison table
- Provides: When to use each mode
```

### 3. Monitor Performance Metrics

```bash
# Check retrieval latency
time curl -s -X POST \
  "http://localhost:80/api/v1/chat/completions" \
  -H "X-API-Key: ${API_KEY}" \
  -H "Content-Type: application/json" \
  -d '{
    "knowledge_base_ids": ["'"$KB_ID"'"],
    "messages": [{"role": "user", "content": "How to deploy loxilb?"}]
  }' | jq '.usage'

# Expected:
# {
#   "retrieval_time_ms": 150-300,
#   "generation_time_ms": 1000-2000,
#   "total_time_ms": 1500-2500
# }
```

### 4. Create User Guides

Document for team members:

```markdown
# Quick Start: Using LoxiLB Knowledge Base

## Simple Queries:
- "How to deploy loxilb in K3s?"
- "What is TCP load balancing?"
- "Configure SCTP multi-homing"

## Advanced Queries:
- "Compare K3s vs K8s deployment"
- "High availability setup with BGP"
- "Troubleshoot service not getting external IP"

## Best Practices:
- Be specific with K8s distribution (K3s, K8s, etc.)
- Mention deployment mode (in-cluster, external)
- Include complexity level if known
```

---

## 📝 Upload Checklist

Before uploading:

- [ ] WeKnora services running and healthy
- [ ] API key copied from WeKnora UI
- [ ] Knowledge base ID confirmed
- [ ] Documentation files organized in complexity folders
- [ ] Upload script executable (`chmod +x`)
- [ ] Dry run completed successfully

During upload:

- [ ] Monitor upload progress in terminal
- [ ] Check for any failed uploads
- [ ] Verify rate limiting (1 second between uploads)
- [ ] Watch WeKnora backend logs for errors

After upload:

- [ ] Verify document count (76 total)
- [ ] Check all documents have "completed" status
- [ ] Verify chunk counts (>0 for all docs)
- [ ] Test sample queries in chat interface
- [ ] Verify retrieval accuracy
- [ ] Document any issues for troubleshooting

---

## 🎯 Success Criteria

✅ **Upload Complete When**:
- All 76 files uploaded without errors
- All documents show "completed" parse_status
- All documents have chunk_count > 0
- Sample queries retrieve correct documents
- Answer quality meets expectations
- GitHub source links working (when backend modified)

✅ **Knowledge Base Ready When**:
- Search latency <500ms
- Retrieval accuracy >85%
- Answer quality: relevant and accurate
- User can find any deployment scenario
- Chat interface responds smoothly

---

**Status**: Ready to execute upload
**Estimated Time**: 5-10 minutes for upload + 10-15 minutes for processing
**Next Action**: Run batch upload script with your KB ID and API key

