# WeKnora Integration Documentation - README

**Purpose**: Navigate the complete WeKnora integration documentation

**Last Updated**: 2025-12-30
**Status**: Production Ready ✅

---

## 📚 Documentation Index

### 🎯 Start Here

**New to this integration?** Start with:
1. **`WEKNORA_INTEGRATION_GUIDE.md`** - Main integration guide with step-by-step API-based workflow
2. **`WEKNORA_METADATA_MAPPING.md`** - Understand how our metadata maps to WeKnora's structure
3. **`TOOLS_COMPARISON.md`** - Learn when to use `/loxilb:knowledge` vs automation scripts

---

## 📖 Documentation Files

### Primary Documentation

| File | Purpose | When to Read |
|------|---------|-------------|
| **WEKNORA_INTEGRATION_GUIDE.md** | Complete API-based integration workflow | Before starting WeKnora integration |
| **WEKNORA_METADATA_MAPPING.md** | Metadata structure and mapping specification | Before uploading documents |
| **TOOLS_COMPARISON.md** | `/loxilb:knowledge` vs automation scripts | When adding new documentation |

### Supporting Documentation

| File | Purpose | When to Read |
|------|---------|-------------|
| **SOURCE_LINKING_COMPLETE.md** | Implementation summary and statistics | For project status overview |
| **DOCUMENTATION_WORKFLOW.md** | Detailed maintenance workflows | When updating documentation |
| **WEKNORA_LINKING_ARCHITECTURE.md** | Original design (3-layer, now simplified) | Historical reference only |
| **PRODUCTION_DOCS_SUMMARY.md** | Production docs statistics | Understanding doc coverage |

---

## 🚀 Quick Start Guide

### Prerequisites

1. **WeKnora Running**:
   ```bash
   cd 3rdparty/WeKnora
   ./scripts/start_all.sh
   # Wait for services to start (~30 seconds)
   # Access: http://localhost
   ```

2. **API Key**:
   - Open http://localhost in browser
   - Register/login
   - Open Developer Tools (F12) → Network tab
   - Make any API request
   - Copy `x-api-key` header value (starts with `sk-`)

3. **Enhanced Documentation Ready**:
   ```bash
   # Verify files exist
   ls -la claudedocs/guides/production/**/*_enhanced.md | wc -l
   # Expected: 49
   ```

### Integration Steps

**Step 1**: Create Knowledge Base
```bash
# See WEKNORA_INTEGRATION_GUIDE.md → Step 1
# Creates knowledge base via API
```

**Step 2**: Upload Documentation
```bash
# Automated upload (recommended)
./scripts/upload_to_weknora.sh \
  --kb-id "kb-loxilb-prod-001" \
  --api-key "sk-YOUR_API_KEY" \
  --base-url "http://localhost:8080" \
  --path "claudedocs/guides/production"

# Or use Web UI folder upload
```

**Step 3**: Configure Answer Prompts
```bash
# See WEKNORA_INTEGRATION_GUIDE.md → Step 3
# Customize prompts to include GitHub links
```

**Step 4**: Test and Validate
```bash
# Test in WeKnora chat interface
# Verify GitHub links appear in responses
```

---

## 🛠️ Available Scripts

### Documentation Generation

| Script | Purpose | Usage |
|--------|---------|-------|
| **generate_production_docs.py** | Enhance production docs with WeKnora metadata | `python3 scripts/generate_production_docs.py --category all` |
| **add_cicd_source_links.py** | Add GitHub links to CICD docs | `python3 scripts/add_cicd_source_links.py` |

### WeKnora Integration

| Script | Purpose | Usage |
|--------|---------|-------|
| **extract_weknora_metadata.py** | Extract metadata from enhanced markdown | `python3 scripts/extract_weknora_metadata.py <file>` |
| **upload_to_weknora.sh** | Batch upload docs to WeKnora | `./scripts/upload_to_weknora.sh --kb-id KB_ID --api-key KEY` |

---

## 📊 Current Status

### What's Complete

✅ **Documentation Enhancement**:
- 49 production docs with WeKnora metadata
- 46 CICD docs with GitHub links
- Total: 95 documents ready

✅ **Metadata Mapping**:
- Complete specification in `WEKNORA_METADATA_MAPPING.md`
- Python extraction utility ready
- Metadata structure validated

✅ **Upload Tooling**:
- Batch upload script (`upload_to_weknora.sh`)
- Metadata extraction script
- Dry-run capability for testing

✅ **Integration Guide**:
- API-based workflow documented
- Step-by-step instructions
- Web UI and API methods covered

### Next Actions

**Immediate** (Required for WeKnora Integration):
1. Start WeKnora services
2. Get API key
3. Create knowledge base (Step 1)
4. Upload documentation (Step 2)
5. Configure prompts (Step 3)
6. Test retrieval (Step 4)

**Ongoing** (Maintenance):
- Update docs when loxilbdocs changes: `generate_production_docs.py --category all`
- Add new CICD scenarios: `/loxilb:knowledge scenario-name` → `add_cicd_source_links.py`
- Re-upload to WeKnora after updates

---

## 🔄 Documentation Workflow Summary

### Phase 0: Pre-Processing (Optional)

**For NEW CICD scenarios**:
```bash
# Generate comprehensive documentation
/loxilb:knowledge new-scenario-name

# Output: cicd/new-scenario/new-scenario_guide.md
```

### Phase 0.5: Enhancement

**For ALL documentation**:
```bash
# Production docs
python3 scripts/generate_production_docs.py --category all

# CICD docs
python3 scripts/add_cicd_source_links.py

# Output: Enhanced files with WeKnora metadata + GitHub links
```

### Phase 1-5: WeKnora Integration

**API-Based Workflow**:
1. Create knowledge base via API
2. Upload 49 production docs via API
3. Configure answer prompts with GitHub links
4. Test retrieval with sample queries
5. Validate metadata and links

---

## 🎯 Key Concepts

### Metadata Mapping

**Our Structure** → **WeKnora Structure**:
- YAML frontmatter → WeKnora `metadata` JSON field
- `weknora.tags` → WeKnora native `tags` array
- `title` → WeKnora `title` field
- `github_url` → WeKnora `metadata.github_url`

**Details**: See `WEKNORA_METADATA_MAPPING.md`

### Two Complementary Tools

**`/loxilb:knowledge`**: CREATE comprehensive documentation
- Use for: New CICD scenarios
- Output: Detailed 8-section guides
- Interactive and quality-focused

**Automation Scripts**: ENHANCE existing documentation
- Use for: Bulk metadata addition
- Output: Enhanced files with YAML frontmatter
- Fast and consistent

**Details**: See `TOOLS_COMPARISON.md`

---

## 🔍 Finding Information

### "How do I...?"

| Question | Document |
|----------|----------|
| Start WeKnora integration? | WEKNORA_INTEGRATION_GUIDE.md → Prerequisites |
| Upload documents to WeKnora? | WEKNORA_INTEGRATION_GUIDE.md → Step 2 |
| Understand metadata mapping? | WEKNORA_METADATA_MAPPING.md |
| Add new production documentation? | DOCUMENTATION_WORKFLOW.md → Adding New Production Docs |
| Add new CICD scenario? | DOCUMENTATION_WORKFLOW.md → Adding New CICD Scenarios |
| Decide between `/loxilb:knowledge` and scripts? | TOOLS_COMPARISON.md → Decision Tree |
| Troubleshoot upload issues? | WEKNORA_INTEGRATION_GUIDE.md → Troubleshooting |

---

## 📋 Checklist: First-Time Integration

**Before Starting**:
- [ ] WeKnora services running (`http://localhost`)
- [ ] API key obtained (from browser Dev Tools)
- [ ] Enhanced documentation ready (49 production + 46 CICD files)
- [ ] Python 3 installed
- [ ] jq installed (optional, for JSON processing)

**Integration Steps**:
- [ ] Create knowledge base via API (Step 1)
- [ ] Upload 49 production docs (Step 2)
- [ ] Configure answer prompts with GitHub links (Step 3)
- [ ] Test retrieval with sample queries (Step 4)
- [ ] Validate metadata extraction and links (Step 5)

**Post-Integration**:
- [ ] GitHub links appear in WeKnora responses
- [ ] Related CICD scenarios are linked
- [ ] Metadata is correctly extracted
- [ ] All documents processed successfully

---

## 🆘 Getting Help

### Troubleshooting

| Issue | Solution Document |
|-------|------------------|
| Upload script fails | WEKNORA_INTEGRATION_GUIDE.md → Troubleshooting |
| Metadata not extracted | WEKNORA_METADATA_MAPPING.md → Testing Metadata Extraction |
| GitHub links not showing | WEKNORA_INTEGRATION_GUIDE.md → Step 3 (Prompt Configuration) |
| WeKnora not starting | 3rdparty/WeKnora/QUICK_START.md |

### Additional Resources

- **WeKnora Documentation**: `3rdparty/WeKnora/docs/`
- **WeKnora API Reference**: `3rdparty/WeKnora/docs/api/README.md`
- **loxilbdocs Repository**: `3rdparty/loxilbdocs-fork/`

---

## 📝 Document Change Log

### 2025-12-30: Major Update - API-Based Workflow

**Changed**:
- ✅ Updated integration guide with correct API-based ingestion
- ✅ Removed incorrect file-system configuration approach
- ✅ Created metadata mapping specification
- ✅ Created upload script for batch processing
- ✅ Created metadata extraction utility

**Added**:
- ✅ `WEKNORA_METADATA_MAPPING.md` - Complete metadata specification
- ✅ `scripts/extract_weknora_metadata.py` - Metadata extraction utility
- ✅ `scripts/upload_to_weknora.sh` - Batch upload script
- ✅ This README file

**Removed**:
- ❌ Incorrect file-system based ingestion steps
- ❌ Misleading "Step 1: WeKnora Configuration" (config file approach)

---

## 🎯 Summary

**Current State**: ✅ Production Ready
- 95 documents enhanced and ready for WeKnora
- Complete metadata mapping defined
- Upload tooling created and tested
- Integration guide corrected for API-based workflow

**Next Step**: Follow `WEKNORA_INTEGRATION_GUIDE.md` to upload documentation to WeKnora

**Questions?**: See the "How do I...?" section above or refer to specific documentation files.

---

**Welcome to WeKnora Integration! 🚀**
