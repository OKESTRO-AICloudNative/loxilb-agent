# WeKnora RAG API Integration Guide

**For 3rd Party Orchestrators & External Systems**

This guide provides comprehensive documentation for integrating WeKnora's RAG (Retrieval-Augmented Generation) capabilities with external orchestration systems, automation platforms, and custom applications.

---

## Table of Contents

- [Overview](#overview)
- [Quick Start](#quick-start)
- [Authentication](#authentication)
- [Complete RAG Workflow](#complete-rag-workflow)
- [Core RAG API Endpoints](#core-rag-api-endpoints)
- [Advanced Integration Patterns](#advanced-integration-patterns)
- [Agent Mode Deep Dive](#agent-mode-deep-dive)
- [Error Handling & Best Practices](#error-handling--best-practices)
- [Code Examples](#code-examples)

---

## Overview

WeKnora provides a complete RAG pipeline through REST APIs:

```
┌─────────────────┐      ┌──────────────────┐      ┌─────────────────┐
│   Knowledge     │──1──▶│   Embedding &    │──2──▶│   Vector Store  │
│   Ingestion     │      │   Chunking       │      │                 │
└─────────────────┘      └──────────────────┘      └─────────────────┘
                                                              │
                                                              ▼
┌─────────────────┐      ┌──────────────────┐      ┌─────────────────┐
│   LLM Response  │◀─4───│   Retrieval &    │◀─3───│  User Query     │
│   Generation    │      │   Reranking      │      │                 │
└─────────────────┘      └──────────────────┘      └─────────────────┘
```

**Base URL**: `http://your-weknora-host:8080/api/v1`

---

## Quick Start

### Minimal RAG Flow (5 Steps)

```bash
# 1. Create a knowledge base
KB_ID=$(curl -X POST "http://localhost:8080/api/v1/knowledge-bases" \
  -H "X-API-Key: YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "My KB",
    "description": "Knowledge base for RAG",
    "embedding_model_id": "your-embedding-model-id",
    "summary_model_id": "your-llm-model-id"
  }' | jq -r '.data.id')

# 2. Upload knowledge documents
curl -X POST "http://localhost:8080/api/v1/knowledge-bases/$KB_ID/knowledge/file" \
  -H "X-API-Key: YOUR_API_KEY" \
  -F "file=@document.pdf" \
  -F "enable_multimodel=true"

# 3. Create a session
SESSION_ID=$(curl -X POST "http://localhost:8080/api/v1/sessions" \
  -H "X-API-Key: YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "knowledge_base_id": "'$KB_ID'",
    "session_strategy": {
      "max_rounds": 10,
      "vector_threshold": 0.7,
      "embedding_top_k": 5
    }
  }' | jq -r '.data.id')

# 4. Query the knowledge base (Normal mode)
curl -X POST "http://localhost:8080/api/v1/knowledge-chat/$SESSION_ID" \
  -H "X-API-Key: YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"query": "What is machine learning?"}'

# 5. Query with Agent mode (with tools & web search)
curl -X POST "http://localhost:8080/api/v1/agent-chat/$SESSION_ID" \
  -H "X-API-Key: YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "query": "Search for recent AI trends",
    "agent_enabled": true,
    "web_search_enabled": true,
    "knowledge_base_ids": ["'$KB_ID'"]
  }'
```

---

## Authentication

All API requests require an API key in the HTTP header:

```http
X-API-Key: sk-your-api-key-here
```

### Optional Request Tracking

For debugging and monitoring:

```http
X-Request-ID: unique-request-identifier
```

**How to get API Key:**
1. Register an account through the web UI
2. Navigate to account settings
3. Generate/copy your API key

---

## Complete RAG Workflow

### Phase 1: Knowledge Base Setup

#### 1.1 Create Knowledge Base

```bash
POST /api/v1/knowledge-bases
```

**Request Body:**
```json
{
  "name": "Product Documentation KB",
  "description": "Contains all product docs and manuals",
  "chunking_config": {
    "chunk_size": 1000,
    "chunk_overlap": 200,
    "separators": ["\n\n", "\n", ". ", "? ", "! "],
    "enable_multimodal": true
  },
  "embedding_model_id": "embedding-model-id",
  "summary_model_id": "llm-model-id",
  "rerank_model_id": "rerank-model-id",
  "vlm_config": {
    "enabled": true,
    "model_id": "vision-model-id"
  }
}
```

**Response:**
```json
{
  "success": true,
  "data": {
    "id": "kb-00000001",
    "name": "Product Documentation KB",
    "tenant_id": 1,
    "created_at": "2025-01-01T10:00:00Z"
  }
}
```

**Key Configuration Parameters:**
- `chunk_size`: Token limit per chunk (default: 1000)
- `chunk_overlap`: Overlap between chunks for context continuity (default: 200)
- `enable_multimodal`: Process images and tables (default: true)
- `embedding_model_id`: Required - model for vectorization
- `summary_model_id`: Required - LLM for answer generation
- `rerank_model_id`: Optional - improves retrieval accuracy

---

#### 1.2 Ingest Knowledge Documents

**Method A: File Upload**

```bash
POST /api/v1/knowledge-bases/{kb_id}/knowledge/file
Content-Type: multipart/form-data
```

**Parameters:**
- `file`: The document file (PDF, DOCX, TXT, MD, etc.)
- `metadata`: JSON object with custom metadata (optional)
- `enable_multimodel`: true/false for image processing (optional)
- `fileName`: Custom filename for folder uploads (optional)

**Example:**
```bash
curl -X POST "http://localhost:8080/api/v1/knowledge-bases/kb-00000001/knowledge/file" \
  -H "X-API-Key: YOUR_API_KEY" \
  -F "file=@./docs/manual.pdf" \
  -F 'metadata={"category": "manual", "version": "2.0"}' \
  -F "enable_multimodel=true"
```

**Response:**
```json
{
  "success": true,
  "data": {
    "id": "knowledge-001",
    "knowledge_base_id": "kb-00000001",
    "type": "file",
    "title": "manual.pdf",
    "parse_status": "processing",
    "enable_status": "disabled",
    "file_name": "manual.pdf",
    "file_type": "pdf",
    "file_size": 1048576
  }
}
```

**Method B: URL Ingestion**

```bash
POST /api/v1/knowledge-bases/{kb_id}/knowledge/url
Content-Type: application/json
```

**Request Body:**
```json
{
  "url": "https://docs.example.com/guide",
  "enable_multimodel": true
}
```

**Method C: Manual Text Entry**

```bash
POST /api/v1/knowledge-bases/{kb_id}/knowledge/manual
Content-Type: application/json
```

**Request Body:**
```json
{
  "title": "FAQ: How to reset password",
  "content": "# Password Reset Guide\n\n1. Click 'Forgot Password'...",
  "enable_multimodel": false
}
```

---

#### 1.3 Monitor Processing Status

```bash
GET /api/v1/knowledge/{knowledge_id}
```

**Parse Status Values:**
- `pending`: Queued for processing
- `processing`: Currently being processed
- `completed`: Ready for retrieval
- `failed`: Processing error (check `error_message`)

**Enable Status Values:**
- `disabled`: Not available for retrieval yet
- `enabled`: Available for queries

**Example:**
```bash
# Poll until completed
while true; do
  STATUS=$(curl -s "http://localhost:8080/api/v1/knowledge/knowledge-001" \
    -H "X-API-Key: YOUR_API_KEY" | jq -r '.data.parse_status')
  
  if [ "$STATUS" = "completed" ]; then
    echo "Processing complete!"
    break
  fi
  sleep 2
done
```

---

### Phase 2: Session Configuration

Sessions manage conversation context and retrieval strategies.

#### 2.1 Create Session with RAG Strategy

```bash
POST /api/v1/sessions
```

**Request Body (Normal Mode):**
```json
{
  "knowledge_base_id": "kb-00000001",
  "session_strategy": {
    "max_rounds": 10,
    "enable_rewrite": true,
    "fallback_strategy": "FIXED_RESPONSE",
    "fallback_response": "I don't have enough information to answer that.",
    
    "embedding_top_k": 10,
    "keyword_threshold": 0.5,
    "vector_threshold": 0.7,
    
    "rerank_model_id": "rerank-model-id",
    "rerank_top_k": 3,
    "rerank_threshold": 0.8,
    
    "summary_model_id": "llm-model-id",
    "summary_parameters": {
      "temperature": 0.7,
      "max_completion_tokens": 2048,
      "top_p": 0.9,
      "frequency_penalty": 0.0,
      "presence_penalty": 0.0,
      "prompt": "You are a helpful assistant. Use the following context to answer the question.",
      "context_template": "Context: {context}\n\nQuestion: {question}",
      "no_match_prefix": "<think>\n</think>\nNO_MATCH"
    }
  }
}
```

**Request Body (Agent Mode):**
```json
{
  "knowledge_base_id": "kb-00000001",
  "session_strategy": {
    "max_rounds": 10,
    "vector_threshold": 0.7,
    "summary_model_id": "llm-model-id"
  },
  "agent_config": {
    "allowed_tools": ["knowledge_retrieval", "web_search", "calculator"],
    "knowledge_bases": ["kb-00000001", "kb-00000002"],
    "max_iterations": 10,
    "reflection_enabled": true,
    "web_search_enabled": true,
    "web_search_max_results": 5,
    "temperature": 0.7,
    "use_custom_system_prompt": false
  }
}
```

**Key RAG Parameters Explained:**

| Parameter | Type | Description | Recommended Value |
|-----------|------|-------------|-------------------|
| `embedding_top_k` | int | Number of chunks to retrieve via vector search | 5-20 |
| `keyword_threshold` | float | Minimum BM25 score (0-1) | 0.3-0.5 |
| `vector_threshold` | float | Minimum cosine similarity (0-1) | 0.6-0.8 |
| `rerank_top_k` | int | Final chunks after reranking | 3-5 |
| `rerank_threshold` | float | Minimum rerank score | 0.7-0.9 |
| `enable_rewrite` | bool | Query reformulation for multi-turn | true |
| `max_rounds` | int | Conversation history length | 5-20 |

**Response:**
```json
{
  "success": true,
  "data": {
    "id": "session-uuid-here",
    "knowledge_base_id": "kb-00000001",
    "tenant_id": 1,
    "created_at": "2025-01-01T10:00:00Z"
  }
}
```

---

### Phase 3: RAG Query & Retrieval

#### 3.1 Knowledge-Based Chat (Normal Mode)

```bash
POST /api/v1/knowledge-chat/{session_id}
Content-Type: application/json
```

**Request:**
```json
{
  "query": "How do I configure the API key?"
}
```

**Response Format:** Server-Sent Events (SSE)

**Event Stream:**
```
event: message
data: {"id":"msg-001","response_type":"references","content":"","done":false,"knowledge_references":[{...}]}

event: message
data: {"id":"msg-001","response_type":"answer","content":"To configure","done":false}

event: message
data: {"id":"msg-001","response_type":"answer","content":" the API","done":false}

event: message
data: {"id":"msg-001","response_type":"answer","content":" key...","done":false}

event: message
data: {"id":"msg-001","response_type":"answer","content":"","done":true}
```

**Response Types:**
- `references`: Retrieved knowledge chunks
- `answer`: Generated response (streamed token by token)

**Knowledge Reference Structure:**
```json
{
  "id": "chunk-uuid",
  "content": "API key configuration steps: ...",
  "knowledge_id": "knowledge-001",
  "knowledge_title": "Setup Guide",
  "chunk_index": 2,
  "score": 0.92,
  "match_type": 3,
  "metadata": {"category": "config"}
}
```

---

#### 3.2 Agent Chat (Advanced Mode)

Agent mode enables multi-step reasoning, tool usage, and web search.

```bash
POST /api/v1/agent-chat/{session_id}
Content-Type: application/json
```

**Request:**
```json
{
  "query": "Compare our product pricing with competitor analysis",
  "agent_enabled": true,
  "web_search_enabled": true,
  "knowledge_base_ids": ["kb-00000001", "kb-00000002"],
  "mcp_service_ids": ["calculator", "python_executor"]
}
```

**Event Stream with Agent Steps:**

```
event: message
data: {"response_type":"thinking","content":"I need to search our pricing docs and web for competitors","iteration":0}

event: message
data: {"response_type":"tool_call","data":{"tool_name":"knowledge_retrieval","arguments":{"query":"product pricing"}}}

event: message
data: {"response_type":"tool_result","content":"Found 3 pricing tiers: Basic $10, Pro $50, Enterprise..."}

event: message
data: {"response_type":"tool_call","data":{"tool_name":"web_search","arguments":{"query":"competitor pricing 2025"}}}

event: message
data: {"response_type":"tool_result","content":"Competitor A: $15/mo, Competitor B: $45/mo..."}

event: message
data: {"response_type":"references","knowledge_references":[...]}

event: message
data: {"response_type":"answer","content":"Based on our docs and market research...","done":false}

event: message
data: {"response_type":"reflection","content":"The analysis covers all main competitors and pricing tiers"}

event: message
data: {"response_type":"answer","content":"","done":true}
```

**Agent Response Types:**
- `thinking`: Agent's reasoning process
- `tool_call`: Tool invocation details
- `tool_result`: Tool execution output
- `references`: Retrieved knowledge
- `answer`: Final response
- `reflection`: Self-evaluation
- `error`: Error messages

---

#### 3.3 Direct Knowledge Search (Stateless)

For stateless retrieval without session context:

```bash
POST /api/v1/knowledge-search
Content-Type: application/json
```

**Request:**
```json
{
  "knowledge_base_ids": ["kb-00000001"],
  "query": "authentication methods",
  "top_k": 5,
  "threshold": 0.7,
  "search_mode": "hybrid"
}
```

**Response:**
```json
{
  "success": true,
  "data": {
    "results": [
      {
        "id": "chunk-001",
        "content": "WeKnora supports OAuth 2.0 and API key authentication...",
        "score": 0.92,
        "knowledge_id": "knowledge-001",
        "knowledge_title": "Security Guide",
        "metadata": {"section": "auth"}
      }
    ],
    "total": 5
  }
}
```

---

## Core RAG API Endpoints

### Knowledge Base Management

| Endpoint | Method | Purpose |
|----------|--------|---------|
| `/knowledge-bases` | POST | Create new knowledge base |
| `/knowledge-bases` | GET | List all knowledge bases |
| `/knowledge-bases/{id}` | GET | Get KB details |
| `/knowledge-bases/{id}` | PUT | Update KB configuration |
| `/knowledge-bases/{id}` | DELETE | Delete KB and all content |
| `/knowledge-bases/{id}/hybrid-search` | GET | Direct hybrid search |

### Knowledge Ingestion

| Endpoint | Method | Purpose |
|----------|--------|---------|
| `/knowledge-bases/{id}/knowledge/file` | POST | Upload document |
| `/knowledge-bases/{id}/knowledge/url` | POST | Ingest from URL |
| `/knowledge-bases/{id}/knowledge/manual` | POST | Manual text entry |
| `/knowledge-bases/{id}/knowledge` | GET | List all knowledge |
| `/knowledge/{id}` | GET | Get knowledge details |
| `/knowledge/{id}` | PUT | Update knowledge |
| `/knowledge/{id}` | DELETE | Delete knowledge |
| `/knowledge/batch` | GET | Batch get multiple items |

### Session Management

| Endpoint | Method | Purpose |
|----------|--------|---------|
| `/sessions` | POST | Create session |
| `/sessions` | GET | List sessions |
| `/sessions/{id}` | GET | Get session details |
| `/sessions/{id}` | PUT | Update session config |
| `/sessions/{id}` | DELETE | Delete session |
| `/sessions/{id}/generate_title` | POST | Auto-generate title |

### RAG Query & Chat

| Endpoint | Method | Purpose |
|----------|--------|---------|
| `/knowledge-chat/{session_id}` | POST | Normal RAG query (SSE) |
| `/agent-chat/{session_id}` | POST | Agent-based query (SSE) |
| `/knowledge-search` | POST | Stateless search |
| `/sessions/{id}/stop` | POST | Stop streaming response |

### Message & History

| Endpoint | Method | Purpose |
|----------|--------|---------|
| `/messages/{session_id}/load` | GET | Get conversation history |
| `/messages/{session_id}/{message_id}` | DELETE | Delete specific message |

### Chunk Management

| Endpoint | Method | Purpose |
|----------|--------|---------|
| `/chunks` | GET | List chunks for knowledge |
| `/chunks/{id}` | PUT | Update chunk content |
| `/chunks/{id}` | DELETE | Delete chunk |

---

## Advanced Integration Patterns

### Pattern 1: Multi-Knowledge Base RAG

Query across multiple knowledge bases in a single request:

```bash
curl -X POST "http://localhost:8080/api/v1/agent-chat/$SESSION_ID" \
  -H "X-API-Key: YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "query": "Compare features across all product lines",
    "agent_enabled": true,
    "knowledge_base_ids": [
      "kb-product-a",
      "kb-product-b",
      "kb-product-c"
    ]
  }'
```

### Pattern 2: Dynamic Retrieval Parameters

Override session defaults per query:

```json
{
  "query": "Critical security update details",
  "agent_enabled": false,
  "override_strategy": {
    "vector_threshold": 0.9,
    "embedding_top_k": 20,
    "rerank_top_k": 10
  }
}
```

### Pattern 3: Webhook Integration

For async processing with large documents:

```bash
# 1. Submit document with webhook URL
curl -X POST "http://localhost:8080/api/v1/knowledge-bases/kb-001/knowledge/file" \
  -H "X-API-Key: YOUR_API_KEY" \
  -F "file=@large-doc.pdf" \
  -F 'metadata={"webhook_url": "https://your-app.com/webhook/processing-complete"}'

# 2. Your webhook receives:
# POST https://your-app.com/webhook/processing-complete
# {
#   "knowledge_id": "knowledge-001",
#   "status": "completed",
#   "chunks_created": 150,
#   "processing_time_ms": 45000
# }
```

### Pattern 4: Streaming Response Processing

**Python Example:**
```python
import requests
import json

def query_rag_stream(session_id, query):
    url = f"http://localhost:8080/api/v1/knowledge-chat/{session_id}"
    headers = {
        "X-API-Key": "YOUR_API_KEY",
        "Content-Type": "application/json"
    }
    data = {"query": query}
    
    response = requests.post(url, headers=headers, json=data, stream=True)
    
    references = []
    answer_text = ""
    
    for line in response.iter_lines():
        if line:
            line = line.decode('utf-8')
            if line.startswith('data: '):
                event_data = json.loads(line[6:])
                
                if event_data['response_type'] == 'references':
                    references = event_data['knowledge_references']
                    print(f"Found {len(references)} relevant chunks")
                
                elif event_data['response_type'] == 'answer':
                    answer_text += event_data['content']
                    print(event_data['content'], end='', flush=True)
                    
                    if event_data['done']:
                        print("\n\nComplete!")
                        break
    
    return {
        "answer": answer_text,
        "references": references
    }
```

**Node.js Example:**
```javascript
const fetch = require('node-fetch');

async function queryRAGStream(sessionId, query) {
  const response = await fetch(
    `http://localhost:8080/api/v1/knowledge-chat/${sessionId}`,
    {
      method: 'POST',
      headers: {
        'X-API-Key': 'YOUR_API_KEY',
        'Content-Type': 'application/json'
      },
      body: JSON.stringify({ query })
    }
  );

  const reader = response.body;
  let answer = '';
  let references = [];

  for await (const chunk of reader) {
    const lines = chunk.toString().split('\n');
    
    for (const line of lines) {
      if (line.startsWith('data: ')) {
        const data = JSON.parse(line.slice(6));
        
        if (data.response_type === 'references') {
          references = data.knowledge_references;
        } else if (data.response_type === 'answer') {
          answer += data.content;
          process.stdout.write(data.content);
          
          if (data.done) return { answer, references };
        }
      }
    }
  }
}
```

### Pattern 5: Batch Document Processing

```python
import asyncio
import aiohttp

async def batch_upload_documents(kb_id, file_paths):
    async with aiohttp.ClientSession() as session:
        tasks = []
        for file_path in file_paths:
            task = upload_document(session, kb_id, file_path)
            tasks.append(task)
        
        results = await asyncio.gather(*tasks)
        return results

async def upload_document(session, kb_id, file_path):
    url = f"http://localhost:8080/api/v1/knowledge-bases/{kb_id}/knowledge/file"
    headers = {"X-API-Key": "YOUR_API_KEY"}
    
    with open(file_path, 'rb') as f:
        data = aiohttp.FormData()
        data.add_field('file', f)
        data.add_field('enable_multimodel', 'true')
        
        async with session.post(url, headers=headers, data=data) as resp:
            return await resp.json()

# Usage
files = ['doc1.pdf', 'doc2.pdf', 'doc3.pdf']
results = asyncio.run(batch_upload_documents('kb-001', files))
```

### Pattern 6: Incremental Knowledge Updates

```bash
# 1. Upload new version
NEW_DOC_ID=$(curl -X POST ".../knowledge/file" \
  -F "file=@manual-v2.pdf" | jq -r '.data.id')

# 2. Wait for processing
while [ "$(curl -s .../knowledge/$NEW_DOC_ID | jq -r '.data.parse_status')" != "completed" ]; do
  sleep 2
done

# 3. Delete old version
curl -X DELETE ".../knowledge/$OLD_DOC_ID"

# 4. Test retrieval
curl -X POST ".../knowledge-chat/$SESSION_ID" \
  -d '{"query": "What are the new features?"}'
```

---

## Error Handling & Best Practices

### Standard Error Response

```json
{
  "success": false,
  "error": {
    "code": 1001,
    "message": "Unauthorized",
    "details": "Invalid API key"
  }
}
```

### Common Error Codes

| Code | Name | Description | Solution |
|------|------|-------------|----------|
| 1000 | BadRequest | Invalid request format | Check request body schema |
| 1001 | Unauthorized | Invalid/missing API key | Verify API key |
| 1003 | NotFound | Resource not found | Check ID exists |
| 1006 | TooManyRequests | Rate limit exceeded | Implement backoff |
| 1007 | InternalServer | Server error | Retry or contact support |
| 2000 | TenantNotFound | Tenant not found | Check tenant setup |
| 2100 | AgentMissingModel | Agent config incomplete | Set thinking_model_id |

### Best Practices

#### 1. **Chunking Strategy**
```json
{
  "chunk_size": 1000,          // Optimal for most LLMs
  "chunk_overlap": 200,        // 20% overlap recommended
  "separators": [
    "\n\n",                    // Paragraph breaks
    "\n",                      // Line breaks
    ". ",                      // Sentences
    "。"                       // Chinese periods
  ]
}
```

#### 2. **Retrieval Tuning**

For **high precision** (fewer but more relevant results):
```json
{
  "embedding_top_k": 5,
  "vector_threshold": 0.85,
  "rerank_top_k": 2,
  "rerank_threshold": 0.9
}
```

For **high recall** (more comprehensive results):
```json
{
  "embedding_top_k": 20,
  "vector_threshold": 0.6,
  "rerank_top_k": 8,
  "rerank_threshold": 0.7
}
```

#### 3. **Rate Limiting**

Implement exponential backoff:
```python
import time

def api_call_with_retry(func, max_retries=5):
    for i in range(max_retries):
        try:
            return func()
        except RateLimitError:
            wait_time = (2 ** i) + random.random()
            time.sleep(wait_time)
    raise Exception("Max retries exceeded")
```

#### 4. **Session Management**

- Create separate sessions for different users/contexts
- Delete sessions when conversation ends to free resources
- Use session titles for better organization

#### 5. **Knowledge Base Organization**

**Recommended structure:**
```
kb-customer-docs/          # Customer-facing documentation
kb-internal-wiki/          # Internal knowledge base
kb-product-specs/          # Technical specifications
kb-support-tickets/        # Historical support data
```

#### 6. **Monitoring Processing Status**

```python
def wait_for_processing(knowledge_id, timeout=300):
    start = time.time()
    while time.time() - start < timeout:
        status = get_knowledge_status(knowledge_id)
        if status == 'completed':
            return True
        elif status == 'failed':
            raise Exception("Processing failed")
        time.sleep(2)
    raise TimeoutError("Processing timeout")
```

---

## Code Examples

### Complete Integration Example (Python)

```python
import requests
import json
import time

class WeKnoraRAGClient:
    def __init__(self, base_url, api_key):
        self.base_url = base_url
        self.headers = {
            "X-API-Key": api_key,
            "Content-Type": "application/json"
        }
    
    def create_knowledge_base(self, name, description, embedding_model_id, summary_model_id):
        """Step 1: Create knowledge base"""
        url = f"{self.base_url}/knowledge-bases"
        data = {
            "name": name,
            "description": description,
            "embedding_model_id": embedding_model_id,
            "summary_model_id": summary_model_id,
            "chunking_config": {
                "chunk_size": 1000,
                "chunk_overlap": 200,
                "enable_multimodal": True
            }
        }
        response = requests.post(url, headers=self.headers, json=data)
        return response.json()['data']['id']
    
    def upload_document(self, kb_id, file_path):
        """Step 2: Upload document"""
        url = f"{self.base_url}/knowledge-bases/{kb_id}/knowledge/file"
        headers = {"X-API-Key": self.headers["X-API-Key"]}
        
        with open(file_path, 'rb') as f:
            files = {'file': f}
            data = {'enable_multimodel': 'true'}
            response = requests.post(url, headers=headers, files=files, data=data)
        
        return response.json()['data']['id']
    
    def wait_for_processing(self, knowledge_id, timeout=300):
        """Step 3: Wait for processing"""
        url = f"{self.base_url}/knowledge/{knowledge_id}"
        start = time.time()
        
        while time.time() - start < timeout:
            response = requests.get(url, headers=self.headers)
            status = response.json()['data']['parse_status']
            
            if status == 'completed':
                return True
            elif status == 'failed':
                raise Exception("Processing failed")
            
            time.sleep(2)
        
        raise TimeoutError("Processing timeout")
    
    def create_session(self, kb_id, strategy_config=None):
        """Step 4: Create session"""
        url = f"{self.base_url}/sessions"
        
        default_strategy = {
            "max_rounds": 10,
            "vector_threshold": 0.7,
            "embedding_top_k": 10,
            "rerank_top_k": 5
        }
        
        data = {
            "knowledge_base_id": kb_id,
            "session_strategy": strategy_config or default_strategy
        }
        
        response = requests.post(url, headers=self.headers, json=data)
        return response.json()['data']['id']
    
    def query(self, session_id, question):
        """Step 5: Query with streaming"""
        url = f"{self.base_url}/knowledge-chat/{session_id}"
        data = {"query": question}
        
        response = requests.post(
            url, 
            headers=self.headers, 
            json=data, 
            stream=True
        )
        
        answer = ""
        references = []
        
        for line in response.iter_lines():
            if line:
                line = line.decode('utf-8')
                if line.startswith('data: '):
                    event = json.loads(line[6:])
                    
                    if event['response_type'] == 'references':
                        references = event.get('knowledge_references', [])
                    
                    elif event['response_type'] == 'answer':
                        answer += event['content']
                        
                        if event['done']:
                            break
        
        return {
            "answer": answer,
            "references": references
        }

# Usage Example
client = WeKnoraRAGClient(
    base_url="http://localhost:8080/api/v1",
    api_key="your-api-key"
)

# Setup
kb_id = client.create_knowledge_base(
    name="Product Docs",
    description="All product documentation",
    embedding_model_id="embedding-model-id",
    summary_model_id="llm-model-id"
)

doc_id = client.upload_document(kb_id, "./manual.pdf")
client.wait_for_processing(doc_id)

session_id = client.create_session(kb_id)

# Query
result = client.query(session_id, "How do I reset my password?")
print(f"Answer: {result['answer']}")
print(f"Sources: {len(result['references'])} documents")
```

### Go Integration Example

```go
package main

import (
    "bytes"
    "encoding/json"
    "fmt"
    "io"
    "mime/multipart"
    "net/http"
    "os"
)

type WeKnoraClient struct {
    BaseURL string
    APIKey  string
    Client  *http.Client
}

func NewWeKnoraClient(baseURL, apiKey string) *WeKnoraClient {
    return &WeKnoraClient{
        BaseURL: baseURL,
        APIKey:  apiKey,
        Client:  &http.Client{},
    }
}

func (c *WeKnoraClient) CreateKnowledgeBase(name, description string) (string, error) {
    url := fmt.Sprintf("%s/knowledge-bases", c.BaseURL)
    
    payload := map[string]interface{}{
        "name":        name,
        "description": description,
        "embedding_model_id": "your-embedding-model",
        "summary_model_id":   "your-llm-model",
    }
    
    body, _ := json.Marshal(payload)
    req, _ := http.NewRequest("POST", url, bytes.NewBuffer(body))
    req.Header.Set("X-API-Key", c.APIKey)
    req.Header.Set("Content-Type", "application/json")
    
    resp, err := c.Client.Do(req)
    if err != nil {
        return "", err
    }
    defer resp.Body.Close()
    
    var result map[string]interface{}
    json.NewDecoder(resp.Body).Decode(&result)
    
    return result["data"].(map[string]interface{})["id"].(string), nil
}

func (c *WeKnoraClient) UploadDocument(kbID, filePath string) (string, error) {
    url := fmt.Sprintf("%s/knowledge-bases/%s/knowledge/file", c.BaseURL, kbID)
    
    file, _ := os.Open(filePath)
    defer file.Close()
    
    body := &bytes.Buffer{}
    writer := multipart.NewWriter(body)
    part, _ := writer.CreateFormFile("file", filePath)
    io.Copy(part, file)
    writer.WriteField("enable_multimodel", "true")
    writer.Close()
    
    req, _ := http.NewRequest("POST", url, body)
    req.Header.Set("X-API-Key", c.APIKey)
    req.Header.Set("Content-Type", writer.FormDataContentType())
    
    resp, err := c.Client.Do(req)
    if err != nil {
        return "", err
    }
    defer resp.Body.Close()
    
    var result map[string]interface{}
    json.NewDecoder(resp.Body).Decode(&result)
    
    return result["data"].(map[string]interface{})["id"].(string), nil
}

func (c *WeKnoraClient) Query(sessionID, question string) (string, error) {
    url := fmt.Sprintf("%s/knowledge-chat/%s", c.BaseURL, sessionID)
    
    payload := map[string]string{"query": question}
    body, _ := json.Marshal(payload)
    
    req, _ := http.NewRequest("POST", url, bytes.NewBuffer(body))
    req.Header.Set("X-API-Key", c.APIKey)
    req.Header.Set("Content-Type", "application/json")
    
    resp, err := c.Client.Do(req)
    if err != nil {
        return "", err
    }
    defer resp.Body.Close()
    
    // Process SSE stream
    answer := ""
    // SSE parsing logic here...
    
    return answer, nil
}
```

---

## Agent Mode Deep Dive

### What is Agent Mode?

Agent Mode is WeKnora's advanced intelligent reasoning system based on the **ReAct (Reasoning + Acting) framework**. Unlike normal RAG mode which performs simple retrieval-then-answer, Agent Mode enables:

- **Multi-step reasoning**: Breaks down complex tasks into actionable steps
- **Tool usage**: Calls external tools (knowledge retrieval, web search, MCP services, etc.)
- **Self-reflection**: Evaluates its own responses for quality and accuracy
- **Iterative problem-solving**: Performs multiple reasoning cycles until task completion

**Architecture Comparison:**

```
Normal RAG Mode:
User Query → Retrieve Docs → Generate Answer → Return

Agent Mode (ReAct):
User Query → Think (Plan) → Act (Use Tool) → Observe (Result) 
    ↓                                                    ↑
    ← ← ← ← ← Reflect & Iterate ← ← ← ← ← ← ← ← ← ← ← ┘
    ↓
Final Answer → Return
```

### Why Agent Mode is Disabled by Default

In default deployment, Agent Mode is **NOT READY** because it requires specific configuration:

**Required Components:**
1. ✅ **LLM Model with Function Calling** - Agent needs a model that supports tool calling
2. ✅ **ReRank Model** - For intelligent result prioritization
3. ✅ **Allowed Tools Configuration** - At least one tool must be enabled

**Why these requirements?**
- **Function Calling**: Agent needs to understand when and how to call tools (knowledge_search, web_search, etc.)
- **ReRank Model**: Ensures retrieved information is properly scored and ranked
- **Tools**: Agent needs at least one capability beyond basic conversation

### How to Enable Agent Mode

#### Step 1: Configure Models

**A. Add a Function-Calling Capable LLM**

Agent mode requires models that support function calling (tool use). Recommended models:

- **DeepSeek v3**: `deepseek-chat` or `deepseek-v3.1-terminus`
- **OpenAI**: `gpt-4`, `gpt-4-turbo`, `gpt-3.5-turbo`
- **Qwen**: `qwen-turbo`, `qwen-plus`
- **Claude**: `claude-3-opus`, `claude-3-sonnet`

**Via UI:**
1. Navigate to: **Settings → Models**
2. Click **Add Model**
3. Configure:
   - **Name**: `DeepSeek V3`
   - **Type**: `KnowledgeQA` (Chat/Summary Model)
   - **Source**: `remote`
   - **Parameters**:
     ```json
     {
       "base_url": "https://api.deepseek.com/v1",
       "api_key": "your-api-key",
       "model_name": "deepseek-chat"
     }
     ```
4. Save the model

**Via API:**
```bash
curl -X POST "http://localhost:8080/api/v1/models" \
  -H "X-API-Key: YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "DeepSeek V3 Agent",
    "type": "KnowledgeQA",
    "source": "remote",
    "description": "Function-calling model for Agent mode",
    "parameters": {
      "base_url": "https://api.deepseek.com/v1",
      "api_key": "sk-your-deepseek-key",
      "model_name": "deepseek-chat",
      "supports_function_calling": true
    }
  }'
```

**B. Add a ReRank Model**

```bash
curl -X POST "http://localhost:8080/api/v1/models" \
  -H "X-API-Key: YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "BGE Reranker",
    "type": "Rerank",
    "source": "remote",
    "description": "Rerank model for result scoring",
    "parameters": {
      "base_url": "http://your-rerank-service:8000",
      "model_name": "bge-reranker-v2-m3"
    }
  }'
```

#### Step 2: Configure Agent Settings

**Via UI:**
1. Navigate to: **Settings → Conversation Strategy → Agent Mode**
2. Configure:
   - **Thinking Model**: Select your function-calling LLM
   - **ReRank Model**: Select your rerank model
   - **Allowed Tools**: Enable at least one tool:
     - `thinking` - Basic reasoning
     - `knowledge_search` - Search knowledge bases
     - `web_search` - Web search capability
     - `todo_write` - Task planning
     - `grep_chunks` - Chunk filtering
     - `list_knowledge_chunks` - List document chunks
     - `query_knowledge_graph` - Graph queries
     - `get_document_info` - Document metadata
3. **Max Iterations**: Set to 10-50 (higher = more complex reasoning)
4. **Reflection Enabled**: Toggle ON for self-evaluation
5. Save configuration

**Via API (during session creation):**
```bash
curl -X POST "http://localhost:8080/api/v1/sessions" \
  -H "X-API-Key: YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "knowledge_base_id": "kb-00000001",
    "session_strategy": {
      "max_rounds": 10,
      "vector_threshold": 0.7,
      "summary_model_id": "your-function-calling-model-id",
      "rerank_model_id": "your-rerank-model-id"
    },
    "agent_config": {
      "allowed_tools": [
        "thinking",
        "knowledge_search",
        "web_search",
        "todo_write"
      ],
      "knowledge_bases": ["kb-00000001"],
      "max_iterations": 20,
      "reflection_enabled": true,
      "web_search_enabled": true,
      "web_search_max_results": 5,
      "temperature": 0.7
    }
  }'
```

#### Step 3: Verify Agent is Ready

**Check via UI:**
1. Go to **Settings → Conversation Strategy → Agent Mode**
2. Look for **Agent Status** indicator:
   - 🟢 **Ready** - Agent is configured and available
   - 🔴 **Not Ready** - Missing configuration (shows what's needed)

**Check via API:**
```bash
# Get tenant configuration
curl -X GET "http://localhost:8080/api/v1/tenant" \
  -H "X-API-Key: YOUR_API_KEY"

# Response includes agent_config status
{
  "data": {
    "agent_config": {
      "allowed_tools": ["thinking", "knowledge_search"],
      "max_iterations": 20,
      "reflection_enabled": true
    },
    "conversation_config": {
      "summary_model_id": "model-with-function-calling",
      "rerank_model_id": "rerank-model-id"
    }
  }
}
```

#### Step 4: Use Agent Mode

**Via Chat UI:**
1. In the chat interface, look for mode toggle switch
2. Switch from "Normal Mode" to "Agent Mode"
3. You'll see: **🤖 Agent Mode - ReAct reasoning framework with multi-step thinking**
4. Ask your question - Agent will show thinking process, tool calls, and final answer

**Via API:**
```bash
curl -X POST "http://localhost:8080/api/v1/agent-chat/SESSION_ID" \
  -H "X-API-Key: YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "query": "Search our documentation for API authentication methods and compare with industry standards",
    "agent_enabled": true,
    "web_search_enabled": true,
    "knowledge_base_ids": ["kb-00000001"]
  }'
```

### Agent Mode Response Flow

When you query in Agent Mode, you'll receive a **Server-Sent Event (SSE)** stream with these event types:

#### 1. **Thinking Phase**
```json
{
  "response_type": "thinking",
  "content": "I need to search the documentation for authentication methods, then compare with web results",
  "iteration": 0,
  "done": false
}
```

#### 2. **Tool Call Phase**
```json
{
  "response_type": "tool_call",
  "data": {
    "tool_name": "knowledge_search",
    "arguments": {
      "query": "API authentication methods",
      "knowledge_base_ids": ["kb-00000001"]
    }
  }
}
```

#### 3. **Tool Result Phase**
```json
{
  "response_type": "tool_result",
  "content": "Found 3 documents about OAuth 2.0, API keys, and JWT tokens..."
}
```

#### 4. **References Phase**
```json
{
  "response_type": "references",
  "knowledge_references": [
    {
      "id": "chunk-001",
      "content": "We support OAuth 2.0 and API key authentication...",
      "score": 0.95
    }
  ]
}
```

#### 5. **Answer Phase** (Streamed)
```json
{
  "response_type": "answer",
  "content": "Based on the documentation and web search,",
  "done": false
}
```

#### 6. **Reflection Phase** (Optional)
```json
{
  "response_type": "reflection",
  "content": "The answer covers all authentication methods and includes industry comparison. Quality: High."
}
```

#### 7. **Completion**
```json
{
  "response_type": "answer",
  "content": "",
  "done": true
}
```

### Agent Tools Reference

| Tool Name | Purpose | Required Config |
|-----------|---------|-----------------|
| `thinking` | Basic reasoning and planning | Always available |
| `knowledge_search` | Search in knowledge bases | Knowledge base ID |
| `web_search` | Search the internet | Web search engine configured |
| `todo_write` | Create task lists | Always available |
| `grep_chunks` | Filter document chunks | Knowledge base |
| `list_knowledge_chunks` | List all chunks in document | Knowledge base |
| `query_knowledge_graph` | Query knowledge graph | KG enabled in KB |
| `get_document_info` | Get document metadata | Knowledge base |
| `database_query` | Query structured data | Database connection |
| **MCP Tools** | External tool integration | MCP services configured |

### MCP (Model Context Protocol) Integration

Agent Mode can be extended with external tools via MCP:

**Enable MCP Tools:**
1. Navigate to: **Settings → MCP Services**
2. Add a new MCP service:
   - **Name**: "Calculator Service"
   - **Transport**: SSE/HTTP/Stdio
   - **URL/Command**: Connection details
3. In Agent settings, set:
   - **MCP Selection Mode**: `all` or `selected`
   - **MCP Services**: Select which services to enable

**In API:**
```json
{
  "agent_config": {
    "allowed_tools": ["thinking", "knowledge_search"],
    "mcp_service_ids": ["calculator", "python_executor"],
    "max_iterations": 20
  }
}
```

### Advanced Agent Configuration

#### Custom System Prompts

Override default agent behavior:

```json
{
  "agent_config": {
    "use_custom_system_prompt": true,
    "system_prompt_web_enabled": "You are a research assistant. Always verify facts with web search...",
    "system_prompt_web_disabled": "You are a documentation expert. Answer based on knowledge base only..."
  }
}
```

#### Temperature Control

Adjust creativity vs. consistency:

```json
{
  "agent_config": {
    "temperature": 0.3  // Lower = more deterministic (0.1-0.3)
                       // Higher = more creative (0.7-1.0)
  }
}
```

#### Iteration Limits

Control how many reasoning steps:

```json
{
  "agent_config": {
    "max_iterations": 10   // Simple tasks
    "max_iterations": 30   // Complex analysis
    "max_iterations": 50   // Research tasks
  }
}
```

### Troubleshooting Agent Mode

#### Error: "Agent not ready"

**Symptom**: UI shows "Not Ready" or API returns error
**Cause**: Missing required configuration
**Solution**: Check the error message for specifics:

```json
{
  "error": {
    "code": 2100,
    "message": "Agent configuration incomplete",
    "details": "Missing: Thinking model, Rerank model, Allowed tools"
  }
}
```

Fix by adding the missing components in Settings.

#### Error: "Function calling not supported"

**Symptom**: Agent tries to call tools but fails
**Cause**: Model doesn't support function calling
**Solution**: Switch to a compatible model:
- ✅ DeepSeek, GPT-4, Claude 3, Qwen
- ❌ Base models without function calling

#### Agent loops infinitely

**Symptom**: Agent keeps thinking without finishing
**Cause**: `max_iterations` too high or unclear task
**Solution**: 
1. Reduce `max_iterations` to 10-20
2. Make queries more specific
3. Enable `reflection_enabled` for self-correction

#### Poor quality responses

**Symptom**: Agent gives incorrect or incomplete answers
**Cause**: Wrong model, tools, or temperature
**Solution**:
1. Use better thinking model (GPT-4, DeepSeek v3)
2. Lower temperature to 0.3-0.5
3. Enable web search for current information
4. Add more relevant tools

### Agent Mode Best Practices

1. **Start Simple**: Begin with basic tools (`thinking`, `knowledge_search`)
2. **Gradual Expansion**: Add tools as needed (web search, MCP tools)
3. **Monitor Iterations**: Watch iteration count - optimize if too high
4. **Use Reflection**: Enable for important tasks requiring accuracy
5. **Temperature Tuning**: 0.3 for facts, 0.7 for creative tasks
6. **Prompt Engineering**: Custom system prompts for domain-specific behavior
7. **Cost Awareness**: More iterations = more API calls = higher cost
8. **Cache Results**: Store common queries to reduce redundant agent calls

---

## Additional Resources

- **Swagger API Documentation**: `http://your-host:8080/swagger/index.html`
- **Client SDK**: See `/client` directory for Go client library
- **MCP Server**: See `/mcp-server` for Model Context Protocol integration
- **Examples**: See `/docs/api/` for more detailed endpoint documentation
- **Agent Configuration**: See `/docs/MCP功能使用说明.md` for MCP setup

---

## Support & Troubleshooting

### Common Issues

**Issue**: "Processing stuck at 'processing' status"
- **Solution**: Check docreader service logs, ensure sufficient memory

**Issue**: "No relevant results returned"
- **Solution**: Lower `vector_threshold`, increase `embedding_top_k`

**Issue**: "Slow query response"
- **Solution**: Reduce `embedding_top_k`, enable reranking, optimize chunk size

**Issue**: "API key unauthorized"
- **Solution**: Verify API key format, check tenant association

### Getting Help

- **GitHub Issues**: https://github.com/Tencent/WeKnora/issues
- **Documentation**: https://weknora.weixin.qq.com
- **API Reference**: Check `/docs/api/` directory

---

## Version Compatibility

This guide is compatible with **WeKnora v0.2.5+**

For earlier versions, some Agent mode features may not be available.

---

**Last Updated**: January 1, 2026  
**License**: MIT  
**Maintainer**: Tencent WeKnora Team
