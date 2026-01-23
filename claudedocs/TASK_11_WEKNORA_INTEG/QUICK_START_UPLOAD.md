# Quick Start: Upload Your 76 CI/CD Guides to WeKnora

**Ready to execute in 3 simple steps!**

---

## ✅ What You Have

- **76 documentation files** created and organized:
  - `claudedocs/guides/simple/` - 5 files (basic TCP, UDP, SCTP)
  - `claudedocs/guides/medium/` - 33 files (K8s scenarios)
  - `claudedocs/guides/production/` - 38 files (getting-started guides)

- **Batch upload script** ready: `scripts/batch_upload_all_guides.sh`

- **WeKnora** configured and running with English prompts

---

## 🚀 3-Step Upload Process

### Step 1: Get Your Credentials (2 minutes)

```bash
# 1. Get your API key from WeKnora UI
# Open: http://localhost:80
# Navigate: Settings (⚙️) → User Settings → API Key
# Copy the key (starts with "sk-")

# 2. Get your Knowledge Base ID
curl -s -X GET 'http://localhost:80/api/v1/knowledge-bases' \
  -H 'X-API-Key: YOUR_API_KEY' | jq '.data[] | {id, name}'

# Copy the "id" value from output
# Example: "6058f1aa-123b-469e-9710-550b0782a015"
```

### Step 2: Test Upload (Dry Run) (1 minute)

```bash
cd /Users/gongseoghwan/go/src/loxilb-enterprise

# Dry run - see what would be uploaded
./scripts/batch_upload_all_guides.sh \
  --kb-id "YOUR_KB_ID_HERE" \
  --api-key "YOUR_API_KEY_HERE" \
  --dry-run

# This shows you exactly what will be uploaded without actually uploading
```

### Step 3: Upload All Guides (5 minutes)

```bash
# Actual upload
./scripts/batch_upload_all_guides.sh \
  --kb-id "YOUR_KB_ID_HERE" \
  --api-key "YOUR_API_KEY_HERE"

# Watch the progress:
# - Simple guides upload first (5 files)
# - Medium guides next (33 files)
# - Production guides last (38 files)
# - Total: 76 files with 1-second rate limit
```

**Expected Output**:
```
========================================
LoxiLB Documentation Upload to WeKnora
========================================

[STEP] Processing simple guides...
[SUCCESS] ✅ Uploaded tcplb_guide.md
[SUCCESS] ✅ Uploaded udplb_guide.md
...

[STEP] Processing medium guides...
[SUCCESS] ✅ Uploaded k3s-calico-incluster.md
...

========================================
Upload Summary
========================================
Total files found: 76
Successfully uploaded: 76
Failed uploads: 0
🎉 All files uploaded successfully!
```

---

## 🧪 Verify Upload Success

### Quick Verification (1 minute)

```bash
# Check document count
curl -s -X GET \
  "http://localhost:80/api/v1/knowledge-bases/YOUR_KB_ID/knowledge?page=1&page_size=100" \
  -H "X-API-Key: YOUR_API_KEY" \
  | jq '.data | length'

# Should return: 76
```

### Test Chat Interface (2 minutes)

1. **Open WeKnora Chat**: http://localhost:80
2. **Select Knowledge Base**: `@loxilb_production_docs`
3. **Test Query**: "How do I deploy loxilb in K3s?"

**Expected Answer**:
```markdown
To deploy loxilb in K3s, follow these steps:

1. Install K3s cluster...
2. Deploy loxilb as DaemonSet...
3. Configure kube-loxilb...

[Answer synthesized from k3s-calico-incluster.md and related docs]
```

---

## 📊 What Happens During Upload

### Upload Process:

1. **File Discovery**: Script finds all .md files in guides directories
2. **Metadata Extraction**: Analyzes filenames to determine:
   - Complexity (simple/medium/complex/production)
   - Protocols (TCP/UDP/SCTP/HTTP)
   - K8s distribution (K3s/K8s/K0s/MicroK8s)
   - Deployment mode (in-cluster/external/standalone)
3. **Upload to WeKnora**: Each file uploaded with metadata via API
4. **Processing**: WeKnora generates embeddings and chunks
5. **Indexing**: Documents indexed for semantic search

### Timeline:

| Phase | Duration | Details |
|-------|----------|---------|
| Upload | 2-3 min | 76 files × 1 sec rate limit |
| Processing | 10-15 min | Embedding generation |
| Indexing | 2-3 min | Vector index creation |
| **Total** | **15-20 min** | Full knowledge base ready |

---

## 🎯 After Upload is Complete

### Wait for Processing (10-15 minutes)

All documents need to be processed by WeKnora:

```bash
# Monitor processing status
watch -n 5 'curl -s -X GET \
  "http://localhost:80/api/v1/knowledge-bases/YOUR_KB_ID/knowledge?page=1&page_size=100" \
  -H "X-API-Key: YOUR_API_KEY" \
  | jq ".data[] | select(.parse_status != \"completed\") | {title, parse_status}"'

# When output is empty, all documents are processed!
```

### Test Different Query Types

**Simple Protocol Questions**:
```
"How to configure TCP load balancing?"
"What is UDP session persistence?"
"Configure SCTP multi-homing"
```

**Kubernetes Deployment**:
```
"Deploy loxilb in K3s with Calico"
"K8s in-cluster vs external mode"
"Configure kube-loxilb for service proxy"
```

**Advanced Scenarios**:
```
"High availability setup with BGP"
"Multi-AZ deployment on AWS"
"Troubleshoot service not getting external IP"
```

---

## 🔧 Common Issues & Quick Fixes

### Issue: Upload Script Not Found

```bash
# Make sure you're in the right directory
cd /Users/gongseoghwan/go/src/loxilb-enterprise

# Make script executable
chmod +x scripts/batch_upload_all_guides.sh
```

### Issue: "Invalid API Key" Error

```bash
# Regenerate API key in WeKnora UI
# Settings → User Settings → API Key → Regenerate
# Copy new key and retry
```

### Issue: Documents Stuck at "Processing"

```bash
# Check WeKnora logs
docker logs weknora-app-1

# Restart WeKnora if needed
cd 3rdparty/WeKnora
docker-compose down
./scripts/local-dev.sh --all --run
```

### Issue: Some Files Failed to Upload

```bash
# Re-run the upload script
# It will skip already uploaded files and retry failed ones
./scripts/batch_upload_all_guides.sh \
  --kb-id "YOUR_KB_ID" \
  --api-key "YOUR_API_KEY"
```

---

## 📚 Your Knowledge Base Structure

After successful upload, you'll have:

```
loxilb_production_docs (Knowledge Base)
│
├── Simple Guides (5)
│   ├── TCP Load Balancing
│   ├── UDP Load Balancing
│   ├── SCTP Multi-homing
│   ├── HTTP Proxy
│   └── Hash-based Load Balancing
│
├── Medium Guides (33)
│   ├── K3s Deployments (8)
│   ├── K8s Deployments (6)
│   ├── K0s & MicroK8s (2)
│   ├── HA & Clustering (5)
│   ├── NAT Scenarios (4)
│   └── Advanced TCP/UDP (8)
│
└── Production Guides (38)
    ├── Getting Started
    │   ├── In-Cluster (10)
    │   ├── External-Cluster (8)
    │   ├── Service Proxy (6)
    │   └── Standalone (4)
    ├── Advanced Scenarios (7)
    └── Knowledge Base (3)
```

---

## 🎉 Success Criteria

Your upload is successful when:

✅ **Upload Complete**
- All 76 files uploaded without errors
- Upload summary shows "0 failed uploads"

✅ **Processing Complete**
- All documents show `parse_status: "completed"`
- All documents have `chunk_count > 0`

✅ **Retrieval Working**
- Chat queries return relevant documents
- Answers synthesize information correctly
- Source attribution working

✅ **Performance Acceptable**
- Search latency < 500ms
- Answer generation < 3 seconds
- UI responsive and smooth

---

## 🚀 Ready to Upload?

### Execute These Commands:

```bash
# 1. Get your credentials (copy from WeKnora UI)
KB_ID="YOUR_KNOWLEDGE_BASE_ID"
API_KEY="YOUR_API_KEY"

# 2. Navigate to project root
cd /Users/gongseoghwan/go/src/loxilb-enterprise

# 3. Dry run (optional but recommended)
./scripts/batch_upload_all_guides.sh --kb-id "$KB_ID" --api-key "$API_KEY" --dry-run

# 4. Actual upload
./scripts/batch_upload_all_guides.sh --kb-id "$KB_ID" --api-key "$API_KEY"

# 5. Monitor processing
watch -n 10 'curl -s "http://localhost:80/api/v1/knowledge-bases/$KB_ID/knowledge?page=1&page_size=5" -H "X-API-Key: $API_KEY" | jq ".data[] | {title, status: .parse_status, chunks: .chunk_count}"'

# 6. Test in chat (after processing complete)
# Open: http://localhost:80
# Query: "How do I deploy loxilb in K3s?"
```

---

**Total Time**: ~20 minutes from start to fully working knowledge base

**Next Step**: Execute the upload and monitor processing!

