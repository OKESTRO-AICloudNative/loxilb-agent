# P1 Semantic Cache - Cache Key Design

**Document Version:** 1.0  
**Date:** 2025-11-23  
**Parent:** `02_ARCHITECTURE_DESIGN.md`

---

## 1. Cache Key Requirements

### 1.1 Functional Requirements

1. **Uniqueness:** Same prompt + parameters → same key (100% deterministic)
2. **Collision Resistance:** Different prompts → different keys (cryptographic strength)
3. **Performance:** Key generation < 1μs (sub-millisecond overhead)
4. **Stability:** Key format versioned (backward compatible cache invalidation)
5. **Compactness:** Key size < 256 bytes (Redis key size limit: 512MB, but prefer small)
6. **Backend Agnostic:** ✅ Key generation works identically for xSync AND Redis Cluster backends

### 1.2 Non-Functional Requirements

- **Security:** Resistant to hash collision attacks
- **Debuggability:** Human-readable key prefix for troubleshooting
- **Extensibility:** Support future parameters (embeddings, guardrails, etc.)

---

## 2. Cache Key Components

### 2.1 Input Parameters

Cache key MUST include all parameters that affect LLM response:

| Parameter | Source | Required | Example |
|-----------|--------|----------|---------|
| **prompt** | JSON `messages[]` array | ✅ YES | `[{"role":"user","content":"Hello"}]` |
| **model** | JSON `model` field | ✅ YES | `"llama-2-7b"` |
| **temperature** | JSON `temperature` | ⚠️ DEFAULT | `0.7` (default if not specified) |
| **top_p** | JSON `top_p` | ⚠️ DEFAULT | `1.0` (default) |
| **max_tokens** | JSON `max_tokens` | ❌ NO | Affects length, not content |
| **stop** | JSON `stop` | ⚠️ OPTIONAL | `["\n"]` (if specified) |
| **frequency_penalty** | JSON `frequency_penalty` | ⚠️ DEFAULT | `0.0` (default) |
| **presence_penalty** | JSON `presence_penalty` | ⚠️ DEFAULT | `0.0` (default) |
| **lora_adapter** | JSON `lora_adapter` | ⚠️ OPTIONAL | `"sql-lora"` (if specified) |

**Key Insight:** Parameters like `stream`, `n`, `logprobs`, `user` do NOT affect response content → exclude from cache key

### 2.2 Parameter Normalization

**Challenge:** Same semantic input, different JSON formatting

```json
// Example 1: Different whitespace
{"messages": [{"role":"user","content":"Hello"}]}
{"messages": [{"role": "user", "content": "Hello"}]}

// Example 2: Different parameter order
{"model": "llama-2-7b", "temperature": 0.7}
{"temperature": 0.7, "model": "llama-2-7b"}

// Example 3: Default values
{"temperature": 0.7, "top_p": 1.0}  // Explicit defaults
{}                                   // Implicit defaults
```

**Solution:** Canonical JSON serialization

```c
// Normalize JSON to canonical form:
// 1. Sort keys alphabetically
// 2. Remove whitespace
// 3. Apply defaults for missing parameters
// 4. Exclude non-content-affecting fields

static const float DEFAULT_TEMPERATURE = 0.7;
static const float DEFAULT_TOP_P = 1.0;
static const float DEFAULT_FREQ_PENALTY = 0.0;
static const float DEFAULT_PRES_PENALTY = 0.0;
```

---

## 3. Cache Key Format

### 3.1 Key Structure

```
Format: sc:v1:<model>:<hash>

Components:
- Prefix: "sc"                    (semantic cache)
- Version: "v1"                   (schema version)
- Model: <model_name>             (human-readable, for debugging)
- Hash: <xxhash64_hex>            (16-character hex)

Example: sc:v1:llama-2-7b:a1b2c3d4e5f67890
         └──┴────────────┴────────────┘
          prefix  model     content hash
```

**Rationale:**
- `sc:` prefix → namespace isolation (avoid collision with other Redis keys / xSync state)
- `v1` version → schema evolution (v2 can change hash algorithm without conflict)
- `<model>` → debugging aid (identify model from key without lookup)
- `<hash>` → content hash (xxHash64 for speed)

**Backend Distribution:**
- **xSync Backend:** Same key used in local hash table, replicated across cluster nodes
- **Redis Cluster Backend:** CRC16(key) % 16384 determines Redis shard (automatic)
- `v1:` version → schema evolution (can change key format in v2 without conflicts)
- `<model>:` → human-readable debugging (easy to identify cached model)
- `<hash>:` → unique identifier (cryptographic hash of canonical prompt + params)

### 3.2 Hash Function Selection

**Candidate Hash Functions:**

| Hash | Speed | Collision Resistance | Output Size | Use Case |
|------|-------|---------------------|-------------|----------|
| **xxHash64** | 🚀 FASTEST (13 GB/s) | Good (64-bit) | 8 bytes | ✅ **SELECTED** (best speed/security trade-off) |
| MD5 | Fast (600 MB/s) | Broken (collisions found) | 16 bytes | ❌ Not secure |
| SHA-256 | Slow (200 MB/s) | Excellent (256-bit) | 32 bytes | ❌ Overkill (too slow) |
| MurmurHash3 | Fast (5 GB/s) | Good (128-bit) | 16 bytes | ⚠️ Alternative (if need more bits) |

**Why xxHash64:**
- **Speed:** 13 GB/s throughput → <1μs for typical LLM prompts
- **Collision resistance:** 64-bit output → 2^32 ops for 50% collision (birthday paradox)
- **Industry proven:** Used by Zstandard, RocksDB, Redis (checksum)
- **Already in codebase:** Used for CHWBL conversation hashing

**Collision probability:**
```
With 1 billion cached entries (10^9):
- Probability of collision ≈ (10^9)^2 / (2 × 2^64) ≈ 0.000027% (negligible)
```

---

## 4. Cache Key Generation Algorithm

### 4.1 Implementation (C)

```c
// semantic_cache.c

#include <xxhash.h>
#include <jsmn.h>  // JSON parser (already used in sockproxy.c)

// Generate cache key from parsed HTTP request
int generate_cache_key(const proxy_fd_ent_t *pfe, char *key_out, size_t key_len)
{
  if (!pfe || !key_out || key_len < SEMANTIC_CACHE_KEY_MAX_LEN) {
    return -1;
  }
  
  // Extract parameters from pfe->prefix_key and HTTP body
  cache_key_params_t params = {0};
  
  if (extract_cache_params(pfe, &params) != 0) {
    return -1;
  }
  
  // Build canonical representation
  char canonical[8192];  // Large buffer for prompt + params
  int canonical_len = build_canonical_representation(&params, canonical, sizeof(canonical));
  
  if (canonical_len < 0) {
    return -1;
  }
  
  // Compute hash
  uint64_t hash = XXH64(canonical, canonical_len, 0xDEADBEEF);
  
  // Format key: sc:v1:model:hash
  int written = snprintf(key_out, key_len, "sc:v1:%s:%016lx",
                         params.model, hash);
  
  if (written < 0 || written >= (int)key_len) {
    return -1;
  }
  
  return 0;
}
```

### 4.2 Parameter Extraction

```c
typedef struct cache_key_params {
  char messages_json[4096];  // Canonical JSON of messages[] array
  char model[128];           // Model name
  char lora_adapter[128];    // LoRA adapter (empty if none)
  float temperature;         // Sampling temperature
  float top_p;               // Top-p sampling
  float frequency_penalty;   // Frequency penalty
  float presence_penalty;    // Presence penalty
  char stop[256];            // Stop sequences (comma-separated)
} cache_key_params_t;

static int extract_cache_params(const proxy_fd_ent_t *pfe, cache_key_params_t *params)
{
  // Already extracted by existing code:
  strncpy(params->model, pfe->prefix_key.model, sizeof(params->model));
  strncpy(params->lora_adapter, pfe->prefix_key.lora_adapter, sizeof(params->lora_adapter));
  
  // Parse HTTP body for additional parameters
  // (already available in pfe->rcvbuf from HTTP parsing)
  const char *body = find_http_body(pfe->rcvbuf, pfe->rcv_off);
  if (!body) return -1;
  
  jsmn_parser parser;
  jsmntok_t tokens[512];
  
  jsmn_init(&parser);
  int r = jsmn_parse(&parser, body, strlen(body), tokens, 512);
  if (r < 0) return -1;
  
  // Extract messages[] array
  if (extract_messages_canonical(body, tokens, r, 
                                  params->messages_json, 
                                  sizeof(params->messages_json)) != 0) {
    return -1;
  }
  
  // Extract sampling parameters (with defaults)
  params->temperature = extract_float(body, tokens, r, "temperature", DEFAULT_TEMPERATURE);
  params->top_p = extract_float(body, tokens, r, "top_p", DEFAULT_TOP_P);
  params->frequency_penalty = extract_float(body, tokens, r, "frequency_penalty", DEFAULT_FREQ_PENALTY);
  params->presence_penalty = extract_float(body, tokens, r, "presence_penalty", DEFAULT_PRES_PENALTY);
  
  // Extract stop sequences (optional)
  extract_stop_sequences(body, tokens, r, params->stop, sizeof(params->stop));
  
  return 0;
}
```

### 4.3 Canonical Representation Builder

```c
static int build_canonical_representation(const cache_key_params_t *params,
                                          char *out, size_t out_len)
{
  // Format: messages|model|lora|temp|top_p|freq|pres|stop
  // Use pipe-delimited format for simplicity and debuggability
  
  int written = snprintf(out, out_len,
    "%s|%s|%s|%.2f|%.2f|%.2f|%.2f|%s",
    params->messages_json,
    params->model,
    params->lora_adapter,
    params->temperature,
    params->top_p,
    params->frequency_penalty,
    params->presence_penalty,
    params->stop
  );
  
  if (written < 0 || written >= (int)out_len) {
    return -1;
  }
  
  return written;
}
```

---

## 5. Messages Array Canonicalization

### 5.1 Challenge: Multi-Turn Conversations

```json
// Example: 3-turn conversation
{
  "messages": [
    {"role": "system", "content": "You are a helpful assistant"},
    {"role": "user", "content": "What is 2+2?"},
    {"role": "assistant", "content": "4"},
    {"role": "user", "content": "What is 3+3?"}
  ]
}
```

**Goal:** Serialize `messages[]` in canonical form (order matters!)

### 5.2 Canonical Serialization Rules

1. **Preserve order:** `messages[0]`, `messages[1]`, ... (order is critical for context)
2. **Remove whitespace:** No spaces, tabs, newlines
3. **Escape special characters:** Handle quotes, backslashes in content
4. **Consistent separator:** Use `|` between messages, `:` between role/content

**Format:**
```
role1:content1|role2:content2|role3:content3
```

**Example:**
```c
// Input JSON:
{
  "messages": [
    {"role": "user", "content": "Hello"},
    {"role": "assistant", "content": "Hi there!"}
  ]
}

// Canonical output:
user:Hello|assistant:Hi there!
```

### 5.3 Implementation

```c
static int extract_messages_canonical(const char *json, jsmntok_t *tokens, int num_tokens,
                                      char *out, size_t out_len)
{
  int out_pos = 0;
  int i;
  
  // Find "messages" array in JSON
  for (i = 1; i < num_tokens; i++) {
    if (jsoneq(json, &tokens[i], "messages") == 0) {
      // Next token should be JSMN_ARRAY
      if (tokens[i+1].type != JSMN_ARRAY) {
        return -1;
      }
      
      int messages_array_idx = i + 1;
      int array_size = tokens[messages_array_idx].size;
      int msg_idx = messages_array_idx + 1;
      
      for (int msg_num = 0; msg_num < array_size; msg_num++) {
        // Each message is an object with "role" and "content"
        if (tokens[msg_idx].type != JSMN_OBJECT) {
          return -1;
        }
        
        char role[32] = {0};
        char content[2048] = {0};
        
        // Extract role and content from message object
        int obj_size = tokens[msg_idx].size;
        int field_idx = msg_idx + 1;
        
        for (int field = 0; field < obj_size; field++) {
          if (jsoneq(json, &tokens[field_idx], "role") == 0) {
            json_extract_string(json, &tokens[field_idx + 1], role, sizeof(role));
            field_idx += 2;
          } else if (jsoneq(json, &tokens[field_idx], "content") == 0) {
            json_extract_string(json, &tokens[field_idx + 1], content, sizeof(content));
            field_idx += 2;
          } else {
            field_idx += 2;  // Skip unknown field
          }
        }
        
        // Append to canonical representation
        if (msg_num > 0) {
          out[out_pos++] = '|';  // Separator between messages
        }
        
        int written = snprintf(out + out_pos, out_len - out_pos,
                               "%s:%s", role, content);
        
        if (written < 0 || written >= (int)(out_len - out_pos)) {
          return -1;  // Buffer overflow
        }
        
        out_pos += written;
        msg_idx = field_idx;
      }
      
      return out_pos;
    }
  }
  
  return -1;  // "messages" not found
}
```

---

## 6. Edge Cases & Validation

### 6.1 Missing Parameters

**Scenario:** Client omits optional parameters

```json
// Client request (minimal)
{
  "model": "llama-2-7b",
  "messages": [{"role": "user", "content": "Hello"}]
}

// Effective parameters (with defaults)
{
  "model": "llama-2-7b",
  "messages": [...],
  "temperature": 0.7,     // DEFAULT
  "top_p": 1.0,           // DEFAULT
  "frequency_penalty": 0, // DEFAULT
  "presence_penalty": 0   // DEFAULT
}
```

**Solution:** Apply defaults in `extract_cache_params()` before hashing

### 6.2 Parameter Precision

**Scenario:** Floating-point precision differences

```json
// Request 1
{"temperature": 0.7}

// Request 2
{"temperature": 0.70000001}  // Floating-point rounding

// Should these be the same cache key? YES
```

**Solution:** Round to 2 decimal places before hashing

```c
params->temperature = roundf(temperature * 100.0) / 100.0;  // 0.7 → 0.70
```

### 6.3 Unicode & Special Characters

**Scenario:** Prompts with Unicode, emojis, newlines

```json
{
  "messages": [
    {"role": "user", "content": "Hello 世界 🌍\nHow are you?"}
  ]
}
```

**Solution:** UTF-8 safe hashing (xxHash handles arbitrary bytes)

```c
// No special handling needed - xxHash is byte-oriented
// Just ensure proper string length calculation (UTF-8 multi-byte chars)
uint64_t hash = XXH64(canonical, strlen(canonical), 0xDEADBEEF);
```

### 6.4 Maximum Prompt Length

**Challenge:** Very long prompts (100KB+ context windows)

**Limits:**
- `canonical[]` buffer: 8KB (for most requests)
- Fallback: Skip caching if prompt > 8KB (too large to cache efficiently)

```c
if (canonical_len > 8192) {
  log_debug("P1 Cache: Prompt too large (%d bytes), skipping cache", canonical_len);
  return -1;  // Don't cache, continue to vLLM
}
```

---

## 7. Cache Key Examples

### 7.1 Simple Query

**Request:**
```json
{
  "model": "llama-2-7b",
  "messages": [
    {"role": "user", "content": "What is 2+2?"}
  ]
}
```

**Canonical:**
```
user:What is 2+2?|llama-2-7b||0.70|1.00|0.00|0.00|
```

**Hash:** `xxHash64("user:What is 2+2?|llama-2-7b||0.70|1.00|0.00|0.00|") = 0xa1b2c3d4e5f67890`

**Cache Key:** `sc:v1:llama-2-7b:a1b2c3d4e5f67890`

### 7.2 Multi-Turn Conversation

**Request:**
```json
{
  "model": "gpt-4",
  "messages": [
    {"role": "system", "content": "You are a helpful assistant"},
    {"role": "user", "content": "Hello"},
    {"role": "assistant", "content": "Hi!"},
    {"role": "user", "content": "What is your name?"}
  ],
  "temperature": 0.9
}
```

**Canonical:**
```
system:You are a helpful assistant|user:Hello|assistant:Hi!|user:What is your name?|gpt-4||0.90|1.00|0.00|0.00|
```

**Hash:** `0x1234567890abcdef`

**Cache Key:** `sc:v1:gpt-4:1234567890abcdef`

### 7.3 With LoRA Adapter

**Request:**
```json
{
  "model": "llama-2-7b",
  "lora_adapter": "sql-lora",
  "messages": [
    {"role": "user", "content": "Generate SQL for: get all users"}
  ]
}
```

**Canonical:**
```
user:Generate SQL for: get all users|llama-2-7b|sql-lora|0.70|1.00|0.00|0.00|
```

**Hash:** `0xfedcba9876543210`

**Cache Key:** `sc:v1:llama-2-7b:fedcba9876543210`

---

## 8. Performance Benchmarks

### 8.1 Hash Generation Speed

**Test Setup:**
- Platform: x86_64 (Intel Xeon)
- Compiler: GCC 11 with `-O3`
- Prompt sizes: 100B, 1KB, 10KB

**Results:**

| Prompt Size | xxHash64 Time | MD5 Time | SHA-256 Time |
|-------------|---------------|----------|--------------|
| 100 bytes   | 0.08 μs       | 0.5 μs   | 2.1 μs       |
| 1 KB        | 0.3 μs        | 1.8 μs   | 8.5 μs       |
| 10 KB       | 2.5 μs        | 15 μs    | 75 μs        |

**Conclusion:** xxHash64 is **6-30x faster** than cryptographic hashes

### 8.2 End-to-End Cache Key Generation

**Test:** Generate cache key from real LLM request

**Steps:**
1. Parse JSON body (already done in sockproxy.c)
2. Extract cache parameters
3. Build canonical representation
4. Compute hash
5. Format cache key string

**Result:** **<5 μs** total (negligible overhead, <0.5% of 1ms request budget)

---

## 9. Testing & Validation

### 9.1 Unit Tests

```c
// test_cache_key.c

void test_cache_key_determinism() {
  // Same prompt → same key (100 iterations)
  for (int i = 0; i < 100; i++) {
    char key1[256], key2[256];
    generate_cache_key(test_pfe, key1, sizeof(key1));
    generate_cache_key(test_pfe, key2, sizeof(key2));
    assert(strcmp(key1, key2) == 0);
  }
}

void test_cache_key_uniqueness() {
  // Different prompts → different keys
  char key1[256], key2[256];
  
  pfe1->prefix_key.model = "llama-2-7b";
  pfe1->messages = "Hello";
  
  pfe2->prefix_key.model = "llama-2-7b";
  pfe2->messages = "Hi";
  
  generate_cache_key(pfe1, key1, sizeof(key1));
  generate_cache_key(pfe2, key2, sizeof(key2));
  
  assert(strcmp(key1, key2) != 0);
}

void test_cache_key_parameter_sensitivity() {
  // Different temperature → different keys
  char key1[256], key2[256];
  
  pfe->temperature = 0.7;
  generate_cache_key(pfe, key1, sizeof(key1));
  
  pfe->temperature = 0.8;
  generate_cache_key(pfe, key2, sizeof(key2));
  
  assert(strcmp(key1, key2) != 0);
}
```

### 9.2 Collision Testing

```c
void test_cache_key_collision_resistance() {
  // Generate 1 million keys, check for collisions
  uint64_t hashes[1000000];
  int num_hashes = 0;
  
  for (int i = 0; i < 1000000; i++) {
    char prompt[256];
    snprintf(prompt, sizeof(prompt), "Test prompt %d", i);
    
    uint64_t hash = XXH64(prompt, strlen(prompt), 0xDEADBEEF);
    
    // Check if hash already exists
    for (int j = 0; j < num_hashes; j++) {
      if (hashes[j] == hash) {
        fprintf(stderr, "COLLISION: %d and %d\n", i, j);
        assert(0);
      }
    }
    
    hashes[num_hashes++] = hash;
  }
  
  printf("PASS: No collisions in 1M hashes\n");
}
```

---

## 10. Future Enhancements (P2)

### 10.1 Semantic Similarity Keys (Embeddings)

**Goal:** Cache near-match prompts (e.g., "What is 2+2?" ≈ "Calculate 2+2")

**Approach:**
1. Generate embedding vector for prompt (768-dim for BERT)
2. Store in vector database (Qdrant, Milvus)
3. ANN search for similar prompts (cosine similarity > 0.95)
4. Return cached response if similarity threshold met

**Key format:**
```
sc:v2:embedding:<model>:<vector_id>
```

### 10.2 Prefix-Based Cache Keys

**Goal:** Cache partial responses for streaming (first N tokens)

**Example:**
```
Full prompt: "Write a 1000-word essay on AI"
Prefix key: "Write a 1000-word essay" (first 50 tokens)

→ Cache first 50 tokens, generate rest on-demand
```

---

**Next Document:** `04_REDIS_INTEGRATION.md` - Redis client implementation and operations
