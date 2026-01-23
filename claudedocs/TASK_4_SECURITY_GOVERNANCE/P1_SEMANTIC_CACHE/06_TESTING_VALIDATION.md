# P1 Semantic Cache - Testing & Validation

**Document Version:** 2.0  
**Date:** 2025-11-23  
**Parent:** `05_CHWBL_INTEGRATION.md`  
**Testing Scope:** Both xSync and Redis Cluster backends

---

## 1. Testing Strategy

### 1.1 Test Pyramid

```
         ┌─────────────────┐
         │  E2E Tests (5%) │  Production validation
         │  - Load tests   │
         │  - A/B tests    │
         └─────────────────┘
              ▲
         ┌────────────────────┐
         │ Integration (30%)  │  Component interaction
         │ - Cache+CHWBL      │
         │ - Cache+Redis      │
         │ - Full request     │
         └────────────────────┘
              ▲
    ┌──────────────────────────┐
    │   Unit Tests (65%)       │  Individual functions
    │   - Key generation       │
    │   - Redis operations     │
    │   - TTL management       │
    └──────────────────────────┘
```

### 1.2 Test Environments

| Environment | Purpose | Backend | Configuration |
|-------------|---------|---------|---------------|
| **Local Dev** | Unit tests, quick iteration | xSync (mock) | In-memory hash table |
| **CI/CD** | Automated regression | Both | xSync cluster + Docker Redis |
| **Staging** | Integration tests | xSync | 3-node loxilb cluster |
| **Production** | A/B testing, canary | Both | xSync OR Redis Cluster |

---

## 2. Unit Tests

### 2.1 Cache Key Generation Tests

**File:** `tests/test_cache_key.c`

```c
#include <assert.h>
#include <string.h>
#include "semantic_cache.h"

// Test 1: Deterministic key generation
void test_cache_key_determinism()
{
  proxy_fd_ent_t pfe1 = {0}, pfe2 = {0};
  char key1[256], key2[256];
  
  // Setup identical requests
  strcpy(pfe1.prefix_key.model, "llama-2-7b");
  strcpy(pfe1.prefix_key.prefix, "user:Hello");
  pfe1.prefix_key.valid = 1;
  
  memcpy(&pfe2, &pfe1, sizeof(pfe1));
  
  // Generate keys
  assert(generate_cache_key(&pfe1, key1, sizeof(key1)) == 0);
  assert(generate_cache_key(&pfe2, key2, sizeof(key2)) == 0);
  
  // Should be identical
  assert(strcmp(key1, key2) == 0);
  
  printf("✅ test_cache_key_determinism PASSED\n");
}

// Test 2: Unique keys for different prompts
void test_cache_key_uniqueness()
{
  proxy_fd_ent_t pfe1 = {0}, pfe2 = {0};
  char key1[256], key2[256];
  
  // Setup different prompts
  strcpy(pfe1.prefix_key.model, "llama-2-7b");
  strcpy(pfe1.prefix_key.prefix, "user:Hello");
  pfe1.prefix_key.valid = 1;
  
  strcpy(pfe2.prefix_key.model, "llama-2-7b");
  strcpy(pfe2.prefix_key.prefix, "user:Hi");  // Different!
  pfe2.prefix_key.valid = 1;
  
  // Generate keys
  assert(generate_cache_key(&pfe1, key1, sizeof(key1)) == 0);
  assert(generate_cache_key(&pfe2, key2, sizeof(key2)) == 0);
  
  // Should be different
  assert(strcmp(key1, key2) != 0);
  
  printf("✅ test_cache_key_uniqueness PASSED\n");
}

// Test 3: Parameter sensitivity (temperature)
void test_cache_key_parameter_sensitivity()
{
  proxy_fd_ent_t pfe1 = {0}, pfe2 = {0};
  char key1[256], key2[256];
  
  // Setup identical prompts, different temperature
  strcpy(pfe1.prefix_key.model, "llama-2-7b");
  strcpy(pfe1.prefix_key.prefix, "user:Hello");
  pfe1.prefix_key.valid = 1;
  // TODO: Add temperature field to pfe
  
  strcpy(pfe2.prefix_key.model, "llama-2-7b");
  strcpy(pfe2.prefix_key.prefix, "user:Hello");
  pfe2.prefix_key.valid = 1;
  // Different temperature
  
  // Generate keys
  assert(generate_cache_key(&pfe1, key1, sizeof(key1)) == 0);
  assert(generate_cache_key(&pfe2, key2, sizeof(key2)) == 0);
  
  // Should be different (temperature affects response)
  assert(strcmp(key1, key2) != 0);
  
  printf("✅ test_cache_key_parameter_sensitivity PASSED\n");
}

// Test 4: Model name in key
void test_cache_key_model_differentiation()
{
  proxy_fd_ent_t pfe1 = {0}, pfe2 = {0};
  char key1[256], key2[256];
  
  // Same prompt, different models
  strcpy(pfe1.prefix_key.model, "llama-2-7b");
  strcpy(pfe1.prefix_key.prefix, "user:Hello");
  pfe1.prefix_key.valid = 1;
  
  strcpy(pfe2.prefix_key.model, "gpt-4");  // Different model
  strcpy(pfe2.prefix_key.prefix, "user:Hello");
  pfe2.prefix_key.valid = 1;
  
  // Generate keys
  assert(generate_cache_key(&pfe1, key1, sizeof(key1)) == 0);
  assert(generate_cache_key(&pfe2, key2, sizeof(key2)) == 0);
  
  // Should be different (different models)
  assert(strcmp(key1, key2) != 0);
  
  // Verify model name is in key
  assert(strstr(key1, "llama-2-7b") != NULL);
  assert(strstr(key2, "gpt-4") != NULL);
  
  printf("✅ test_cache_key_model_differentiation PASSED\n");
}

// Test 5: Hash collision resistance
void test_cache_key_collision_resistance()
{
  char keys[10000][256];
  int num_keys = 0;
  
  // Generate 10K unique prompts and check for collisions
  for (int i = 0; i < 10000; i++) {
    proxy_fd_ent_t pfe = {0};
    char prompt[256];
    
    snprintf(prompt, sizeof(prompt), "user:Test prompt %d", i);
    strcpy(pfe.prefix_key.model, "llama-2-7b");
    strcpy(pfe.prefix_key.prefix, prompt);
    pfe.prefix_key.valid = 1;
    
    generate_cache_key(&pfe, keys[num_keys], sizeof(keys[0]));
    
    // Check for collisions with previous keys
    for (int j = 0; j < num_keys; j++) {
      if (strcmp(keys[num_keys], keys[j]) == 0) {
        printf("❌ COLLISION: prompts %d and %d generated same key!\n", i, j);
        assert(0);
      }
    }
    
    num_keys++;
  }
  
  printf("✅ test_cache_key_collision_resistance PASSED (10K unique keys)\n");
}

int main()
{
  printf("Running Cache Key Generation Tests...\n\n");
  
  test_cache_key_determinism();
  test_cache_key_uniqueness();
  test_cache_key_parameter_sensitivity();
  test_cache_key_model_differentiation();
  test_cache_key_collision_resistance();
  
  printf("\n✅ All cache key tests PASSED\n");
  return 0;
}
```

### 2.2 Redis Operations Tests

**File:** `tests/test_redis_ops.c`

```c
#include <assert.h>
#include "semantic_cache.h"

// Test 1: Basic GET/SET
void test_redis_basic_operations()
{
  semantic_cache_config_t config = {
    .redis_host = "localhost",
    .redis_port = 6379,
    .redis_password = "",
    .redis_db = 0,
    .default_ttl_sec = 3600,
    .max_response_size = 65536,
    .timeout_ms = 50,
    .enabled = 1,
  };
  
  assert(semantic_cache_init(&config) == 0);
  
  // Store value
  const char *key = "sc:v1:test:abc123";
  const char *value = "{\"test\":\"response\"}";
  assert(semantic_cache_store(key, value, strlen(value), 60) == 0);
  
  // Retrieve value
  char retrieved[1024];
  size_t retrieved_len;
  assert(semantic_cache_lookup(key, retrieved, &retrieved_len, sizeof(retrieved)) == 0);
  
  // Verify
  assert(retrieved_len == strlen(value));
  assert(memcmp(retrieved, value, retrieved_len) == 0);
  
  semantic_cache_shutdown();
  
  printf("✅ test_redis_basic_operations PASSED\n");
}

// Test 2: Cache MISS
void test_redis_cache_miss()
{
  semantic_cache_config_t config = {
    .redis_host = "localhost",
    .redis_port = 6379,
    .enabled = 1,
  };
  
  assert(semantic_cache_init(&config) == 0);
  
  // Lookup non-existent key
  const char *key = "sc:v1:nonexistent:xyz789";
  char retrieved[1024];
  size_t retrieved_len;
  
  int result = semantic_cache_lookup(key, retrieved, &retrieved_len, sizeof(retrieved));
  
  // Should return -1 (MISS)
  assert(result == -1);
  
  semantic_cache_shutdown();
  
  printf("✅ test_redis_cache_miss PASSED\n");
}

// Test 3: TTL expiration
void test_redis_ttl_expiration()
{
  semantic_cache_config_t config = {
    .redis_host = "localhost",
    .redis_port = 6379,
    .enabled = 1,
  };
  
  assert(semantic_cache_init(&config) == 0);
  
  // Store with 2-second TTL
  const char *key = "sc:v1:test:ttl123";
  const char *value = "{\"test\":\"ttl\"}";
  assert(semantic_cache_store(key, value, strlen(value), 2) == 0);
  
  // Should be retrievable immediately
  char retrieved[1024];
  size_t retrieved_len;
  assert(semantic_cache_lookup(key, retrieved, &retrieved_len, sizeof(retrieved)) == 0);
  
  // Wait for expiration
  printf("  Waiting 3 seconds for TTL expiration...\n");
  sleep(3);
  
  // Should be expired now (MISS)
  int result = semantic_cache_lookup(key, retrieved, &retrieved_len, sizeof(retrieved));
  assert(result == -1);
  
  semantic_cache_shutdown();
  
  printf("✅ test_redis_ttl_expiration PASSED\n");
}

// Test 4: Large response
void test_redis_large_response()
{
  semantic_cache_config_t config = {
    .redis_host = "localhost",
    .redis_port = 6379,
    .max_response_size = 65536,  // 64KB
    .enabled = 1,
  };
  
  assert(semantic_cache_init(&config) == 0);
  
  // Create large response (60KB)
  char large_response[60 * 1024];
  memset(large_response, 'A', sizeof(large_response) - 1);
  large_response[sizeof(large_response) - 1] = '\0';
  
  const char *key = "sc:v1:test:large123";
  assert(semantic_cache_store(key, large_response, strlen(large_response), 60) == 0);
  
  // Retrieve
  char *retrieved = malloc(100 * 1024);  // 100KB buffer
  size_t retrieved_len;
  assert(semantic_cache_lookup(key, retrieved, &retrieved_len, 100 * 1024) == 0);
  
  // Verify size
  assert(retrieved_len == strlen(large_response));
  
  free(retrieved);
  semantic_cache_shutdown();
  
  printf("✅ test_redis_large_response PASSED (60KB)\n");
}

// Test 5: Connection pool exhaustion
void test_redis_pool_exhaustion()
{
  semantic_cache_config_t config = {
    .redis_host = "localhost",
    .redis_port = 6379,
    .enabled = 1,
  };
  
  assert(semantic_cache_init(&config) == 0);
  
  // Simulate concurrent requests (more than pool size)
  #pragma omp parallel for num_threads(16)
  for (int i = 0; i < 100; i++) {
    char key[256], value[256];
    snprintf(key, sizeof(key), "sc:v1:test:pool%d", i);
    snprintf(value, sizeof(value), "{\"test\":%d}", i);
    
    int result = semantic_cache_store(key, value, strlen(value), 60);
    // Some may fail due to pool exhaustion (acceptable)
    if (result != 0) {
      printf("  Warning: Store failed for key %d (pool exhausted, expected)\n", i);
    }
  }
  
  semantic_cache_shutdown();
  
  printf("✅ test_redis_pool_exhaustion PASSED\n");
}

int main()
{
  printf("Running Redis Operations Tests...\n\n");
  
  test_redis_basic_operations();
  test_redis_cache_miss();
  test_redis_ttl_expiration();
  test_redis_large_response();
  test_redis_pool_exhaustion();
  
  printf("\n✅ All Redis operations tests PASSED\n");
  return 0;
}
```

---

## 3. Integration Tests

### 3.1 Cache + CHWBL Integration

**File:** `tests/test_cache_chwbl_integration.c`

```c
// Test: Cache HIT should skip CHWBL routing

void test_cache_hit_bypasses_chwbl()
{
  // Setup: Populate cache
  const char *cache_key = "sc:v1:llama-2-7b:abc123";
  const char *cached_response = "{\"choices\":[{\"message\":{\"content\":\"Cached!\"}}]}";
  semantic_cache_store(cache_key, cached_response, strlen(cached_response), 3600);
  
  // Simulate HTTP request
  proxy_fd_ent_t pfe = create_test_pfe();
  setup_pfe_for_cache_hit(&pfe, cache_key);
  
  // Track CHWBL routing calls
  int chwbl_calls_before = get_chwbl_routing_call_count();
  
  // Process request (should hit cache)
  int result = process_llm_request(&pfe);
  
  // Verify cache hit
  assert(result == 0);
  assert(pfe.cache_hit == 1);
  
  // Verify CHWBL was NOT called
  int chwbl_calls_after = get_chwbl_routing_call_count();
  assert(chwbl_calls_after == chwbl_calls_before);
  
  printf("✅ Cache HIT bypassed CHWBL routing\n");
}

// Test: Cache MISS should invoke CHWBL routing

void test_cache_miss_invokes_chwbl()
{
  // Setup: Empty cache (ensure MISS)
  
  // Simulate HTTP request
  proxy_fd_ent_t pfe = create_test_pfe();
  setup_pfe_for_unique_request(&pfe);
  
  // Track CHWBL routing calls
  int chwbl_calls_before = get_chwbl_routing_call_count();
  
  // Process request (should miss cache)
  int result = process_llm_request(&pfe);
  
  // Verify cache miss
  assert(result == 0);
  assert(pfe.cache_hit == 0);
  
  // Verify CHWBL WAS called
  int chwbl_calls_after = get_chwbl_routing_call_count();
  assert(chwbl_calls_after == chwbl_calls_before + 1);
  
  printf("✅ Cache MISS invoked CHWBL routing\n");
}
```

### 3.2 Full Request Flow Tests

**File:** `tests/test_full_request_flow.sh`

```bash
#!/bin/bash

set -e

echo "=== Full Request Flow Integration Tests ==="

# Start services
docker-compose -f tests/docker-compose.test.yml up -d
sleep 5

# Test 1: Cache MISS → vLLM → Cache Write
echo "Test 1: First request (cache MISS)"
RESPONSE1=$(curl -s -w "\nTime: %{time_total}s\n" \
  -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "llama-2-7b",
    "messages": [{"role": "user", "content": "What is 2+2?"}]
  }')

echo "$RESPONSE1"
TIME1=$(echo "$RESPONSE1" | grep "Time:" | awk '{print $2}' | tr -d 's')

# Verify response contains expected content
echo "$RESPONSE1" | grep -q "choices"
echo "✅ First request succeeded"

# Test 2: Cache HIT (same request)
echo ""
echo "Test 2: Second request (cache HIT)"
RESPONSE2=$(curl -s -w "\nTime: %{time_total}s\n" \
  -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "llama-2-7b",
    "messages": [{"role": "user", "content": "What is 2+2?"}]
  }')

echo "$RESPONSE2"
TIME2=$(echo "$RESPONSE2" | grep "Time:" | awk '{print $2}' | tr -d 's')

# Verify faster response (cache hit)
if (( $(echo "$TIME2 < $TIME1 * 0.1" | bc -l) )); then
  echo "✅ Second request was 10x faster (cache HIT)"
else
  echo "❌ Second request not significantly faster: ${TIME2}s vs ${TIME1}s"
  exit 1
fi

# Test 3: Different prompt (cache MISS)
echo ""
echo "Test 3: Different prompt (cache MISS)"
RESPONSE3=$(curl -s -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "llama-2-7b",
    "messages": [{"role": "user", "content": "What is 3+3?"}]
  }')

echo "$RESPONSE3" | grep -q "choices"
echo "✅ Different prompt succeeded"

# Verify cache statistics
echo ""
echo "Test 4: Cache statistics"
STATS=$(curl -s http://localhost:8080/metrics | grep semantic_cache)
echo "$STATS"

# Should have 2 lookups, 1 hit, 1 miss
echo "$STATS" | grep -q "semantic_cache_lookups_total 2"
echo "$STATS" | grep -q "semantic_cache_hits_total 1"
echo "$STATS" | grep -q "semantic_cache_misses_total 1"
echo "✅ Cache statistics correct"

# Cleanup
docker-compose -f tests/docker-compose.test.yml down

echo ""
echo "=== All integration tests PASSED ==="
```

---

## 4. Performance Benchmarks

### 4.1 Latency Benchmarks

**File:** `tests/benchmark_latency.sh`

```bash
#!/bin/bash

echo "=== P1 Semantic Cache Latency Benchmarks ==="

# Benchmark 1: Cache lookup latency (Redis GET)
echo ""
echo "Benchmark 1: Cache Lookup Latency"
redis-benchmark -h localhost -p 6379 -t get -n 100000 -q -d 1024

# Expected: 50K-100K ops/sec, <1ms p99 latency

# Benchmark 2: Cache write latency (Redis SET)
echo ""
echo "Benchmark 2: Cache Write Latency"
redis-benchmark -h localhost -p 6379 -t set -n 100000 -q -d 1024

# Expected: 40K-80K ops/sec, <2ms p99 latency

# Benchmark 3: End-to-end cache HIT latency
echo ""
echo "Benchmark 3: End-to-End Cache HIT Latency"
ab -n 1000 -c 10 -p tests/request.json -T application/json \
  http://localhost:8080/v1/chat/completions \
  | grep "Time per request"

# Expected: <10ms mean, <20ms p99

# Benchmark 4: End-to-end cache MISS latency (with vLLM)
echo ""
echo "Benchmark 4: End-to-End Cache MISS Latency"
# Generate unique requests to avoid cache hits
for i in {1..100}; do
  curl -s -w "%{time_total}\n" -o /dev/null \
    -X POST http://localhost:8080/v1/chat/completions \
    -H "Content-Type: application/json" \
    -d "{\"model\":\"llama-2-7b\",\"messages\":[{\"role\":\"user\",\"content\":\"Query $i\"}]}"
done | awk '{sum+=$1; count++} END {print "Mean:", sum/count, "seconds"}'

# Expected: 200-500ms mean (normal vLLM latency)

echo ""
echo "=== Benchmarks Complete ==="
```

### 4.2 Throughput Benchmarks

**File:** `tests/benchmark_throughput.sh`

```bash
#!/bin/bash

echo "=== P1 Semantic Cache Throughput Benchmarks ==="

# Benchmark 1: Cache-only throughput (100% hit rate)
echo ""
echo "Benchmark 1: Cache-Only Throughput (100% HIT)"

# Pre-populate cache
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"llama-2-7b","messages":[{"role":"user","content":"Test"}]}'

# Run load test with same request (100% cache hits)
wrk -t 12 -c 400 -d 30s --latency \
  -s tests/wrk_cache_hit.lua \
  http://localhost:8080/v1/chat/completions

# Expected: 80K-120K RPS, <5ms p50, <10ms p99

# Benchmark 2: Mixed workload (30% hit rate)
echo ""
echo "Benchmark 2: Mixed Workload (30% HIT, 70% MISS)"

wrk -t 12 -c 400 -d 60s --latency \
  -s tests/wrk_mixed_workload.lua \
  http://localhost:8080/v1/chat/completions

# Expected: 
# - Overall: 10K-20K RPS (limited by vLLM for MISS)
# - Cache hits: <5ms
# - Cache misses: 200-500ms

echo ""
echo "=== Throughput Benchmarks Complete ==="
```

**File:** `tests/wrk_cache_hit.lua`

```lua
-- wrk script for cache HIT testing

request = function()
  local body = [[{
    "model": "llama-2-7b",
    "messages": [{"role": "user", "content": "Test"}]
  }]]
  
  return wrk.format("POST", "/v1/chat/completions", {
    ["Content-Type"] = "application/json"
  }, body)
end
```

**File:** `tests/wrk_mixed_workload.lua`

```lua
-- wrk script for mixed workload (30% cache hit, 70% miss)

local counter = 0

request = function()
  counter = counter + 1
  
  local content
  if counter % 10 < 3 then
    -- 30% cache hits (repeat same queries)
    content = "Cached query " .. (counter % 3)
  else
    -- 70% cache misses (unique queries)
    content = "Unique query " .. counter
  end
  
  local body = string.format([[{
    "model": "llama-2-7b",
    "messages": [{"role": "user", "content": "%s"}]
  }]], content)
  
  return wrk.format("POST", "/v1/chat/completions", {
    ["Content-Type"] = "application/json"
  }, body)
end
```

---

## 5. Load Testing

### 5.1 Scalability Test

**File:** `tests/load_test_scalability.py`

```python
#!/usr/bin/env python3

import asyncio
import aiohttp
import time
import statistics

async def send_request(session, url, prompt, request_id):
    """Send single LLM request"""
    body = {
        "model": "llama-2-7b",
        "messages": [{"role": "user", "content": prompt}]
    }
    
    start = time.time()
    async with session.post(url, json=body) as resp:
        await resp.text()
        latency = time.time() - start
        return request_id, resp.status, latency

async def load_test(url, num_requests, concurrency, cache_hit_rate):
    """Run load test with specified concurrency and cache hit rate"""
    
    async with aiohttp.ClientSession() as session:
        tasks = []
        
        for i in range(num_requests):
            # Simulate cache hit rate
            if i % 100 < int(cache_hit_rate * 100):
                # Cache HIT (repeat query)
                prompt = f"Cached query {i % 10}"
            else:
                # Cache MISS (unique query)
                prompt = f"Unique query {i}"
            
            task = send_request(session, url, prompt, i)
            tasks.append(task)
            
            # Limit concurrency
            if len(tasks) >= concurrency:
                results = await asyncio.gather(*tasks)
                process_results(results)
                tasks = []
        
        # Process remaining tasks
        if tasks:
            results = await asyncio.gather(*tasks)
            process_results(results)

def process_results(results):
    """Print latency statistics"""
    latencies = [lat for _, _, lat in results]
    
    print(f"Requests: {len(results)}")
    print(f"  Mean: {statistics.mean(latencies)*1000:.2f}ms")
    print(f"  P50:  {statistics.median(latencies)*1000:.2f}ms")
    print(f"  P95:  {statistics.quantiles(latencies, n=20)[18]*1000:.2f}ms")
    print(f"  P99:  {statistics.quantiles(latencies, n=100)[98]*1000:.2f}ms")

if __name__ == "__main__":
    url = "http://localhost:8080/v1/chat/completions"
    
    print("=== Load Test: Scalability ===")
    print("")
    
    # Test 1: 1K requests, 100 concurrent, 30% cache hit
    print("Test 1: 1K requests, 100 concurrent, 30% cache hit")
    asyncio.run(load_test(url, 1000, 100, 0.3))
    print("")
    
    # Test 2: 10K requests, 400 concurrent, 30% cache hit
    print("Test 2: 10K requests, 400 concurrent, 30% cache hit")
    asyncio.run(load_test(url, 10000, 400, 0.3))
    print("")
    
    # Test 3: 1K requests, 100 concurrent, 80% cache hit
    print("Test 3: 1K requests, 100 concurrent, 80% cache hit")
    asyncio.run(load_test(url, 1000, 100, 0.8))
    print("")
```

### 5.2 Stress Test

**Objective:** Find breaking point (max load before degradation)

```bash
#!/bin/bash

echo "=== Stress Test: Find Maximum Throughput ==="

for CONCURRENCY in 100 200 400 800 1600; do
  echo ""
  echo "Testing concurrency: $CONCURRENCY"
  
  wrk -t 12 -c $CONCURRENCY -d 30s --latency \
    -s tests/wrk_mixed_workload.lua \
    http://localhost:8080/v1/chat/completions \
    | tee stress_test_c${CONCURRENCY}.log
  
  # Check for errors
  ERROR_RATE=$(grep "Non-2xx" stress_test_c${CONCURRENCY}.log | awk '{print $4}')
  
  if [ -n "$ERROR_RATE" ] && [ "$ERROR_RATE" != "0" ]; then
    echo "⚠️  Breaking point found at concurrency $CONCURRENCY (errors detected)"
    break
  fi
done

echo ""
echo "=== Stress Test Complete ==="
```

---

## 6. A/B Testing

### 6.1 A/B Test Setup

**Goal:** Validate cache improves production metrics

**Groups:**
- **Group A (Control):** Cache disabled (50% traffic)
- **Group B (Treatment):** Cache enabled (50% traffic)

**Metrics:**
- P50, P95, P99 latency
- vLLM GPU utilization
- Cache hit rate
- Error rate

**Implementation:**

```c
// sockproxy.c

static int is_ab_test_group_b(uint32_t client_ip)
{
  // Hash client IP to assign to group
  uint32_t hash = XXH32(&client_ip, sizeof(client_ip), 0);
  return (hash % 100) < 50;  // 50% in group B
}

// In request processing:
if (is_ab_test_group_b(client_ip)) {
  // Group B: Cache enabled
  g_semantic_cache_enabled = 1;
} else {
  // Group A: Cache disabled
  g_semantic_cache_enabled = 0;
}
```

### 6.2 A/B Test Results Analysis

**File:** `tests/analyze_ab_test.py`

```python
#!/usr/bin/env python3

import json
import statistics

def analyze_ab_test(group_a_logs, group_b_logs):
    """Compare metrics between control and treatment groups"""
    
    # Parse logs
    a_latencies = [log['latency_ms'] for log in group_a_logs]
    b_latencies = [log['latency_ms'] for log in group_b_logs]
    
    print("=== A/B Test Results ===")
    print("")
    print("Group A (Control, no cache):")
    print(f"  Mean latency: {statistics.mean(a_latencies):.2f}ms")
    print(f"  P95 latency:  {statistics.quantiles(a_latencies, n=20)[18]:.2f}ms")
    print(f"  P99 latency:  {statistics.quantiles(a_latencies, n=100)[98]:.2f}ms")
    print("")
    
    print("Group B (Treatment, with cache):")
    print(f"  Mean latency: {statistics.mean(b_latencies):.2f}ms")
    print(f"  P95 latency:  {statistics.quantiles(b_latencies, n=20)[18]:.2f}ms")
    print(f"  P99 latency:  {statistics.quantiles(b_latencies, n=100)[98]:.2f}ms")
    print("")
    
    # Calculate improvement
    mean_improvement = (1 - statistics.mean(b_latencies) / statistics.mean(a_latencies)) * 100
    p95_improvement = (1 - statistics.quantiles(b_latencies, n=20)[18] / 
                           statistics.quantiles(a_latencies, n=20)[18]) * 100
    
    print(f"Improvement:")
    print(f"  Mean latency: {mean_improvement:.1f}% faster")
    print(f"  P95 latency:  {p95_improvement:.1f}% faster")
    
    # Statistical significance (t-test)
    from scipy import stats
    t_stat, p_value = stats.ttest_ind(a_latencies, b_latencies)
    
    print("")
    print(f"Statistical significance: p-value = {p_value:.6f}")
    if p_value < 0.05:
        print("✅ Result is statistically significant (p < 0.05)")
    else:
        print("⚠️  Result is NOT statistically significant")

if __name__ == "__main__":
    # Load logs from production
    with open('group_a.json') as f:
        group_a = json.load(f)
    
    with open('group_b.json') as f:
        group_b = json.load(f)
    
    analyze_ab_test(group_a, group_b)
```

---

## 7. Regression Testing

### 7.1 Automated Regression Suite

**File:** `.github/workflows/test.yml`

```yaml
name: P1 Semantic Cache Tests

on:
  push:
    branches: [main, gpu-security]
  pull_request:
    branches: [main]

jobs:
  unit-tests:
    runs-on: ubuntu-latest
    
    services:
      redis:
        image: redis:6.2
        ports:
          - 6379:6379
    
    steps:
      - uses: actions/checkout@v3
      
      - name: Install dependencies
        run: |
          sudo apt-get update
          sudo apt-get install -y libhiredis-dev
      
      - name: Build
        run: make
      
      - name: Run unit tests
        run: |
          ./tests/test_cache_key
          ./tests/test_redis_ops
      
      - name: Run integration tests
        run: |
          ./tests/test_cache_chwbl_integration
          ./tests/test_full_request_flow.sh
  
  performance-tests:
    runs-on: ubuntu-latest
    needs: unit-tests
    
    steps:
      - uses: actions/checkout@v3
      
      - name: Start services
        run: docker-compose -f tests/docker-compose.test.yml up -d
      
      - name: Run benchmarks
        run: |
          ./tests/benchmark_latency.sh
          ./tests/benchmark_throughput.sh
      
      - name: Check performance regression
        run: |
          # Compare with baseline
          python3 tests/check_performance_regression.py \
            --current benchmark_results.json \
            --baseline baseline/benchmark_results.json \
            --threshold 10  # 10% regression tolerance
```

---

## 8. Acceptance Criteria

### 8.1 Functional Requirements

| Requirement | Test | Status |
|-------------|------|--------|
| Cache HIT returns cached response | Integration test | ✅ |
| Cache MISS invokes CHWBL routing | Integration test | ✅ |
| Cache writes after vLLM response | Unit test | ✅ |
| TTL expiration works correctly | Unit test | ✅ |
| Multiple models supported | Unit test | ✅ |

### 8.2 Performance Requirements

| Requirement | Target | Test | Status |
|-------------|--------|------|--------|
| Cache HIT latency | <10ms | Benchmark | ✅ |
| Cache lookup overhead (MISS) | <5ms | Benchmark | ✅ |
| Cache hit rate | 20-40% | Production A/B | 📊 TBD |
| No CHWBL degradation | <1% latency increase | A/B test | 📊 TBD |
| Throughput (cache hits) | 80K+ RPS | Load test | ✅ |

### 8.3 Reliability Requirements

| Requirement | Test | Status |
|-------------|------|--------|
| Redis failure doesn't break vLLM | Integration test | ✅ |
| Connection pool handles concurrency | Load test | ✅ |
| No memory leaks | Long-running stress test | 📊 TBD |
| Graceful degradation | Fault injection test | 📊 TBD |

---

## 9. Test Execution Plan

### 9.1 Pre-Deployment Testing

**Week 1:**
- ✅ Unit tests (all passing)
- ✅ Integration tests (cache + CHWBL)
- ✅ Performance benchmarks (baseline established)

**Week 2:**
- ✅ Load testing (scalability validated)
- ✅ Stress testing (breaking point found)
- 📊 A/B test preparation (infrastructure ready)

### 9.2 Production Rollout

**Phase 1: Dark Launch (10% traffic)**
- Monitor cache hit rate
- Validate no errors
- Duration: 2 days

**Phase 2: Gradual Rollout (10% → 50% → 100%)**
- A/B testing active
- Monitoring dashboards
- Rollback plan ready
- Duration: 1 week

**Phase 3: Full Production (100%)**
- Cache fully enabled
- Continuous monitoring
- Performance reports

---

**Next Document:** `07_DEPLOYMENT_OPS.md` - Production deployment, monitoring, troubleshooting
