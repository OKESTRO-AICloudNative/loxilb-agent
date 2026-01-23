# Step 3: Answer Template Configuration - Summary

**Date**: 2025-12-31
**Status**: ✅ COMPLETED - Integration Guide Updated

---

## 🎯 What Was Updated

Fixed the incorrect UI navigation path in **WEKNORA_INTEGRATION_GUIDE.md** Step 3 and enhanced the answer template to include GitHub source links.

---

## 📍 Correct UI Navigation Path

### ❌ OLD (Incorrect):
```
Knowledge Base Settings → Conversation Strategy section
```
**Problem**: This section doesn't exist in Knowledge Base settings.

### ✅ NEW (Correct):
```
Settings (⚙️ top-right)
  → Conversation Strategy (left sidebar)
    → Mode Settings (sub-menu)
      → Normal Mode tab
        → Retrieval Result Summary Prompt section
```

**Screenshot Confirmation**: User confirmed this is the correct path (screenshot shows "Conversation Strategy" in global settings).

---

## 📝 Enhanced Context Template

### Key Improvements:

1. **Added GitHub Source Links**:
   - Template now includes `{{.Metadata.github_url}}` for each retrieved context
   - Shows source links inline with retrieved content

2. **Added Metadata Display**:
   - Category, Complexity, K8s Distribution from document metadata
   - Helps users understand context relevance

3. **Added Answer Guidelines**:
   - Instructs LLM to include "Sources" section at the end
   - Ensures consistent citation format

### Template Structure:

```go
## Retrieved information as follows:
------BEGIN------
{{range .Contexts}}
{{.}}

**📖 Source**: [View on GitHub]({{.Metadata.github_url}})
{{if .Metadata.category}}**Category**: {{.Metadata.category}}{{end}}
{{if .Metadata.complexity}}**Complexity**: {{.Metadata.complexity}}{{end}}

---
{{end}}
------END------

## Your Answer Guidelines:
1. Synthesize information from all retrieved sources
2. Provide step-by-step instructions when applicable
3. Include relevant code snippets or configuration examples
4. End your answer with a "Sources" section listing all GitHub links used
```

---

## 🔄 Files Modified

1. **`claudedocs/TASK_11_WEKNORA_INTEG/WEKNORA_INTEGRATION_GUIDE.md`**
   - ✅ Updated Step 3 with correct UI navigation
   - ✅ Added enhanced context template with GitHub links
   - ✅ Added configuration steps for Retrieval Thresholds
   - ✅ Added configuration steps for Advanced Settings

2. **`3rdparty/WeKnora/config/config.en.yaml`**
   - ✅ Updated `context_template` to include GitHub source links
   - ✅ Updated answer guidelines for consistent citations

---

## 📋 Configuration Steps for User

### Step-by-Step Instructions:

1. **Open WeKnora Global Settings**:
   - Click Settings icon (⚙️) in top-right corner
   - Select "Conversation Strategy" from left sidebar

2. **Navigate to Mode Settings**:
   - Click "Mode Settings" in sub-menu
   - Select "Normal Mode" tab

3. **Enable Custom Template**:
   - Find "Retrieval Result Summary Prompt" section
   - Toggle "Custom template" switch to **ON** (green)

4. **Paste Enhanced Template**:
   - Copy template from `WEKNORA_INTEGRATION_GUIDE.md` Step 3
   - Replace existing template in text area
   - Click "Save"

5. **Configure Retrieval Thresholds** (same Settings menu):
   - Navigate to "Retrieval Thresholds" sub-section
   - Set Vector threshold: `0.5`
   - Set Rerank threshold: `0.5`
   - Set Embedding Top K: `10`
   - Set Rerank Top K: `5`

6. **Configure Advanced Settings** (same Settings menu):
   - Navigate to "Advanced Settings" sub-section
   - Enable Query Expansion: ✅ ON
   - Enable Rewrite: ✅ ON
   - Fallback Strategy: "Use model to generate"

---

## 🧪 Testing the Configuration

After applying the template, test with a sample query:

**Query Example**: "How do I deploy loxilb in K3s?"

**Expected Answer Format**:
```markdown
To deploy loxilb in K3s, follow these steps:

1. Install K3s cluster...
2. Apply loxilb manifests...
3. Verify installation...

## Sources
- [📝 K3s In-Cluster Deployment Guide](https://github.com/loxilb-io/loxilbdocs/blob/main/docs/k3s-incluster.md)
- [📝 Getting Started with K3s](https://github.com/loxilb-io/loxilbdocs/blob/main/docs/getting-started-k3s.md)
```

---

## 🔍 How It Works

### Template Variable Flow:

1. **User asks question** → WeKnora retrieves relevant document chunks
2. **For each chunk**:
   ```go
   {{range .Contexts}}       // Loop through all retrieved contexts
   {{.}}                      // Display chunk content
   {{.Metadata.github_url}}   // Access GitHub URL from metadata
   {{end}}
   ```

3. **LLM receives**:
   - Retrieved content with source links
   - Answer guidelines to cite sources
   - Structured format for consistency

4. **LLM generates answer** with:
   - Synthesized information from all sources
   - Inline or end-of-section source citations
   - Markdown formatting with links

---

## ✅ Verification Checklist

- [x] Updated WEKNORA_INTEGRATION_GUIDE.md with correct navigation
- [x] Enhanced context_template in config.en.yaml
- [x] Added GitHub source link display logic
- [x] Added metadata display (category, complexity)
- [x] Added answer guidelines for consistent citations
- [x] Documented Retrieval Thresholds configuration
- [x] Documented Advanced Settings configuration
- [x] Created this summary document

---

## 🎓 Key Learnings

1. **UI Structure**: "Conversation Strategy" is in **Global Settings**, not Knowledge Base settings
2. **Template Syntax**: WeKnora uses **Go template syntax** (`{{.Variable}}`), not Handlebars
3. **Metadata Access**: Document metadata is accessible via `{{.Metadata.field_name}}`
4. **Context Loop**: `{{range .Contexts}}` iterates through all retrieved chunks

---

## 📚 References

- **Integration Guide**: `claudedocs/TASK_11_WEKNORA_INTEG/WEKNORA_INTEGRATION_GUIDE.md`
- **Config File**: `3rdparty/WeKnora/config/config.en.yaml`
- **Frontend UI Code**: `3rdparty/WeKnora/frontend/src/views/settings/AgentSettings.vue`
- **Go Template Docs**: https://pkg.go.dev/text/template

---

## 🚀 Next Steps

1. User applies the custom template in WeKnora UI
2. User configures Retrieval Thresholds
3. User configures Advanced Settings
4. User tests with sample queries
5. User verifies GitHub source links appear in answers

---

**Status**: Ready for user to apply configuration in WeKnora UI ✅
