# Template Fix: Metadata Access Issue

**Date**: 2025-12-31
**Issue**: Template error - "can't evaluate field Metadata in type string"
**Root Cause**: WeKnora passes string array to template, not objects with metadata

---

## 🔍 Root Cause Analysis

### Current Implementation (into_chat_message.go:42-46):
```go
passages := make([]string, len(chatManage.MergeResult))
for i, result := range chatManage.MergeResult {
    passages[i] = getEnrichedPassageForChat(ctx, result)
}

// Template receives:
tmpl.Execute(&userContent, map[string]interface{}{
    "Query":       chatManage.Query,
    "Contexts":    passages,  // ← This is []string, NOT objects!
    "CurrentTime": time.Now().Format("2006-01-02 15:04:05"),
    "CurrentWeek": weekdayName[time.Now().Weekday()],
})
```

### Problem:
- `{{range .Contexts}}` iterates over **strings** (text passages)
- `{{.Metadata.github_url}}` tries to access `.Metadata` on a **string**
- This causes: "can't evaluate field Metadata in type string"

### Why Metadata Is Lost:
The `getEnrichedPassageForChat()` function converts `SearchResult` objects (which have metadata) into plain strings for the template.

---

## ✅ Solution: Simplified Template (Works with Current Implementation)

Since the current WeKnora implementation doesn't pass metadata to the template, we need a **simpler template** that works with just the text passages.

### Updated Template (No Metadata Access):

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
{{range $index, $context := .Contexts}}
### Document Segment {{$index | printf "%d" | add 1}}
{{$context}}

---
{{end}}
------END------

## The user's current question is:
{{.Query}}

## Your Answer Guidelines:
1. Synthesize information from all retrieved document segments shown above
2. Provide step-by-step instructions when applicable
3. Include relevant code snippets or configuration examples from the documents
4. Reference document segments by number when citing specific information
```

**Key Changes:**
1. ✅ Removed `{{.Metadata.github_url}}` (not available)
2. ✅ Removed metadata field access (category, complexity, etc.)
3. ✅ Added segment numbering for citation tracking
4. ✅ Instructs LLM to reference segments by number

---

## 🔧 Alternative: Code Modification (Advanced)

If you want GitHub links in answers, WeKnora's backend code needs modification:

### File to Modify: `internal/application/service/chat_pipline/into_chat_message.go`

```go
// Current implementation (line 42-46):
passages := make([]string, len(chatManage.MergeResult))
for i, result := range chatManage.MergeResult {
    passages[i] = getEnrichedPassageForChat(ctx, result)
}

// Modified implementation (pass full objects):
type ContextWithMetadata struct {
    Content  string
    Metadata map[string]string
    Title    string
}

contexts := make([]ContextWithMetadata, len(chatManage.MergeResult))
for i, result := range chatManage.MergeResult {
    contexts[i] = ContextWithMetadata{
        Content:  getEnrichedPassageForChat(ctx, result),
        Metadata: result.Metadata,
        Title:    result.KnowledgeTitle,
    }
}

// Then in template execution (line 63-68):
err = tmpl.Execute(&userContent, map[string]interface{}{
    "Query":       chatManage.Query,
    "Contexts":    contexts,  // ← Now passes objects with metadata!
    "CurrentTime": time.Now().Format("2006-01-02 15:04:05"),
    "CurrentWeek": weekdayName[time.Now().Weekday()],
})
```

### Then Use This Template:
```markdown
## Retrieved information as follows:
------BEGIN------
{{range .Contexts}}
{{.Content}}

**📖 Source**: {{if .Metadata.github_url}}[View on GitHub]({{.Metadata.github_url}}){{else}}No source link available{{end}}
{{if .Metadata.category}}**Category**: {{.Metadata.category}}{{end}}

---
{{end}}
------END------
```

---

## 📋 Recommendation

**For immediate use**: Use the **simplified template** (no code changes required)

**For long-term**: Modify WeKnora backend to pass metadata (requires Go development)

---

## 🎯 Next Steps

1. Copy the **simplified template** from above
2. Navigate to: Settings → Conversation Strategy → Mode Settings → Normal Mode
3. Paste into "Retrieval Result Summary Prompt"
4. Click "Save"
5. Test with: "How do I deploy loxilb in K3s?"

The answer will reference "Document Segment 1", "Document Segment 2", etc. instead of GitHub links.

---

## 📚 Technical Details

### WeKnora Data Flow:
```
SearchResult (has metadata)
  ↓
getEnrichedPassageForChat()
  ↓
passages []string (metadata lost!)
  ↓
Template (only has string content)
```

### Metadata Location in Code:
- **Stored**: `internal/types/search.go:71` - `Metadata map[string]string`
- **Lost at**: `internal/application/service/chat_pipline/into_chat_message.go:42-46`
- **Template receives**: `[]string` not `[]SearchResult`

---

**Status**: Simplified template ready for immediate use ✅
