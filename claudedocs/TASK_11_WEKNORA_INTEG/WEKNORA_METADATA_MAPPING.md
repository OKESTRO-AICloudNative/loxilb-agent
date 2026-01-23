# WeKnora Metadata Mapping Specification

**Purpose**: Define how loxilb documentation metadata maps to WeKnora's native structure

**Status**: Production Ready ✅
**Last Updated**: 2025-12-30

---

## 📊 Overview

WeKnora uses a **generic `metadata` JSON field** for custom document metadata, rather than specific frontmatter fields. This document defines how our enhanced documentation's YAML frontmatter maps to WeKnora's data model.

---

## 🔄 Metadata Mapping Strategy

### Our Enhanced Documentation Structure

```yaml
---
title: "Quick Start Guide with K8s"
category: "getting-started"
subcategory: "in-cluster"
complexity: "medium"
deployment_mode: "in-cluster"
github_url: "https://github.com/loxilb-io/loxilbdocs/blob/main/docs/k3s_quick_start_incluster.md"
k8s_distribution: "K3s"
cni_type: "flannel"

weknora:
  kb_type: "User/Operator KB (FAQ + Document)"
  retrieval_threshold: 0.7
  chunk_size: 1000
  tags:
    - getting started
    - k8s
    - flannel
  search_keywords:
    - "Quick Start Guide with K8s"
    - "K3s deployment"
  faq_mappings:
    - question: "How do I setup loxilb node?"
      section: "Setup loxilb node"
      answer_summary: "See deployment section"
  related_cicd_scenarios:
    - cicd/k3s-incluster/
    - cicd/k3s-flannel-incluster/
---
```

### WeKnora's Native Structure

```json
{
  "id": "knowledge-12345",
  "title": "Quick Start Guide with K8s",
  "description": "K3s in-cluster deployment guide",
  "file_name": "k3s_quick_start_incluster_enhanced.md",
  "metadata": {
    // Custom metadata goes here (JSON object)
  },
  "parse_status": "completed",
  "embedding_model_id": "model-xyz",
  "chunks": [...],
  "tags": ["getting-started", "k8s", "flannel"]
}
```

---

## 🗺️ Field Mapping Table

### Core Fields (WeKnora Native)

| Our Field | WeKnora Field | Mapping Type | Notes |
|-----------|---------------|--------------|-------|
| `title` | `title` | Direct | Used as document title in WeKnora |
| `description` | `description` | Direct | Optional, can be auto-generated |
| `file_name` | `file_name` | Auto | Set by WeKnora during upload |
| `weknora.tags` | `tags` | Array | Managed via `/knowledge/tags` API |
| - | `parse_status` | Auto | WeKnora sets (processing/completed/failed) |
| - | `enable_status` | Auto | WeKnora sets (enabled/disabled) |

### Custom Fields (Stored in `metadata` JSON)

| Our Field | WeKnora Storage | JSON Path | Example Value |
|-----------|-----------------|-----------|---------------|
| `category` | `metadata.category` | `$.category` | `"getting-started"` |
| `subcategory` | `metadata.subcategory` | `$.subcategory` | `"in-cluster"` |
| `complexity` | `metadata.complexity` | `$.complexity` | `"medium"` |
| `deployment_mode` | `metadata.deployment_mode` | `$.deployment_mode` | `"in-cluster"` |
| `github_url` | `metadata.github_url` | `$.github_url` | `"https://github.com/..."` |
| `k8s_distribution` | `metadata.k8s_distribution` | `$.k8s_distribution` | `"K3s"` |
| `cni_type` | `metadata.cni_type` | `$.cni_type` | `"flannel"` |
| `weknora.kb_type` | `metadata.kb_type` | `$.kb_type` | `"User/Operator KB"` |
| `weknora.retrieval_threshold` | `metadata.retrieval_threshold` | `$.retrieval_threshold` | `0.7` |
| `weknora.search_keywords` | `metadata.search_keywords` | `$.search_keywords` | `["K3s deployment", ...]` |
| `weknora.faq_mappings` | `metadata.faq_mappings` | `$.faq_mappings` | `[{question, section, ...}]` |
| `weknora.related_cicd_scenarios` | `metadata.related_cicd_scenarios` | `$.related_cicd_scenarios` | `["cicd/k3s-incluster/"]` |

---

## 📝 WeKnora Metadata JSON Structure

### Complete Metadata Object

```json
{
  "category": "getting-started",
  "subcategory": "in-cluster",
  "complexity": "medium",
  "deployment_mode": "in-cluster",
  "github_url": "https://github.com/loxilb-io/loxilbdocs/blob/main/docs/k3s_quick_start_incluster.md",
  "k8s_distribution": "K3s",
  "cni_type": "flannel",
  "kb_type": "User/Operator KB (FAQ + Document)",
  "retrieval_threshold": 0.7,
  "search_keywords": [
    "Quick Start Guide with K8s",
    "K3s deployment",
    "in-cluster mode",
    "flannel CNI"
  ],
  "faq_mappings": [
    {
      "question": "How do I setup loxilb node?",
      "section": "Setup loxilb node",
      "answer_summary": "See deployment section"
    },
    {
      "question": "What is in-cluster mode?",
      "section": "Deployment Modes",
      "answer_summary": "LoxiLB runs inside Kubernetes cluster"
    }
  ],
  "related_cicd_scenarios": [
    "cicd/k3s-incluster/",
    "cicd/k3s-flannel-incluster/"
  ]
}
```

---

## 🔧 Implementation: Extracting Metadata from YAML

### Python Script: `extract_weknora_metadata.py`

```python
#!/usr/bin/env python3
"""
Extract WeKnora-compatible metadata from enhanced markdown files.
"""

import yaml
import json
from pathlib import Path
import re

def extract_frontmatter(file_path: Path) -> dict:
    """Extract YAML frontmatter from markdown file."""
    content = file_path.read_text(encoding='utf-8')

    # Match YAML frontmatter between --- delimiters
    match = re.match(r'^---\s*\n(.*?)\n---\s*\n', content, re.DOTALL)
    if not match:
        return {}

    try:
        return yaml.safe_load(match.group(1))
    except yaml.YAMLError as e:
        print(f"Error parsing YAML in {file_path}: {e}")
        return {}

def map_to_weknora_metadata(frontmatter: dict) -> dict:
    """
    Map our enhanced frontmatter to WeKnora metadata structure.

    Returns:
        dict: WeKnora-compatible metadata object
    """
    metadata = {}

    # Direct mappings (non-nested)
    direct_fields = [
        'category', 'subcategory', 'complexity',
        'deployment_mode', 'github_url',
        'k8s_distribution', 'cni_type'
    ]

    for field in direct_fields:
        if field in frontmatter:
            metadata[field] = frontmatter[field]

    # WeKnora-specific fields (flatten nested structure)
    if 'weknora' in frontmatter:
        weknora_section = frontmatter['weknora']

        # Flatten weknora.* fields to root level in metadata
        weknora_fields = [
            'kb_type', 'retrieval_threshold', 'chunk_size',
            'tags', 'search_keywords', 'faq_mappings',
            'related_cicd_scenarios'
        ]

        for field in weknora_fields:
            if field in weknora_section:
                metadata[field] = weknora_section[field]

    return metadata

def extract_tags(frontmatter: dict) -> list:
    """Extract tags for WeKnora's native tags field."""
    if 'weknora' in frontmatter and 'tags' in frontmatter['weknora']:
        return frontmatter['weknora']['tags']
    return []

def extract_title(frontmatter: dict) -> str:
    """Extract title for WeKnora."""
    return frontmatter.get('title', 'Untitled')

def extract_description(frontmatter: dict) -> str:
    """Generate description for WeKnora."""
    # Use complexity and category to create description
    complexity = frontmatter.get('complexity', 'standard')
    category = frontmatter.get('category', 'documentation')
    k8s_dist = frontmatter.get('k8s_distribution', '')

    desc_parts = [category.replace('-', ' ').title()]
    if k8s_dist:
        desc_parts.append(f"for {k8s_dist}")
    desc_parts.append(f"({complexity} complexity)")

    return " ".join(desc_parts)

def process_enhanced_file(file_path: Path) -> dict:
    """
    Process a single enhanced markdown file and extract WeKnora data.

    Returns:
        dict: Complete WeKnora upload structure
    """
    frontmatter = extract_frontmatter(file_path)

    if not frontmatter:
        print(f"Warning: No frontmatter found in {file_path}")
        return None

    return {
        'file_path': str(file_path),
        'title': extract_title(frontmatter),
        'description': extract_description(frontmatter),
        'tags': extract_tags(frontmatter),
        'metadata': map_to_weknora_metadata(frontmatter)
    }

# Example usage
if __name__ == "__main__":
    test_file = Path("claudedocs/guides/production/getting-started/in-cluster/k3s-incluster_enhanced.md")

    result = process_enhanced_file(test_file)

    if result:
        print("=" * 80)
        print(f"File: {result['file_path']}")
        print("=" * 80)
        print(f"\nTitle: {result['title']}")
        print(f"Description: {result['description']}")
        print(f"\nTags: {json.dumps(result['tags'], indent=2)}")
        print(f"\nMetadata JSON:")
        print(json.dumps(result['metadata'], indent=2, ensure_ascii=False))
```

---

## 🎯 Upload-Time Metadata Handling

### Method 1: Upload with Metadata (Recommended)

```bash
# Extract metadata and upload in one step
python3 scripts/extract_metadata_and_upload.py \
  --file "claudedocs/guides/production/getting-started/in-cluster/k3s-incluster_enhanced.md" \
  --kb-id "kb-loxilb-prod-001" \
  --api-key "sk-YOUR_API_KEY"
```

**Script Logic**:
1. Read enhanced markdown file
2. Extract YAML frontmatter
3. Map to WeKnora metadata structure
4. Upload file with metadata via API

**API Call**:
```bash
curl -X POST "http://localhost:8080/api/v1/knowledge-bases/kb-loxilb-prod-001/knowledge/file" \
  -H "X-API-Key: sk-YOUR_API_KEY" \
  -F "file=@k3s-incluster_enhanced.md" \
  -F "metadata=$(cat <<EOF
{
  "category": "getting-started",
  "github_url": "https://github.com/loxilb-io/loxilbdocs/blob/main/docs/k3s_quick_start_incluster.md",
  "complexity": "medium",
  "k8s_distribution": "K3s",
  "cni_type": "flannel",
  "search_keywords": ["K3s deployment", "in-cluster mode"],
  "related_cicd_scenarios": ["cicd/k3s-incluster/"]
}
EOF
)" \
  -F "enable_multimodel=true"
```

### Method 2: Post-Upload Metadata Update

```bash
# Upload file first
curl -X POST "http://localhost:8080/api/v1/knowledge-bases/kb-loxilb-prod-001/knowledge/file" \
  -H "X-API-Key: sk-YOUR_API_KEY" \
  -F "file=@k3s-incluster_enhanced.md"

# Then update metadata
curl -X PUT "http://localhost:8080/api/v1/knowledge/KNOWLEDGE_ID" \
  -H "X-API-Key: sk-YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "metadata": {
      "category": "getting-started",
      "github_url": "https://github.com/...",
      "complexity": "medium"
    }
  }'
```

---

## 🏷️ Tags Management

### Upload Tags with File

Tags should be extracted from `weknora.tags` and uploaded separately:

```bash
# After uploading knowledge, add tags
curl -X PUT "http://localhost:8080/api/v1/knowledge/tags" \
  -H "X-API-Key: sk-YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "knowledge_ids": ["knowledge-12345"],
    "tag_names": ["getting-started", "k8s", "flannel", "in-cluster"]
  }'
```

---

## 🔍 Retrieval: Using Metadata in Queries

### Accessing Metadata in LLM Prompts

WeKnora's retrieval returns chunks with metadata:

```json
{
  "chunks": [
    {
      "id": "chunk-001",
      "content": "To deploy loxilb in K3s...",
      "knowledge_title": "Quick Start Guide with K8s",
      "metadata": {
        "github_url": "https://github.com/loxilb-io/loxilbdocs/blob/main/docs/k3s_quick_start_incluster.md",
        "complexity": "medium",
        "k8s_distribution": "K3s"
      }
    }
  ]
}
```

### Custom Answer Prompt (Use Metadata)

Configure in WeKnora → Knowledge Base → Conversation Strategy:

```
You are a helpful LoxiLB documentation assistant.

Answer the user's question using the provided knowledge chunks.
Always include GitHub source links at the end.

## Retrieved Knowledge:
{{#each chunks}}
---
**Content**: {{content}}
**Source**: {{knowledge_title}}
**Complexity**: {{metadata.complexity}}
**K8s Distribution**: {{metadata.k8s_distribution}}
---
{{/each}}

## User Question:
{{query}}

## Your Answer (include source links):

[Your answer here]

---
**📚 Source Documentation:**
{{#each chunks}}
- [📝 {{knowledge_title}}]({{metadata.github_url}})
{{/each}}

{{#if chunks.0.metadata.related_cicd_scenarios}}
**🧪 Related Test Scenarios:**
{{#each chunks.0.metadata.related_cicd_scenarios}}
- [{{this}}](https://github.com/loxilb-io/loxilb/tree/main/{{this}})
{{/each}}
{{/if}}
```

---

## 📊 Metadata Statistics

### Expected Metadata Coverage

**Production Documentation** (49 files):
- ✅ 100% have `github_url`
- ✅ 100% have `category`, `complexity`
- ✅ 100% have `search_keywords` (5+ each)
- ✅ 100% have `faq_mappings` (4+ each)
- ✅ ~80% have `k8s_distribution`, `cni_type`
- ✅ ~60% have `related_cicd_scenarios`

**CICD Documentation** (46 files):
- ✅ 100% have `github_url`
- ✅ ~40% have `scenario`, `complexity`, `protocols`
- ⚠️ Need to enhance CICD metadata for better WeKnora integration

---

## 🧪 Testing Metadata Extraction

### Test Script

```bash
# Test metadata extraction on sample file
python3 scripts/extract_weknora_metadata.py \
  claudedocs/guides/production/getting-started/in-cluster/k3s-incluster_enhanced.md

# Expected output:
# ================================================================================
# File: claudedocs/guides/production/getting-started/in-cluster/k3s-incluster_enhanced.md
# ================================================================================
#
# Title: Quick Start Guide with K8s
# Description: Getting Started for K3s (medium complexity)
#
# Tags: ["getting-started", "k8s", "flannel", "in-cluster"]
#
# Metadata JSON:
# {
#   "category": "getting-started",
#   "github_url": "https://github.com/...",
#   "complexity": "medium",
#   ...
# }
```

---

## 🚨 Important Notes

### Metadata Size Limits

- **WeKnora metadata field**: No documented size limit, but keep JSON < 10KB
- **Tags**: Maximum ~50 tags per knowledge item (recommended < 20)
- **Search keywords**: 5-10 keywords optimal for retrieval

### Metadata Preservation

- ✅ Metadata persists across knowledge base updates
- ✅ Metadata survives re-indexing operations
- ⚠️ Manual edits in WeKnora UI will override uploaded metadata
- ✅ Metadata is returned with every chunk during retrieval

### Best Practices

1. **Keep metadata flat**: Avoid deeply nested JSON structures
2. **Use consistent field names**: Stick to snake_case throughout
3. **Validate JSON**: Ensure metadata is valid JSON before upload
4. **Include essential fields**: Always include `github_url`, `category`, `complexity`
5. **Optimize search keywords**: 5-10 diverse keywords per document
6. **Test retrieval**: Verify metadata appears in LLM responses

---

## 📚 References

- **WeKnora API Docs**: `3rdparty/WeKnora/docs/api/knowledge.md`
- **Knowledge Base API**: `3rdparty/WeKnora/docs/api/knowledge-base.md`
- **Enhanced Docs**: `claudedocs/guides/production/`
- **Upload Script**: `scripts/upload_to_weknora.sh` (to be created)

---

**Last Updated**: 2025-12-30
**Status**: Production Ready ✅
**Next Step**: Create upload script using this metadata mapping
