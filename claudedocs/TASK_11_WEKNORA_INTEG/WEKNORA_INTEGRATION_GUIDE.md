# WeKnora Integration - Complete Guide

**Status**: ✅ PRODUCTION DEPLOYED (as of 2025-12-31)
**Supersedes**: Integration_plan.md (outdated), DOCUMENTATION_WORKFLOW.md (moved here)

**⚡ CRITICAL UPDATE**: WeKnora integration **completed successfully**. All 50 documents processed with GitHub source links.

---

## 📊 Current Status

### ✅ Production Deployment Completed

**WeKnora Knowledge Base**:
- ✅ Knowledge Base ID: `6058f1aa-123b-469e-9710-550b0782a015`
- ✅ Knowledge Base Name: `loxilb_production_docs`
- ✅ API Key: `sk-gRUqB8c0VAapHPunEl8m1DamIQM6gNM2LGUEYObUGYYelWAX`
- ✅ Access URL: http://localhost:80

**Documents Uploaded**:
- ✅ **50 documents** successfully processed (49 production + 1 test)
- ✅ All documents status: `completed`
- ✅ Processing time: ~30 seconds for all documents
- ✅ AI-generated summaries: ✅ Created
- ✅ Embeddings: ✅ Generated with Ollama `nomic-embed-text:latest`
- ✅ GitHub source links: ✅ Preserved in all documents
- ✅ Custom metadata: ✅ All fields retained

**Production Documentation**:
- ✅ 49 files enhanced with WeKnora metadata
- ✅ Location: `claudedocs/guides/production/`
- ✅ GitHub source links added
- ✅ Auto-generated tags, FAQs, keywords
- ✅ Cross-references to CICD scenarios

**CICD Test Scenarios**:
- ✅ 46 files with GitHub source links
- ✅ Location: `cicd/*/`
- ✅ YAML frontmatter with metadata
- ✅ Consistent format

**Automation**:
- ✅ Production docs script: `scripts/generate_production_docs.py`
- ✅ CICD docs script: `scripts/add_cicd_source_links.py`
- ✅ Upload script: `scripts/upload_to_weknora.sh` (tested, working)
- ✅ All tested and production-ready

**Total**: 95 documents prepared, 50 documents in production WeKnora KB

---

## 🔄 Complete Workflow Overview

### Phase 0: Pre-Processing (Optional - For New Documentation)

**When to Use**: Creating new CICD scenario documentation or analyzing complex production guides

**Tool**: `/loxilb:knowledge` Claude Code skill

**Purpose**: Generate comprehensive documentation from scratch with detailed analysis

#### For New CICD Scenarios

```bash
# Example: New test scenario created in cicd/k3s-flannel-ha/
/loxilb:knowledge k3s-flannel-ha

# Claude analyzes:
# - config.sh for network topology
# - validation.sh for test procedures
# - Generates 8-section Cisco-style guide
# - Creates: cicd/k3s-flannel-ha/k3s-flannel-ha_guide.md
```

**Why Use This**:
- ✅ CICD scenarios need detailed analysis of test logic
- ✅ Benefits from Claude's understanding of network topology
- ✅ Quality assurance during generation
- ✅ Comprehensive 8-section format

**Then Continue to Phase 0.5** (below) to add metadata and GitHub links.

#### For Complex Production Docs (Rare)

```bash
# Only if auto-enhancement isn't sufficient
/loxilb:knowledge --prod-docs service-mesh-integration

# Use when:
# - Complex new guide needs deep analysis
# - Want custom FAQs beyond auto-generation
# - Need interactive review of metadata
```

**Most production docs should skip to Phase 0.5** (automation scripts are sufficient).

---

### Phase 0.5: Enhancement (Metadata + GitHub Links)

**When to Use**: After creating documentation OR when production docs are updated

**Tools**: Automation scripts for bulk processing

#### Production Documentation Enhancement

```bash
# When new docs added to loxilbdocs or docs updated
cd 3rdparty/loxilbdocs-fork && git pull upstream main && cd ../..
python3 scripts/generate_production_docs.py --category all

# Auto-generates:
# - WeKnora metadata (tags, FAQs, keywords)
# - GitHub source link
# - Complexity classification
# - K8s distribution and CNI detection
```

**Result**: Enhanced files in `claudedocs/guides/production/*_enhanced.md`

#### CICD Documentation Enhancement

```bash
# After creating CICD guide (with /loxilb:knowledge or manually)
python3 scripts/add_cicd_source_links.py

# Adds:
# - github_url to frontmatter
# - Minimal metadata structure
```

**Result**: CICD files updated with GitHub source links

#### Decision Tree

```
Need documentation?
├─ New CICD scenario?
│  └─ YES → Phase 0: /loxilb:knowledge new-scenario
│           → Phase 0.5: add_cicd_source_links.py
│
└─ Production docs updated?
   └─ YES → Phase 0.5: generate_production_docs.py --category all
```

**📚 Detailed Comparison**: See `claudedocs/TOOLS_COMPARISON.md` for comprehensive tool selection guide.

---

## 🎯 Next Steps (In Order)

**IMPORTANT**: WeKnora uses **API-based ingestion**, not file-system configuration. You upload documents via REST API endpoints, not configuration files.

**Prerequisites**:
- ✅ WeKnora running (http://localhost or http://localhost:8080)
- ✅ API key obtained (from WeKnora Web UI → Developer Tools → Network tab → x-api-key header)
- ✅ Enhanced documentation ready (49 production + 46 CICD files)

**Metadata Mapping**: See `WEKNORA_METADATA_MAPPING.md` for how our YAML frontmatter maps to WeKnora's structure.

---

### Step 1: Create Knowledge Base via API

**What**: Create a knowledge base for loxilb production documentation

**Method**: HTTP POST to WeKnora API

**⚠️ CRITICAL**: You MUST use model **UUIDs**, NOT model names. Using model names (like `"nomic-embed-text:latest"`) will cause documents to get stuck at "processing" status indefinitely.

**Prerequisites**:
```bash
# Get your API key from WeKnora Web UI
# 1. Open http://localhost in browser
# 2. Login/register
# 3. Open Developer Tools (F12)
# 4. Go to Network tab
# 5. Make any API request
# 6. Look for "x-api-key" header in request
# 7. Copy the value starting with "sk-"

# Get model UUIDs (NOT names!)
# 1. In WeKnora Web UI → Settings → Models
# 2. Copy the UUID (long string like "c7738993-...")
# 3. Do NOT use the model name (like "nomic-embed-text:latest")
```

**Action**:
```bash
# Example 1: Get available models and their UUIDs
curl -X GET 'http://localhost:80/api/v1/models' \
  -H 'X-API-Key: sk-YOUR_API_KEY_HERE' | jq '.data[] | {id, name}'

# Example 2: Create knowledge base with CORRECT model UUIDs
curl -X POST 'http://localhost:80/api/v1/knowledge-bases' \
  -H 'Content-Type: application/json' \
  -H 'X-API-Key: sk-YOUR_API_KEY_HERE' \
  -d '{
    "name": "loxilb_production_docs",
    "description": "LoxiLB Production Documentation with GitHub Source Links",
    "type": "document",
    "embedding_model_id": "c7738993-e989-4701-afd1-98fb20e6dd0a",
    "summary_model_id": "9d2c2fdf-77db-411f-a65e-abc5aaa82b64",
    "chunking_config": {
      "chunk_size": 1000,
      "chunk_overlap": 200,
      "separators": ["\n\n", "\n", ".", ";", "；"],
      "enable_multimodal": true
    }
  }'

# Working example from production deployment:
# - embedding_model_id: "c7738993-e989-4701-afd1-98fb20e6dd0a" (nomic-embed-text:latest)
# - summary_model_id: "9d2c2fdf-77db-411f-a65e-abc5aaa82b64" (claude-4-5-haiku)
```

**Response**:
```json
{
  "data": {
    "id": "6058f1aa-123b-469e-9710-550b0782a015",
    "name": "loxilb_production_docs",
    "description": "LoxiLB Production Documentation with GitHub Source Links",
    "embedding_model_id": "c7738993-e989-4701-afd1-98fb20e6dd0a",
    "summary_model_id": "9d2c2fdf-77db-411f-a65e-abc5aaa82b64",
    ...
  },
  "success": true
}
```

**Save the Knowledge Base ID**: Copy the `id` field (e.g., `"6058f1aa-123b-469e-9710-550b0782a015"`) - you'll need this for uploads

**Notes**:
- ✅ **CORRECT**: `"embedding_model_id": "c7738993-e989-4701-afd1-98fb20e6dd0a"`
- ❌ **WRONG**: `"embedding_model_id": "nomic-embed-text:latest"`
- WeKnora's database queries by UUID: `SELECT * FROM models WHERE id = UUID`
- Using model names causes embedding generation to fail silently
- You can create separate knowledge bases for production docs and CICD scenarios

---

### Step 2: Upload Enhanced Documentation via API

**What**: Upload all 49 production documentation files to WeKnora

**Method**: Use batch upload script (recommended) or manual API calls

**Option A: Automated Batch Upload** (Recommended)

Use the upload script (see next section for script creation):

```bash
# Upload all production docs
./scripts/upload_to_weknora.sh \
  --kb-id "kb-loxilb-prod-001" \
  --api-key "sk-YOUR_API_KEY" \
  --base-url "http://localhost:8080" \
  --path "claudedocs/guides/production"

# Expected output:
# ✅ Uploaded 49 files successfully
# ⏱️  Total time: ~5 minutes
```

**Option B: Manual Upload via API**

```bash
# Example: Upload single file with metadata
KB_ID="kb-loxilb-prod-001"
API_KEY="sk-YOUR_API_KEY"
FILE="claudedocs/guides/production/getting-started/in-cluster/k3s-incluster_enhanced.md"

# Extract metadata first
python3 scripts/extract_weknora_metadata.py "$FILE" --json > /tmp/metadata.json

# Upload with metadata
curl -X POST "http://localhost:8080/api/v1/knowledge-bases/$KB_ID/knowledge/file" \
  -H "X-API-Key: $API_KEY" \
  -F "file=@$FILE" \
  -F "metadata=$(cat /tmp/metadata.json | jq '.metadata')" \
  -F "enable_multimodel=true"
```

**Option C: Folder Upload via Web UI**

1. Open WeKnora Web UI: http://localhost
2. Navigate to knowledge base `loxilb_production_docs`
3. Click "Upload" button
4. Select "Folder Upload"
5. Choose `claudedocs/guides/production/` directory
6. WeKnora will upload and process all files automatically

**Verification**:
```bash
# Check upload status
curl -X GET "http://localhost:8080/api/v1/knowledge-bases/$KB_ID/knowledge" \
  -H "X-API-Key: $API_KEY" | jq '.data | length'

# Expected: 49

# Check parsing status
curl -X GET "http://localhost:8080/api/v1/knowledge-bases/$KB_ID/knowledge" \
  -H "X-API-Key: $API_KEY" | jq '.data[] | select(.parse_status != "completed") | .title'

# Expected: empty (all completed)
```

**Processing Time**:
- ⏱️ Upload: ~2-5 minutes for 49 files
- 🔄 Processing: ~5-10 minutes (parsing, embedding generation)
- ✅ Total: ~15 minutes for all documentation

---

### Step 3: Configure Answer Generation with GitHub Links

**What**: Customize WeKnora's answer template to include GitHub source links in responses

**Method**: Update global conversation strategy via Web UI

**Navigation Path** (Based on Current WeKnora UI):

1. **Open Global Settings**:
   - Open http://localhost
   - Click the **Settings** icon (⚙️) in the top-right corner
   - In the left sidebar, click **"Conversation Strategy"** (green highlight)

2. **Navigate to Normal Mode Settings**:
   - Click on **"Mode Settings"** in the sub-menu
   - Select the **"Normal Mode"** tab (green tab at the top)
   - Scroll down to find **"Retrieval Result Summary Prompt"** section

3. **Enable Custom Template**:
   - Toggle the **"Custom template"** switch to **ON** (green)
   - The text area will become editable

4. **Configure Answer Template**:

Replace the existing template with this version that works with WeKnora's current implementation:

```markdown
## Question Answering Rules
- Only respond based on facts in the retrieved information, without using any prior knowledge, maintaining objectivity and accuracy in responses.
- For complex questions and answers, display them in structured Markdown format
- If the answer is relatively simple, there is no need to split the final answer too finely
- Include a "Sources" section at the end of your answer

## Output Restrictions
- Output your final results in Markdown format with images and text
- The output content should be brief yet comprehensive, clear and organized, with clear information, no repetition

## Current time is:
{{.CurrentTime}} {{.CurrentWeek}}

## Retrieved information as follows:
------BEGIN------
{{range .Contexts}}
{{.}}

---
{{end}}
------END------

## The user's current question is:
{{.Query}}

## Your Answer Guidelines:
1. Synthesize information from all retrieved document segments shown above
2. Provide step-by-step instructions when applicable
3. Include relevant code snippets or configuration examples from the documents
4. Create clear, well-structured answers with proper Markdown formatting
```

**Important Notes**:
- The template uses **Go template syntax** (not Handlebars)
- `{{.Contexts}}` contains all retrieved document chunks as strings
- `{{range .Contexts}}` iterates through each retrieved document segment
- Segments are separated by `---` dividers for clarity
- WeKnora will automatically inject retrieved content into the template
- **Note**: GitHub source links in answers require backend code modification (see `TEMPLATE_FIX_METADATA_ISSUE.md`)

5. **Click "Save"** to apply the custom template

**Additional Settings to Configure** (in same Settings menu):

7. **Navigate to "Retrieval Thresholds"** sub-section:
   - **Vector threshold**: `0.5` (adjust based on testing - controls embedding similarity matching)
   - **Rerank threshold**: `0.5` (controls reranking quality filter)
   - **Embedding Top K**: `10` (number of chunks to retrieve before reranking)
   - **Rerank Top K**: `5` (final number of chunks after reranking)

8. **Navigate to "Advanced Settings"** sub-section:
   - ✅ **Enable Query Expansion**: ON (improves retrieval for complex queries)
   - ✅ **Enable Rewrite**: ON (query optimization for better matching)
   - **Fallback Strategy**: Select "Use model to generate" (for graceful degradation)

**Test the Configuration**:

Try a sample query in WeKnora chat interface:
- Query: "How do I deploy loxilb in K3s?"
- Expected: Answer with GitHub link at bottom

---

### Step 4: Test Retrieval and Validate Links

**What**: Verify WeKnora can retrieve and respond correctly

**Test Queries**:

**Query 1: Simple Deployment**
```
User: "How do I deploy loxilb in K3s?"

Expected:
- Retrieves: k3s-incluster_enhanced.md
- Returns: Step-by-step deployment instructions
- Links: GitHub source + related CICD scenarios
```

**Query 2: Concept Explanation**
```
User: "What is eBPF in loxilb?"

Expected:
- Retrieves: ebpf_enhanced.md
- Returns: eBPF concept explanation
- Links: GitHub source to architecture docs
```

**Query 3: Advanced Scenario**
```
User: "How to set up multi-AZ HA in AWS?"

Expected:
- Retrieves: aws-multi-az_enhanced.md
- Returns: AWS multi-AZ setup guide
- Links: GitHub source + HA configuration
```

**Validation Checklist**:
- ✅ Correct document retrieved
- ✅ Knowledge answer is accurate
- ✅ GitHub URL is clickable and valid
- ✅ Related CICD scenarios linked correctly
- ✅ Response is well-formatted

---

### Step 5: Validate Metadata and Links

**What**: Ensure metadata was extracted correctly and links work

**Validation Steps**:

**1. Check Metadata Extraction**:
```bash
# Get a knowledge item to check metadata
curl -X GET "http://localhost:8080/api/v1/knowledge-bases/$KB_ID/knowledge" \
  -H "X-API-Key: $API_KEY" | jq '.data[0].metadata'

# Expected output:
# {
#   "category": "getting-started",
#   "github_url": "https://github.com/...",
#   "complexity": "medium",
#   "k8s_distribution": "K3s",
#   "search_keywords": [...]
# }
```

**2. Test GitHub URLs**:
```bash
# Extract and test a GitHub URL
GITHUB_URL=$(curl -s -X GET "http://localhost:8080/api/v1/knowledge-bases/$KB_ID/knowledge" \
  -H "X-API-Key: $API_KEY" | jq -r '.data[0].metadata.github_url')

curl -I "$GITHUB_URL"
# Should return: HTTP/2 200

curl -I "https://github.com/loxilb-io/loxilb/blob/main/cicd/k3s-incluster/k3s-incluster.md"
# Should return: HTTP/2 200
```

2. **CICD Cross-References**:
```bash
# Verify related_cicd_scenarios exist
grep -A 3 "related_cicd_scenarios:" claudedocs/guides/production/getting-started/in-cluster/k3s-incluster_enhanced.md

# Check those scenarios have documentation
ls -la cicd/k3s-incluster/
ls -la cicd/k3s-flannel-incluster/
```

3. **Tag Coverage**:
```bash
# Verify all docs have tags
grep -r "tags:" claudedocs/guides/production/ | wc -l
# Should return: 49
```

4. **FAQ Mappings**:
```bash
# Verify FAQ mappings exist
grep -r "faq_mappings:" claudedocs/guides/production/ | wc -l
# Should return: 49
```

---

## 🔄 Maintaining Documentation (Ongoing)

### When New Production Docs Are Added

**Scenario**: loxilbdocs adds `gcp-deployment.md`

**Workflow**:

1. **Update local fork**:
```bash
cd 3rdparty/loxilbdocs-fork
git pull upstream main
cd ../..
```

2. **Run automation script**:
```bash
python3 scripts/generate_production_docs.py --category all
```

3. **Verify output**:
```bash
ls -la claudedocs/guides/production/getting-started/*/gcp-deployment_enhanced.md
head -20 claudedocs/guides/production/.../gcp-deployment_enhanced.md
```

4. **Re-ingest in WeKnora**:
```bash
weknora ingest --path claudedocs/guides/production/ --recursive
```

**What the script does automatically**:
- ✅ Detects new file
- ✅ Classifies category and complexity
- ✅ Generates tags, keywords, FAQs
- ✅ Adds GitHub source link
- ✅ Creates enhanced version

---

### When New CICD Scenarios Are Added

**Scenario**: New test `k3s-flannel-ha` added

**Workflow**:

1. **Create documentation**:
```bash
# Create: cicd/k3s-flannel-ha/k3s-flannel-ha.md
```

2. **Run automation script**:
```bash
python3 scripts/add_cicd_source_links.py
```

3. **Verify output**:
```bash
head -10 cicd/k3s-flannel-ha/k3s-flannel-ha.md
```

4. **(Optional) Add rich metadata**:
```yaml
---
scenario: "k3s-flannel-ha"
complexity: "complex"
protocols: ["TCP", "UDP"]
tools: ["K3s", "Flannel", "LoxiLB"]
github_url: "https://github.com/loxilb-io/loxilb/blob/main/cicd/k3s-flannel-ha/k3s-flannel-ha.md"
---
```

5. **(Optional) Link to production docs**:
```bash
# Edit related production doc to add cross-reference
# Then re-run: python3 scripts/generate_production_docs.py --category getting-started
```

---

## 📋 Automation Scripts Reference

### Production Documentation Script

**File**: `scripts/generate_production_docs.py`

**Purpose**: Enhance loxilbdocs with WeKnora metadata

**Usage**:
```bash
# Process all production docs
python3 scripts/generate_production_docs.py --category all

# Process specific category
python3 scripts/generate_production_docs.py --category getting-started
python3 scripts/generate_production_docs.py --category advanced
python3 scripts/generate_production_docs.py --category knowledge-base
```

**What it auto-detects**:
- K8s distribution (K3s, K8s, EKS, K0s, MicroK8s, OpenShift)
- CNI type (Calico, Flannel, Cilium, Weave, Multus)
- Deployment mode (in-cluster, external, service-proxy, etc.)
- Complexity (simple, medium, complex)
- Related CICD scenarios (by matching patterns)

**Output**:
- Creates `*_enhanced.md` in `claudedocs/guides/production/`
- Adds YAML frontmatter with WeKnora metadata
- Adds `github_url` for source linking
- Generates tags, keywords, FAQs automatically

---

### CICD Documentation Script

**File**: `scripts/add_cicd_source_links.py`

**Purpose**: Add GitHub source links to CICD scenarios

**Usage**:
```bash
# Process all CICD docs
python3 scripts/add_cicd_source_links.py

# Preview changes (dry-run)
python3 scripts/add_cicd_source_links.py --dry-run
```

**What it does**:
- Scans `cicd/*/` for `.md` files
- Extracts scenario name from directory
- Adds/updates `github_url` in frontmatter
- Creates minimal frontmatter if none exists
- Preserves existing metadata

---

## ✅ Quality Verification

### Check Document Counts

```bash
# Production docs
grep -r "^github_url:" claudedocs/guides/production/ | wc -l
# Expected: 49

# CICD docs
grep -r "^github_url:" cicd/ --include="*.md" | wc -l
# Expected: 46

# Total
echo "Total: 95 documents with GitHub links"
```

### Verify Metadata Completeness

```bash
# Check a random production doc
head -50 claudedocs/guides/production/getting-started/in-cluster/k3s-incluster_enhanced.md

# Should have:
# - title
# - category
# - complexity
# - github_url
# - weknora.kb_type
# - weknora.tags (at least 5 tags)
# - weknora.search_keywords (at least 5 keywords)
# - weknora.faq_mappings (at least 4 FAQs)
```

### Test GitHub URLs

```bash
# Extract and test a URL
url=$(grep -m1 "^github_url:" claudedocs/guides/production/getting-started/in-cluster/k3s-incluster_enhanced.md | cut -d' ' -f2)

curl -I "$url" 2>&1 | grep "HTTP"
# Should return: HTTP/2 200
```

---

## 📁 File Structure Reference

```
loxilb-enterprise/
├── 3rdparty/
│   └── loxilbdocs-fork/
│       └── docs/                           # Original production docs (source)
│           ├── k3s_quick_start_incluster.md
│           ├── aws-multi-az.md
│           └── ... (49 files)
│
├── cicd/
│   ├── k3s-incluster/
│   │   └── k3s-incluster.md               # CICD scenario (with github_url)
│   ├── tcplb/
│   │   └── tcplb_guide.md                 # CICD scenario (with github_url)
│   └── ... (46 scenarios total)
│
├── claudedocs/
│   ├── guides/
│   │   └── production/                     # Enhanced production docs (WeKnora-ready)
│   │       ├── getting-started/
│   │       │   ├── in-cluster/
│   │       │   │   ├── k3s-incluster_enhanced.md
│   │       │   │   └── ... (8 files)
│   │       │   ├── external-cluster/
│   │       │   │   └── ... (6 files)
│   │       │   └── ... (18 files total)
│   │       ├── advanced/                   (11 files)
│   │       └── knowledge-base/             (20 files)
│   │
│   ├── metadata/
│   │   └── weknora_index.yaml             # Master index
│   │
│   ├── WEKNORA_INTEGRATION_GUIDE.md       # This file (current)
│   ├── SOURCE_LINKING_COMPLETE.md         # Implementation summary
│   └── DOCUMENTATION_WORKFLOW.md          # Detailed workflows (moved to this guide)
│
└── scripts/
    ├── generate_production_docs.py         # Production doc automation
    └── add_cicd_source_links.py           # CICD doc automation
```

---

## 🎯 Quick Start Checklist

### For Documentation Creators (Optional Phase 0)

- [ ] **New CICD scenario**: Use `/loxilb:knowledge scenario-name` to generate comprehensive guide
- [ ] **Complex production doc**: Use `/loxilb:knowledge --prod-docs doc-name` if needed
- [ ] **After generation**: Proceed to Phase 0.5 below

### For Documentation Enhancement (Phase 0.5)

- [ ] **Production docs**: Run `generate_production_docs.py --category all`
- [ ] **CICD docs**: Run `add_cicd_source_links.py`
- [ ] **Verify**: Check GitHub URLs were added correctly
- [ ] **Commit**: Version control the enhanced files

### For WeKnora Integration Team (Phase 1-6)

- [ ] **Step 1**: Configure WeKnora to read `claudedocs/guides/production/`
- [ ] **Step 2**: Set up YAML frontmatter parser
- [ ] **Step 3**: Configure response template with GitHub links
- [ ] **Step 4**: Ingest 49 production docs
- [ ] **Step 5**: Test retrieval with 3+ sample queries
- [ ] **Step 6**: Validate GitHub URLs work
- [ ] **Step 7**: Verify cross-references to CICD scenarios

### For Documentation Maintainers (Ongoing)

- [ ] **New CICD scenario**: `/loxilb:knowledge` → `add_cicd_source_links.py` → commit
- [ ] **Weekly**: Pull latest loxilbdocs changes
- [ ] **When docs updated**: Run `generate_production_docs.py --category all`
- [ ] **After updates**: Re-ingest in WeKnora
- [ ] **Monthly**: Verify all GitHub URLs still work

---

## 📚 Documentation Index

**Primary (This File)**:
- `WEKNORA_INTEGRATION_GUIDE.md` - Complete integration guide (you are here)

**Supporting**:
- `TOOLS_COMPARISON.md` - `/loxilb:knowledge` vs automation scripts comparison
- `SOURCE_LINKING_COMPLETE.md` - Implementation summary and statistics
- `WEKNORA_LINKING_ARCHITECTURE.md` - Original 3-layer design (simplified to github_url only)
- `PRODUCTION_DOCS_SUMMARY.md` - Detailed production docs statistics
- `DOCUMENTATION_WORKFLOW.md` - Detailed workflow documentation (partial, integrated here)

**Scripts**:
- `scripts/generate_production_docs.py` - Production doc automation
- `scripts/add_cicd_source_links.py` - CICD doc automation

---

## ❓ Common Questions

### Q: Which document is the authoritative guide?
**A**: This file (`WEKNORA_INTEGRATION_GUIDE.md`) is the current and accurate guide.

### Q: What happened to Integration_plan.md?
**A**: It's outdated. It was the original plan before we completed the implementation.

### Q: What's the difference from DOCUMENTATION_WORKFLOW.md?
**A**: That file focused only on workflows. This guide includes workflows AND the complete integration steps.

### Q: When should I use `/loxilb:knowledge` vs automation scripts?
**A**:
- **`/loxilb:knowledge`**: For NEW CICD scenarios (creates comprehensive guides)
- **Automation scripts**: For EXISTING docs (adds metadata and GitHub links)
- **They complement each other**: Use both for new CICD scenarios (generation → enhancement)
- **See**: `claudedocs/TOOLS_COMPARISON.md` for detailed comparison

### Q: Do I need both production and CICD docs?
**A**: Production docs (49 files) are required. CICD docs (46 files) are optional for cross-referencing.

### Q: How often should I update?
**A**: Run production script when loxilbdocs updates. Run CICD script when new test scenarios are added.

### Q: What if GitHub URLs break?
**A**: URLs are stable as long as files aren't renamed. If loxilbdocs renames files, re-run the production script.

### Q: Can automation scripts replace `/loxilb:knowledge`?
**A**: No! They serve different purposes:
- **`/loxilb:knowledge`**: CREATES new comprehensive documentation from scratch (interactive)
- **Automation scripts**: ENHANCES existing documentation with metadata (batch processing)
- You still need `/loxilb:knowledge` for generating new CICD scenario guides

---

## ⚠️ Troubleshooting

### Issue: Documents Stuck at "processing" Status

**Symptom**: Documents upload successfully but remain at `parse_status: "processing"` indefinitely. Processing never completes.

**Root Cause**: Knowledge base created with model **NAME** instead of model **UUID** in `embedding_model_id` field.

**Technical Details**:
- WeKnora's database query: `SELECT * FROM models WHERE id = ?`
- If you used: `"embedding_model_id": "nomic-embed-text:latest"` (model NAME)
- Query becomes: `SELECT * FROM models WHERE id = 'nomic-embed-text:latest'`
- But the `models` table has:
  - `id` column: UUID like `"c7738993-e989-4701-afd1-98fb20e6dd0a"`
  - `name` column: `"nomic-embed-text:latest"`
- Result: Query fails → No model found → Embedding generation fails → Status stuck

**How to Verify**:
```bash
# Check Docker logs for WeKnora app container
docker logs weknora-app 2>&1 | grep -A 5 "model not found"

# Expected error if you have this issue:
# ERROR [timestamp] model not found
# ERROR error=model not found model_id=nomic-embed-text:latest
# ERROR processChunks get embedding model failed
```

**Solution**:
1. Delete the incorrectly configured knowledge base
2. Get the correct model UUIDs:
   ```bash
   curl -X GET 'http://localhost:80/api/v1/models' \
     -H 'X-API-Key: sk-YOUR_KEY' | jq '.data[] | {id, name}'
   ```
3. Create new knowledge base with UUIDs:
   ```bash
   curl -X POST 'http://localhost:80/api/v1/knowledge-bases' \
     -H 'Content-Type: application/json' \
     -H 'X-API-Key: sk-YOUR_KEY' \
     -d '{
       "name": "loxilb_production_docs",
       "description": "LoxiLB Production Documentation",
       "type": "document",
       "embedding_model_id": "c7738993-e989-4701-afd1-98fb20e6dd0a",
       "summary_model_id": "9d2c2fdf-77db-411f-a65e-abc5aaa82b64",
       "chunking_config": {
         "chunk_size": 1000,
         "chunk_overlap": 200,
         "separators": ["\n\n", "\n", ".", ";", "；"],
         "enable_multimodal": true
       }
     }'
   ```
4. Re-upload all documents

**Prevention**:
- ✅ Always use: `"embedding_model_id": "UUID-string"`
- ❌ Never use: `"embedding_model_id": "model-name:tag"`
- Double-check the UUID format before creating knowledge bases

### Issue: Upload Script Reports Success But No Documents Visible

**Symptom**: Upload script completes with 200 status codes, but documents don't appear in knowledge base.

**Possible Causes**:
1. Wrong knowledge base ID in upload command
2. Documents failed parsing (check docreader logs)
3. API key doesn't have write permissions

**Verification**:
```bash
# Check knowledge base document count
curl -X GET "http://localhost:80/api/v1/knowledge-bases/YOUR_KB_ID" \
  -H "X-API-Key: YOUR_KEY" | jq '.data.document_count'

# Check for parsing errors in docreader logs
docker logs weknora-docreader 2>&1 | grep -i error

# List all documents in KB
curl -X GET "http://localhost:80/api/v1/knowledge-bases/YOUR_KB_ID/knowledge?page=1&page_size=50" \
  -H "X-API-Key: YOUR_KEY" | jq '.data[] | {title, parse_status}'
```

### Issue: Asynq Worker Not Processing Tasks

**Symptom**: Documents stuck at "processing" but no errors in app logs.

**Verification**:
```bash
# Check if Asynq worker is running
docker logs weknora-app 2>&1 | grep "asynq: pid"

# Expected output:
# asynq: pid=123 2025-12-31T13:00:00Z INF Starting processing

# Check Redis queue status
docker exec -it weknora-redis redis-cli
> LLEN asynq:default:pending
> LLEN asynq:default:active
```

**Solution**:
- Worker should start automatically with app container
- If not running, restart: `docker restart weknora-app`
- Check for Redis connection errors in logs

### Issue: Ollama Model Not Found

**Symptom**: Embedding generation fails with "model not found" even with correct UUID.

**Verification**:
```bash
# Check Ollama has the model
docker exec -it ollama ollama list

# Should show: nomic-embed-text:latest
```

**Solution**:
```bash
# Pull the embedding model
docker exec -it ollama ollama pull nomic-embed-text:latest

# Restart WeKnora to reconnect
docker restart weknora-app
```

### Monitoring Document Processing

**Real-time monitoring script**:
```bash
#!/bin/bash
KB_ID="YOUR_KB_ID"
API_KEY="YOUR_API_KEY"

echo "=== Monitoring latest document ==="
for i in {1..10}; do
  echo "--- Check #$i at $(date '+%H:%M:%S') ---"
  curl -s -X GET \
    "http://localhost:80/api/v1/knowledge-bases/${KB_ID}/knowledge?page=1&page_size=1" \
    -H "X-API-Key: ${API_KEY}" \
    | jq -r '.data[0] | "status: \(.parse_status)\nprocessed_at: \(.processed_at)\nchunk_count: \(.chunk_count)\nerror: \(.error_message)"'
  sleep 3
done
```

**Expected healthy output**:
- First check: `status: processing`
- After 10-30 seconds: `status: completed`
- `chunk_count`: Should be > 0 (typically 2-10 chunks per document)
- `error: null` (no errors)

---

## 🚀 Summary

### Production Deployment Status
✅ **50 documents in production** (49 production + 1 test)
✅ **All documents processed successfully** (`parse_status: completed`)
✅ **Processing time**: ~30 seconds for all documents
✅ **GitHub source links** preserved in all documents
✅ **WeKnora metadata** complete (tags, FAQs, keywords)
✅ **AI summaries** auto-generated for all documents
✅ **Embeddings** generated successfully with Ollama
✅ **Automation scripts** tested and production-ready

### Knowledge Base Details
- **Knowledge Base ID**: `6058f1aa-123b-469e-9710-550b0782a015`
- **Knowledge Base Name**: `loxilb_production_docs`
- **Access URL**: http://localhost:80
- **API Key**: `sk-gRUqB8c0VAapHPunEl8m1DamIQM6gNM2LGUEYObUGYYelWAX`
- **Embedding Model**: `c7738993-e989-4701-afd1-98fb20e6dd0a` (nomic-embed-text:latest)
- **Summary Model**: `9d2c2fdf-77db-411f-a65e-abc5aaa82b64` (claude-4-5-haiku)

### Complete Workflow (All Phases)

**Phase 0 (Optional)**: Documentation Generation
- Use `/loxilb:knowledge` for new CICD scenarios
- Creates comprehensive 8-section guides
- Skip for most production docs

**Phase 0.5**: Enhancement ✅ COMPLETED
- ✅ Ran `generate_production_docs.py --category all` for production docs
- ✅ Ran `add_cicd_source_links.py` for CICD docs
- ✅ Added WeKnora metadata and GitHub links

**Phase 1**: Create Knowledge Base ✅ COMPLETED
- ✅ Created KB via API with correct model UUIDs
- ✅ Knowledge base ID: `6058f1aa-123b-469e-9710-550b0782a015`

**Phase 2**: Upload Documents ✅ COMPLETED
- ✅ Uploaded all 49 production docs via `scripts/upload_to_weknora.sh`
- ✅ Upload time: 35 seconds
- ✅ All documents processed successfully

**Phase 3**: Verify Processing ✅ COMPLETED
- ✅ All documents reached `completed` status
- ✅ Processing time: ~30 seconds
- ✅ Chunk counts: 2-10 chunks per document
- ✅ No errors in processing pipeline

**Phase 4-5**: Testing ⏳ PENDING
- ⏳ Test retrieval with sample queries
- ⏳ Validate GitHub links appear in responses
- ⏳ Configure custom answer generation prompts (optional)

### Maintenance Workflow
- **New CICD scenario**: `/loxilb:knowledge scenario-name` → `add_cicd_source_links.py` → re-upload
- **Production docs updated**: `generate_production_docs.py --category all` → re-upload
- **After any updates**: Use `scripts/upload_to_weknora.sh` to re-ingest
- **Monthly check**: Verify GitHub URLs still work

### Critical Lessons Learned
⚠️ **Model IDs**: ALWAYS use model UUIDs, NEVER model names
- ✅ Correct: `"embedding_model_id": "c7738993-e989-4701-afd1-98fb20e6dd0a"`
- ❌ Wrong: `"embedding_model_id": "nomic-embed-text:latest"`
- Using model names causes silent failure with documents stuck at "processing"

📊 **Processing Pipeline**: Upload → Parse (gRPC) → Enqueue (Redis/Asynq) → Worker → Embed (Ollama) → Index (Qdrant) → Complete
- Total time: ~30 seconds for batch processing
- Monitor via API: `GET /api/v1/knowledge-bases/{kb_id}/knowledge`

---

**Last Updated**: 2025-12-31
**Status**: ✅ PRODUCTION DEPLOYED
**Next Steps**: Test retrieval in WeKnora UI and validate GitHub source links
