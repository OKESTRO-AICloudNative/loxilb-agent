# Quick Start: Upload CLI Documentation to WeKnora

**Upload your 13 CLI reference documents in 3 simple steps!**

---

## 📚 What You Have

**CLI Documentation Collection**: 13 structured files in `claudedocs/guides/documentations/CLI_DOCS/`

```
✅ 00_CLI_REFERENCE_INDEX.md      - Main navigation hub
✅ 01_GETTING_STARTED.md          - Installation and basics
✅ 02_LOADBALANCER_COMMANDS.md    - Load balancer reference
✅ 03_SECURITY_COMMANDS.md        - Security & firewall
✅ 04_NETWORK_COMMANDS.md         - Network configuration
✅ 05_SSL_TLS_COMMANDS.md         - SSL/TLS commands
✅ 06_TRACING_COMMANDS.md         - Tracing & debugging
✅ 07_HA_COMMANDS.md              - High availability
✅ 08_ADVANCED_COMMANDS.md        - Advanced features
✅ 09_SYSTEM_COMMANDS.md          - System management
✅ 10_CONFIG_MANAGEMENT.md        - Configuration
✅ 11_AUTH_COMMANDS.md            - Authentication
✅ 12_TROUBLESHOOTING.md          - Troubleshooting guide
└── README.md                     - Collection overview
```

**Upload Script Ready**: `scripts/upload_docs_collection_to_weknora.sh`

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

### Step 2: Test Upload (Dry Run) (30 seconds)

```bash
cd /Users/gongseoghwan/go/src/loxilb-enterprise

# Dry run - see what would be uploaded
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "YOUR_KB_ID_HERE" \
  --api-key "YOUR_API_KEY_HERE" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS \
  --dry-run
```

**Expected Dry Run Output**:
```
========================================
Documentation Collection Upload
========================================

Knowledge Base ID: 6058f1aa-...
WeKnora URL: http://localhost:80
Documentation Directory: claudedocs/guides/documentations/CLI_DOCS
Category: cli-reference
Auto-detected category: cli-reference

[STEP] Scanning for documentation files...
[INFO] Found 14 documentation files

[STEP] Uploading documentation...

[1/14] [INFO] Would upload: 00_CLI_REFERENCE_INDEX.md
[DETAIL]   Title: LoxiLB Enterprise CLI Command Reference
[DETAIL]   Description: Version: 0.9.8.3-beta, Last Updated: 2025-12-31...
[DETAIL]   Metadata: {"category":"cli-reference","doc_type":"index",...}

[2/14] [INFO] Would upload: 01_GETTING_STARTED.md
[DETAIL]   Title: Getting Started with loxicmd-enterprise
[DETAIL]   Description: Installation, setup, and basic usage...
...
```

### Step 3: Upload All CLI Docs (30 seconds)

```bash
# Actual upload
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "YOUR_KB_ID_HERE" \
  --api-key "YOUR_API_KEY_HERE" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS

# Watch the progress (14 files with 1-second rate limit)
```

**Expected Output**:
```
========================================
Documentation Collection Upload
========================================

[STEP] Scanning for documentation files...
[INFO] Found 14 documentation files

[STEP] Uploading documentation...

[1/14] [SUCCESS] ✅ 00_CLI_REFERENCE_INDEX.md
[2/14] [SUCCESS] ✅ 01_GETTING_STARTED.md
[3/14] [SUCCESS] ✅ 02_LOADBALANCER_COMMANDS.md
[4/14] [SUCCESS] ✅ 03_SECURITY_COMMANDS.md
[5/14] [SUCCESS] ✅ 04_NETWORK_COMMANDS.md
[6/14] [SUCCESS] ✅ 05_SSL_TLS_COMMANDS.md
[7/14] [SUCCESS] ✅ 06_TRACING_COMMANDS.md
[8/14] [SUCCESS] ✅ 07_HA_COMMANDS.md
[9/14] [SUCCESS] ✅ 08_ADVANCED_COMMANDS.md
[10/14] [SUCCESS] ✅ 09_SYSTEM_COMMANDS.md
[11/14] [SUCCESS] ✅ 10_CONFIG_MANAGEMENT.md
[12/14] [SUCCESS] ✅ 11_AUTH_COMMANDS.md
[13/14] [SUCCESS] ✅ 12_TROUBLESHOOTING.md
[14/14] [SUCCESS] ✅ README.md

========================================
Upload Summary
========================================
Total files found: 14
Successfully uploaded: 14
🎉 All documentation uploaded successfully!

Next steps:
1. Wait 10-15 minutes for WeKnora to process and index documents
2. Monitor processing: curl -H 'X-API-Key: ...' '...' | jq
3. Test queries in WeKnora chat interface: http://localhost:80
```

---

## 🔍 How Metadata is Extracted

The script automatically extracts metadata from your CLI docs:

| File | Category | Doc Type | Subcategory | Sequence |
|------|----------|----------|-------------|----------|
| 00_CLI_REFERENCE_INDEX.md | cli-reference | index | reference-index | 0 |
| 01_GETTING_STARTED.md | cli-reference | getting-started | installation | 1 |
| 02_LOADBALANCER_COMMANDS.md | cli-reference | command-reference | load-balancing | 2 |
| 03_SECURITY_COMMANDS.md | cli-reference | command-reference | security | 3 |
| 04_NETWORK_COMMANDS.md | cli-reference | command-reference | networking | 4 |
| 05_SSL_TLS_COMMANDS.md | cli-reference | command-reference | ssl-tls | 5 |
| 06_TRACING_COMMANDS.md | cli-reference | command-reference | debugging | 6 |
| 07_HA_COMMANDS.md | cli-reference | command-reference | high-availability | 7 |
| 08_ADVANCED_COMMANDS.md | cli-reference | command-reference | advanced | 8 |
| 09_SYSTEM_COMMANDS.md | cli-reference | command-reference | system | 9 |
| 10_CONFIG_MANAGEMENT.md | cli-reference | command-reference | configuration | 10 |
| 11_AUTH_COMMANDS.md | cli-reference | command-reference | authentication | 11 |
| 12_TROUBLESHOOTING.md | cli-reference | troubleshooting | troubleshooting | 12 |
| README.md | cli-reference | overview | overview | - |

**Metadata Fields Explained**:
- **category**: Auto-detected from directory name (CLI_DOCS → cli-reference)
- **doc_type**: Determined from filename patterns (INDEX, GETTING_STARTED, etc.)
- **subcategory**: Specific topic area (load-balancing, security, etc.)
- **sequence**: Extracted from filename prefix (01_, 02_, etc.)
- **github_url**: Auto-constructed from file path

---

## 🧪 Verify Upload Success

### Check Document Count (30 seconds)

```bash
# Set your credentials
KB_ID="YOUR_KNOWLEDGE_BASE_ID"
API_KEY="YOUR_API_KEY"

# Check uploaded documents
curl -s -X GET \
  "http://localhost:80/api/v1/knowledge-bases/$KB_ID/knowledge?page=1&page_size=20" \
  -H "X-API-Key: $API_KEY" \
  | jq '.data | length'

# Should return: 14
```

### Monitor Processing Status (10-15 minutes)

```bash
# Watch processing progress
watch -n 10 'curl -s -X GET \
  "http://localhost:80/api/v1/knowledge-bases/$KB_ID/knowledge?page=1&page_size=20" \
  -H "X-API-Key: $API_KEY" \
  | jq ".data[] | {title, status: .parse_status, chunks: .chunk_count}"'

# When all show parse_status: "completed", processing is done!
```

### Test in Chat Interface (2 minutes)

1. **Open WeKnora**: http://localhost:80
2. **Select Knowledge Base**: `@your_kb_name`
3. **Test Queries**:

```
Query 1: "How do I create a load balancer?"
Expected: Detailed answer from 02_LOADBALANCER_COMMANDS.md

Query 2: "What are the firewall commands?"
Expected: Information from 03_SECURITY_COMMANDS.md

Query 3: "How to install loxicmd?"
Expected: Installation steps from 01_GETTING_STARTED.md

Query 4: "Configure SSL termination"
Expected: SSL/TLS configuration from 05_SSL_TLS_COMMANDS.md

Query 5: "Troubleshoot connection issues"
Expected: Troubleshooting guide from 12_TROUBLESHOOTING.md
```

---

## 📊 What Happens During Upload

### Timeline

| Phase | Duration | Details |
|-------|----------|---------|
| Upload | 30 sec | 14 files × 1 sec rate limit |
| Processing | 10-15 min | Embedding generation |
| Indexing | 2-3 min | Vector index creation |
| **Total** | **15-20 min** | Full CLI docs searchable |

### Processing Steps

1. **Upload**: Script uploads each .md file with metadata via API
2. **Parsing**: WeKnora extracts text and structure
3. **Chunking**: Documents split into searchable chunks
4. **Embedding**: Vector embeddings generated for semantic search
5. **Indexing**: Chunks indexed in vector database
6. **Ready**: CLI docs fully searchable via chat

---

## 🎯 Advanced Options

### Custom Category

```bash
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS \
  --category "loxilb-cli-v0.9.8"
```

### Adjust Rate Limit

```bash
# Faster upload (if WeKnora allows)
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS \
  --rate-limit 0.5
```

### Different WeKnora Instance

```bash
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS \
  --base-url "http://production-weknora:8080"
```

---

## 🔧 Common Issues & Fixes

### Issue: "Invalid API Key"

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
# The script will show which files failed
# Check the error message for details
# Common causes:
# - Rate limit exceeded (increase --rate-limit)
# - File too large (split into smaller docs)
# - Invalid characters in content (check file encoding)
```

### Issue: Can't Find Documents in Search

```bash
# 1. Verify documents are uploaded
curl -s "http://localhost:80/api/v1/knowledge-bases/$KB_ID/knowledge?page=1&page_size=20" \
  -H "X-API-Key: $API_KEY" | jq '.data[] | .title'

# 2. Check processing status
curl -s "http://localhost:80/api/v1/knowledge-bases/$KB_ID/knowledge?page=1&page_size=20" \
  -H "X-API-Key: $API_KEY" | jq '.data[] | {title, status: .parse_status}'

# 3. Wait for processing to complete (all should show "completed")
```

---

## 🚀 Upload Other Documentation Collections

### Upload API Documentation

```bash
# If you have API docs in a similar structure
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --docs-dir claudedocs/guides/documentations/API_DOCS \
  --category "api-reference"
```

### Upload CICD Test Documentation

```bash
# For CI/CD test docs (different script with auto-detection)
./scripts/upload_cicd_docs_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --cicd-dir cicd
```

### Convert Raw Documents First

```bash
# If you have PDF or DOCX files to convert first
python3 scripts/convert_raw_docs.py \
  raw_docs/ \
  -o converted_docs/ \
  --extract-metadata

# Then upload
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --docs-dir converted_docs/
```

---

## 📚 Your Knowledge Base After Upload

```
loxilb_documentation (Knowledge Base)
│
├── CLI Reference (14 docs)
│   ├── Index & Navigation
│   │   └── 00_CLI_REFERENCE_INDEX.md
│   │
│   ├── Getting Started
│   │   └── 01_GETTING_STARTED.md
│   │
│   ├── Command References (10 docs)
│   │   ├── 02_LOADBALANCER_COMMANDS.md
│   │   ├── 03_SECURITY_COMMANDS.md
│   │   ├── 04_NETWORK_COMMANDS.md
│   │   ├── 05_SSL_TLS_COMMANDS.md
│   │   ├── 06_TRACING_COMMANDS.md
│   │   ├── 07_HA_COMMANDS.md
│   │   ├── 08_ADVANCED_COMMANDS.md
│   │   ├── 09_SYSTEM_COMMANDS.md
│   │   ├── 10_CONFIG_MANAGEMENT.md
│   │   └── 11_AUTH_COMMANDS.md
│   │
│   ├── Troubleshooting
│   │   └── 12_TROUBLESHOOTING.md
│   │
│   └── Overview
│       └── README.md
```

---

## ✅ Success Criteria

Your upload is successful when:

✅ **Upload Complete**
- All 14 files uploaded without errors
- Success count: 14, Failed: 0

✅ **Processing Complete**
- All documents show `parse_status: "completed"`
- All documents have `chunk_count > 0`

✅ **Retrieval Working**
- Chat queries return relevant CLI documentation
- Answers include command syntax and examples
- Source attribution shows correct document titles

✅ **Search Performance**
- Query response time < 500ms
- Answer generation < 3 seconds
- Relevant results for command queries

---

## 🎉 Ready to Upload?

### Quick Command Reference

```bash
# 1. Set credentials (from WeKnora UI)
export KB_ID="YOUR_KNOWLEDGE_BASE_ID"
export API_KEY="YOUR_API_KEY"

# 2. Navigate to project root
cd /Users/gongseoghwan/go/src/loxilb-enterprise

# 3. Dry run (optional but recommended)
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS \
  --dry-run

# 4. Actual upload
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS

# 5. Monitor processing (wait until all complete)
watch -n 10 'curl -s "http://localhost:80/api/v1/knowledge-bases/$KB_ID/knowledge?page=1&page_size=20" -H "X-API-Key: $API_KEY" | jq ".data[] | {title: .title[0:50], status: .parse_status}"'

# 6. Test in chat
# Open: http://localhost:80
# Query: "How do I create a load balancer with SSL termination?"
```

---

**Total Time**: ~20 minutes from upload to fully working CLI documentation search

**Next Step**: Get your credentials and execute the upload! 🚀
