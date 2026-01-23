# WeKnora-Documentation Linking Architecture

**Purpose**: Enable seamless navigation between WeKnora knowledge base responses and original source documentation.

**Challenge**: Original documentation is local, but WeKnora needs to reference publicly accessible sources.

**Solution**: Simple GitHub URL reference with automatic URL generation.

**Note**: This document describes the original 3-layer design. The implemented solution uses simplified `github_url` only. See `SOURCE_LINKING_COMPLETE.md` for current implementation.

---

## Architecture Overview

```
┌─────────────────────────────────────────────────────────────┐
│                        USER QUERY                            │
│             "How do I deploy loxilb in K3s?"                 │
└─────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────┐
│                     WEKNORA KB SEARCH                        │
│         Retrieves: k3s-incluster_enhanced.md                 │
│         (Enhanced doc with metadata + source_links)          │
└─────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────┐
│                    WEKNORA RESPONSE                          │
│                                                              │
│  📝 Answer: [Knowledge from enhanced content]                │
│                                                              │
│  📚 Source Documentation:                                    │
│    • Full Guide: https://loxilb-io.github.io/...            │
│    • Edit on GitHub: https://github.com/loxilb-io/...       │
│    • Related CICD: cicd/k3s-incluster/                       │
└─────────────────────────────────────────────────────────────┘
```

---

## 3-Layer Reference System

### Layer 1: Local File Reference (Development)

**Purpose**: Batch processing, updates, local development

**Format**:
```yaml
original_file: k3s_quick_start_incluster.md
local_path: 3rdparty/loxilbdocs-fork/docs/k3s_quick_start_incluster.md
```

**Usage**:
- Batch processor reads from local path
- Developers update local markdown files
- Git tracks changes to original docs

### Layer 2: Published URL Reference (Production)

**Purpose**: User-accessible documentation, WeKnora source links

**Format**:
```yaml
source_links:
  published_url: https://loxilb-io.github.io/loxilbdocs/k3s_quick_start_incluster/
```

**URL Mapping Logic**:
```python
# MkDocs converts: filename.md → /filename/ (HTML)
filename = "k3s_quick_start_incluster.md"
base_name = filename.replace('.md', '')  # "k3s_quick_start_incluster"
published_url = f"https://loxilb-io.github.io/loxilbdocs/{base_name}/"
```

**Usage**:
- WeKnora includes this URL in responses
- Users click to view full documentation
- Always accessible (published site)

### Layer 3: GitHub Source Reference (Contribution)

**Purpose**: View raw markdown, contribute edits, source control

**Format**:
```yaml
source_links:
  github_url: https://github.com/loxilb-io/loxilbdocs/blob/main/docs/k3s_quick_start_incluster.md
```

**Usage**:
- Users can see raw markdown
- Enable "Edit this page" functionality
- Track documentation history
- Submit pull requests for improvements

---

## Enhanced Metadata Structure

### Complete YAML Frontmatter with Source Links

```yaml
---
# Core Metadata
title: "Quick Start Guide with K3s and LoxiLB in-cluster mode"
category: "getting-started"
subcategory: "in-cluster"
complexity: "simple"
deployment_mode: "in-cluster"
k8s_distribution: "K3s"
cni_type: "flannel"
last_updated: "2025-12-30"
version: "1.0"
source_type: "production"
original_file: "k3s_quick_start_incluster.md"

# Source References (NEW)
source_links:
  published_url: "https://loxilb-io.github.io/loxilbdocs/k3s_quick_start_incluster/"
  github_url: "https://github.com/loxilb-io/loxilbdocs/blob/main/docs/k3s_quick_start_incluster.md"
  local_path: "3rdparty/loxilbdocs-fork/docs/k3s_quick_start_incluster.md"

# WeKnora Configuration
weknora:
  kb_type: "User/Operator KB (FAQ + Document)"
  retrieval_threshold: 0.7
  chunk_size: 1000
  overlap: 200
  tags:
    - k3s
    - in-cluster
    - getting-started
  search_keywords:
    - "K3s in-cluster deployment"
    - "loxilb service loadbalancer"
  faq_mappings:
    - question: "How do I deploy loxilb in K3s?"
      section: "How to deploy loxilb ?"
      answer_summary: "Apply manifest and configure args"
  related_cicd_scenarios:
    - cicd/k3s-incluster/
    - cicd/k3s-flannel-incluster/

  # WeKnora Response Template (NEW)
  response_footer:
    include_source_links: true
    template: |
      ---
      **📚 Additional Resources:**
      - [📄 Full Documentation]({published_url})
      - [📝 Edit on GitHub]({github_url})
      {#if related_cicd_scenarios}
      - 🧪 **Related CICD Scenarios:**
        {#for scenario in related_cicd_scenarios}
        - [{scenario}]({scenario})
        {/for}
      {/if}
---
```

---

## WeKnora Integration Flow

### 1. Ingestion Phase

```
Local Enhanced Docs → WeKnora Ingestion Pipeline
├─ Read: claudedocs/guides/production/**/*_enhanced.md
├─ Parse: YAML frontmatter (including source_links)
├─ Index: Content + metadata + source references
└─ Store: Knowledge base with link mappings
```

### 2. Query Phase

```
User Query → WeKnora Search
├─ Retrieve: Relevant enhanced documents
├─ Extract: Knowledge content + metadata
├─ Generate: Response with source links
└─ Return: Answer + documentation links
```

### 3. Response Phase

**WeKnora Response Example**:

```markdown
**Answer**: To deploy loxilb in K3s in-cluster mode:

1. **Install K3s** with required flags:
   ```bash
   curl -sfL https://get.k3s.io | INSTALL_K3S_EXEC="server --disable traefik --disable servicelb" sh -
   ```

2. **Deploy loxilb**:
   ```bash
   kubectl apply -f https://raw.githubusercontent.com/loxilb-io/loxilb/main/cicd/k3s-incluster/loxilb.yml
   ```

3. **Deploy kube-loxilb operator**:
   ```bash
   wget https://raw.githubusercontent.com/loxilb-io/loxilb/main/cicd/k3s-incluster/kube-loxilb.yml
   kubectl apply -f kube-loxilb.yaml
   ```

Key configuration: Set `--externalCIDR` for VIP allocation pool.

---
**📚 Additional Resources:**
- [📄 Full Documentation](https://loxilb-io.github.io/loxilbdocs/k3s_quick_start_incluster/)
- [📝 Edit on GitHub](https://github.com/loxilb-io/loxilbdocs/blob/main/docs/k3s_quick_start_incluster.md)
- 🧪 **Related CICD Scenarios:**
  - [cicd/k3s-incluster/](../cicd/k3s-incluster/)
  - [cicd/k3s-flannel-incluster/](../cicd/k3s-flannel-incluster/)
```

---

## Implementation Steps

### Step 1: Update Batch Processor

Add URL generation to `scripts/generate_production_docs.py`:

```python
def generate_source_links(filename: str) -> Dict[str, str]:
    """Generate source URLs for a documentation file."""
    base_name = filename.replace('.md', '')

    return {
        'published_url': f'https://loxilb-io.github.io/loxilbdocs/{base_name}/',
        'github_url': f'https://github.com/loxilb-io/loxilbdocs/blob/main/docs/{filename}',
        'local_path': f'3rdparty/loxilbdocs-fork/docs/{filename}'
    }

def create_enhanced_document(source_file: Path, category: str, subcategory: str):
    # ... existing code ...

    # Add source links to frontmatter
    frontmatter['source_links'] = generate_source_links(source_file.name)

    # ... rest of processing ...
```

### Step 2: Re-Process All Documents

```bash
# Re-run batch processor with source_links
python3 scripts/generate_production_docs.py --category all --add-source-links
```

### Step 3: Configure WeKnora Response Template

**WeKnora Configuration** (`weknora_config.yaml`):

```yaml
response_templates:
  production_docs:
    include_footer: true
    footer_template: |
      ---
      **📚 Additional Resources:**
      - [📄 Full Documentation]({{source_links.published_url}})
      - [📝 Edit on GitHub]({{source_links.github_url}})
      {{#if related_cicd_scenarios}}
      - 🧪 **Related CICD Scenarios:**
        {{#each related_cicd_scenarios}}
        - [{{this}}]({{this}})
        {{/each}}
      {{/if}}
```

### Step 4: Update WeKnora Index

Add source link schema to `claudedocs/metadata/weknora_index.yaml`:

```yaml
production_documentation:
  link_schema:
    published_base: "https://loxilb-io.github.io/loxilbdocs/"
    github_base: "https://github.com/loxilb-io/loxilbdocs/blob/main/docs/"
    local_base: "3rdparty/loxilbdocs-fork/docs/"

  url_mapping:
    - original: "k3s_quick_start_incluster.md"
      published: "https://loxilb-io.github.io/loxilbdocs/k3s_quick_start_incluster/"
      github: "https://github.com/loxilb-io/loxilbdocs/blob/main/docs/k3s_quick_start_incluster.md"
    # ... all 49 documents ...
```

---

## Benefits of This Architecture

### ✅ For Users
- **Contextual Answers**: Get direct knowledge from WeKnora
- **Deep Dive Option**: Click through to full documentation
- **Contribution Path**: Easy access to edit on GitHub
- **Related Resources**: Discover connected CICD scenarios

### ✅ For WeKnora
- **No Local File Access Needed**: All links are public URLs
- **Automatic Link Generation**: URLs derived from metadata
- **Source Attribution**: Proper credit to original documentation
- **Cross-Reference Support**: Related docs and CICD scenarios

### ✅ For Development
- **Local Processing**: Batch processor uses local files
- **Published Access**: Users access published documentation
- **Version Control**: GitHub tracks all changes
- **Maintenance**: Simple re-processing when docs update

---

## Example: Complete Flow

### 1. User Query
```
"How do I deploy loxilb with Calico CNI in-cluster?"
```

### 2. WeKnora Retrieval
```yaml
Retrieved Document: k3s-calico-incluster_enhanced.md
Metadata Extracted:
  - kb_type: User/Operator KB (FAQ + Document)
  - published_url: https://loxilb-io.github.io/loxilbdocs/k3s_quick_start_calico/
  - github_url: https://github.com/loxilb-io/loxilbdocs/.../k3s_quick_start_calico.md
  - related_cicd: [cicd/k3s-calico-incluster/]
```

### 3. WeKnora Response
```markdown
**Deployment Guide for K3s with Calico CNI:**

[Knowledge answer with step-by-step instructions...]

---
**📚 Additional Resources:**
- [📄 Full Documentation](https://loxilb-io.github.io/loxilbdocs/k3s_quick_start_calico/)
- [📝 Edit on GitHub](https://github.com/loxilb-io/loxilbdocs/blob/main/docs/k3s_quick_start_calico.md)
- 🧪 **Related CICD Scenario:** [cicd/k3s-calico-incluster/](cicd/k3s-calico-incluster/)
```

### 4. User Actions
- ✅ Read knowledge answer from WeKnora
- ✅ Click "Full Documentation" for complete guide
- ✅ Click "Edit on GitHub" to suggest improvements
- ✅ Explore related CICD scenario for testing

---

## Maintenance & Updates

### When Documentation Changes

1. **Update Local**: Pull latest from `loxilbdocs-fork`
2. **Re-Process**: Run batch processor to regenerate enhanced docs
3. **WeKnora Sync**: Re-ingest updated documents
4. **Link Validation**: URLs remain valid (MkDocs structure stable)

### URL Stability

**Published URLs** remain stable across updates:
- MkDocs generates consistent URLs from filenames
- Renaming docs requires redirect configuration
- Version history preserved in GitHub

---

## Summary

**The Answer to Your Question:**

> *"How can WeKnora know about raw docs when they're located locally?"*

**Solution**: WeKnora doesn't need local file access. Instead:

1. **Enhanced docs include `source_links`** with public URLs
2. **WeKnora stores these links** during ingestion
3. **Responses include links** to published documentation
4. **Users access originals** via public URLs (not local paths)

**Three Reference Layers**:
- 🏠 **Local** (development): Batch processing reads local files
- 🌐 **Published** (production): WeKnora links to https://loxilb-io.github.io/loxilbdocs/
- 📝 **GitHub** (contribution): Users can view/edit source

**Result**: Seamless integration where WeKnora provides knowledge AND links to comprehensive documentation.
