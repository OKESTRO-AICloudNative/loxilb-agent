# WeKnora Upload Scripts Documentation

**Complete toolset for uploading documentation to WeKnora knowledge base**

---

## 📦 Available Scripts

### 1. **Upload Documentation Collections** ⭐ (Recommended for CLI docs)
📄 Script: `scripts/upload_docs_collection_to_weknora.sh`

**Use Case**: Upload organized documentation collections with structured files
- ✅ CLI reference documentation
- ✅ API documentation
- ✅ User guides with multiple chapters
- ✅ Any well-organized doc directory

**Features**:
- Auto-detects category from directory name
- Extracts metadata from filename patterns
- Maintains document sequence (from numbered prefixes)
- Handles doc types: index, getting-started, command-reference, troubleshooting
- Auto-constructs GitHub URLs

**Quick Start**: [QUICK_START_CLI_DOCS_UPLOAD.md](./QUICK_START_CLI_DOCS_UPLOAD.md)

```bash
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "YOUR_KB_ID" \
  --api-key "YOUR_API_KEY" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS
```

---

### 2. **Upload CI/CD Test Documentation**
📄 Script: `scripts/upload_cicd_docs_to_weknora.sh`

**Use Case**: Upload CI/CD test scenario documentation
- ✅ K8s test scenarios (k3s-calico/, k8s-flannel/, etc.)
- ✅ Protocol test docs (tcplb/, udplb/, sctplb/)
- ✅ Network scenario tests (nat64, ipsec, proxy)

**Features**:
- Auto-detects K8s distribution (K3s, K8s, K0s, MicroK8s)
- Identifies CNI type (Calico, Flannel, Cilium, Weave)
- Detects deployment mode (in-cluster, external, standalone)
- Extracts protocols (TCP, UDP, SCTP, HTTP, IPSec)
- Determines complexity level

```bash
./scripts/upload_cicd_docs_to_weknora.sh \
  --kb-id "YOUR_KB_ID" \
  --api-key "YOUR_API_KEY" \
  --cicd-dir cicd
```

---

### 3. **Convert Raw Documents**
📄 Script: `scripts/convert_raw_docs.py`

**Use Case**: Convert non-markdown documents before upload
- ✅ PDF files
- ✅ DOCX files
- ✅ HTML files
- ✅ Plain text files

**Features**:
- Converts to markdown with structure preservation
- Extracts metadata from content and filenames
- Adds YAML frontmatter
- Batch conversion support

```bash
# Convert single file
python3 scripts/convert_raw_docs.py input.pdf -o output.md --extract-metadata

# Convert directory
python3 scripts/convert_raw_docs.py docs/ -o converted/ --extract-metadata
```

---

### 4. **Batch Upload All Guides** (Original)
📄 Script: `scripts/batch_upload_all_guides.sh`

**Use Case**: Upload pre-generated guides from claudedocs/guides/
- Simple guides (5 files)
- Medium guides (33 files)
- Production guides (38 files)

**Quick Start**: [QUICK_START_UPLOAD.md](./QUICK_START_UPLOAD.md)

```bash
./scripts/batch_upload_all_guides.sh \
  --kb-id "YOUR_KB_ID" \
  --api-key "YOUR_API_KEY"
```

---

## 🎯 Which Script Should I Use?

| Scenario | Script | Guide |
|----------|--------|-------|
| **Upload CLI documentation** | `upload_docs_collection_to_weknora.sh` | [CLI Docs Guide](./QUICK_START_CLI_DOCS_UPLOAD.md) |
| **Upload API documentation** | `upload_docs_collection_to_weknora.sh` | [CLI Docs Guide](./QUICK_START_CLI_DOCS_UPLOAD.md) |
| **Upload CI/CD test docs** | `upload_cicd_docs_to_weknora.sh` | *(See below)* |
| **Upload pre-generated guides** | `batch_upload_all_guides.sh` | [General Guide](./QUICK_START_UPLOAD.md) |
| **Convert PDF/DOCX first** | `convert_raw_docs.py` → then upload | *(See below)* |

---

## 📚 Common Use Cases

### Case 1: Upload CLI Documentation (Current Example)

**What you have**: 14 CLI reference files in `claudedocs/guides/documentations/CLI_DOCS/`

**Steps**:
1. Read: [QUICK_START_CLI_DOCS_UPLOAD.md](./QUICK_START_CLI_DOCS_UPLOAD.md)
2. Get credentials from WeKnora UI
3. Run upload script:

```bash
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "YOUR_KB_ID" \
  --api-key "YOUR_API_KEY" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS
```

**Result**: All 14 CLI docs uploaded with proper metadata (category, doc_type, sequence)

---

### Case 2: Upload CI/CD Test Documentation

**What you have**: 100+ test directories in `cicd/` with README.md or *.md files

**Steps**:
1. Get credentials from WeKnora UI
2. Run CICD upload script:

```bash
./scripts/upload_cicd_docs_to_weknora.sh \
  --kb-id "YOUR_KB_ID" \
  --api-key "YOUR_API_KEY" \
  --cicd-dir cicd
```

**Metadata Auto-Detection**:
- `cicd/k3s-calico-incluster/` → K8s: K3s, CNI: Calico, Mode: in-cluster
- `cicd/tcplb/` → Protocol: TCP, Complexity: simple
- `cicd/k8s-calico-ipvs2-ha/` → K8s: K8s, CNI: Calico, HA: true, Complexity: complex

---

### Case 3: Convert and Upload Raw Documents

**What you have**: PDF or DOCX files that need conversion

**Steps**:
1. Convert documents:

```bash
python3 scripts/convert_raw_docs.py \
  raw_docs/ \
  -o converted_docs/ \
  --extract-metadata
```

2. Upload converted markdown:

```bash
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "YOUR_KB_ID" \
  --api-key "YOUR_API_KEY" \
  --docs-dir converted_docs/
```

---

### Case 4: Upload Multiple Documentation Collections

**What you have**: Several doc collections (CLI, API, Tutorials)

**Steps**:
```bash
# Upload CLI docs
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS \
  --category "cli-reference"

# Upload API docs
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --docs-dir claudedocs/guides/documentations/API_DOCS \
  --category "api-reference"

# Upload tutorials
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --docs-dir claudedocs/guides/documentations/TUTORIALS \
  --category "tutorial"
```

---

## 🔧 Script Options Reference

### `upload_docs_collection_to_weknora.sh`

```bash
Options:
  --kb-id ID          Knowledge base ID (required)
  --api-key KEY       WeKnora API key (required)
  --docs-dir PATH     Documentation directory to upload (required)
  --base-url URL      WeKnora base URL (default: http://localhost:80)
  --category CAT      Category for all docs (default: auto-detect)
  --dry-run           Show what would be uploaded without uploading
  --rate-limit N      Seconds to wait between uploads (default: 1)
  --help              Show this help message
```

### `upload_cicd_docs_to_weknora.sh`

```bash
Options:
  --kb-id ID          Knowledge base ID (required)
  --api-key KEY       WeKnora API key (required)
  --base-url URL      WeKnora base URL (default: http://localhost:80)
  --cicd-dir PATH     CI/CD directory (default: cicd)
  --dry-run           Show what would be uploaded without uploading
  --convert           Convert non-markdown files first
  --rate-limit N      Seconds to wait between uploads (default: 1)
  --help              Show this help message
```

### `convert_raw_docs.py`

```bash
Options:
  input               Input file or directory
  -o, --output        Output file or directory (required)
  --extract-metadata  Extract and add metadata as YAML frontmatter
  --include           Include only these patterns (e.g., "*.pdf" "*.docx")
  --dry-run           Show what would be converted
  --verbose           Verbose output
```

---

## 🧪 Testing Before Upload

All scripts support `--dry-run` mode to preview actions:

```bash
# Preview CLI docs upload
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS \
  --dry-run

# Preview CICD docs upload
./scripts/upload_cicd_docs_to_weknora.sh \
  --kb-id "$KB_ID" \
  --api-key "$API_KEY" \
  --cicd-dir cicd \
  --dry-run

# Preview document conversion
python3 scripts/convert_raw_docs.py docs/ -o converted/ --dry-run
```

---

## 📊 Metadata Extracted by Each Script

### `upload_docs_collection_to_weknora.sh`

Extracts from filename and content:
```json
{
  "category": "cli-reference",
  "doc_type": "command-reference",
  "subcategory": "load-balancing",
  "complexity": "medium",
  "collection": "CLI_DOCS",
  "source_file": "02_LOADBALANCER_COMMANDS.md",
  "github_url": "https://github.com/netlox-dev/loxilb-enterprise/...",
  "sequence": 2
}
```

### `upload_cicd_docs_to_weknora.sh`

Extracts from directory structure:
```json
{
  "category": "cicd-test",
  "complexity": "medium",
  "protocols": "TCP",
  "k8s_distribution": "K3s",
  "deployment_mode": "in-cluster",
  "cni_type": "Calico",
  "scenario": "load-balancing",
  "test_directory": "k3s-calico-incluster",
  "github_url": "https://github.com/netlox-dev/loxilb-enterprise/..."
}
```

### `convert_raw_docs.py`

Extracts from filename and content:
```yaml
---
title: TCP Load Balancing Guide
source_file: /path/to/tcplb_guide.pdf
category: load-balancing
complexity: simple
protocols:
  - TCP
deployment_mode: standalone
github_url: https://github.com/netlox-dev/loxilb-enterprise/...
---
```

---

## 🚀 Quick Reference Commands

```bash
# Set credentials once
export KB_ID="YOUR_KNOWLEDGE_BASE_ID"
export API_KEY="YOUR_API_KEY"

# Upload CLI docs
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" --api-key "$API_KEY" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS

# Upload CICD docs
./scripts/upload_cicd_docs_to_weknora.sh \
  --kb-id "$KB_ID" --api-key "$API_KEY"

# Convert and upload
python3 scripts/convert_raw_docs.py raw/ -o converted/ --extract-metadata
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" --api-key "$API_KEY" --docs-dir converted/

# Monitor processing
watch -n 10 'curl -s "http://localhost:80/api/v1/knowledge-bases/$KB_ID/knowledge?page=1&page_size=20" -H "X-API-Key: $API_KEY" | jq ".data[] | {title: .title[0:50], status: .parse_status}"'
```

---

## 📖 Documentation

- **CLI Docs Upload**: [QUICK_START_CLI_DOCS_UPLOAD.md](./QUICK_START_CLI_DOCS_UPLOAD.md)
- **General Upload**: [QUICK_START_UPLOAD.md](./QUICK_START_UPLOAD.md)
- **WeKnora Integration**: [INTEGRATION_GUIDE.md](./INTEGRATION_GUIDE.md) *(if exists)*

---

## 🛟 Support

### Common Issues

1. **"Invalid API Key"** → Regenerate in WeKnora UI settings
2. **"Document stuck processing"** → Check WeKnora logs, restart if needed
3. **"Rate limit exceeded"** → Increase `--rate-limit` value
4. **"No files found"** → Check directory path and file permissions

### Debug Mode

```bash
# Verbose output
./scripts/upload_docs_collection_to_weknora.sh \
  --kb-id "$KB_ID" --api-key "$API_KEY" \
  --docs-dir claudedocs/guides/documentations/CLI_DOCS \
  --dry-run  # See what will be uploaded

# Check WeKnora status
curl -s "http://localhost:80/api/v1/knowledge-bases/$KB_ID" \
  -H "X-API-Key: $API_KEY" | jq
```

---

## 🎯 Next Steps

1. **Choose your use case** from the table above
2. **Get credentials** from WeKnora UI (Settings → API Key)
3. **Test with dry-run** to preview uploads
4. **Execute upload** and monitor progress
5. **Wait for processing** (10-15 minutes)
6. **Test queries** in WeKnora chat interface

**Ready to start?** → [Quick Start for CLI Docs](./QUICK_START_CLI_DOCS_UPLOAD.md)
