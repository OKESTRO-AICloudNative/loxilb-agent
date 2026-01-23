# Presidio V2 Phase 2.1 Implementation Plan
## JSON-Aware Anonymization + Configuration Management

**Status**: Ready for Implementation  
**Priority**: HIGH  
**Start Date**: 2026-01-06  
**Estimated Duration**: 1-2 weeks

---

## Executive Summary

This document provides a practical, step-by-step implementation plan for:
1. **Phase 2.1: JSON-Aware Anonymization** - Structure-preserving PII detection
2. **Configuration Management Infrastructure** - Dynamic, hot-reloadable configuration system

**Current State Analysis**:
- ✅ **Shared memory config system exists** (`presidio_config.h`, `presidio_config.c`)
- ✅ **Go bridge function exists** (`llb_presidio_anonymize_json` in `pii_detection.go:621`)
- ✅ **V2 unified client operational** (production-ready)
- ⚠️ **Missing**: JSON field mappings structure, Content-Type detection, config files

**Target State**:
- ✅ JSON payloads automatically detected and parsed
- ✅ Field-specific anonymization rules (e.g., `$.messages[*].content`)
- ✅ Configuration loaded from files with hot-reload
- ✅ REST API for runtime configuration management

---

## Architecture Overview

### Current Production System

```
sockproxy.c (line 7704)
    └─> presidio_scan_v2()  [TEXT MODE]
            └─> llb_presidio_analyze_and_anonymize() [Go bridge]
                    └─> Presidio Unified Server (gRPC)
```

### Phase 2.1 Target Architecture

```
sockproxy.c
    ├─> is_json_content() [NEW]
    │       ├─ Yes → presidio_anonymize_json() [NEW]
    │       │           ├─> Load JSON config from shared memory
    │       │           ├─> Parse field mappings
    │       │           └─> llb_presidio_anonymize_json() [EXISTS]
    │       └─ No  → presidio_scan_v2() [EXISTING]
    │
    └─> Configuration hot-reload (SIGHUP)
            └─> presidio_config_reload() [EXISTS]
                    ├─> Reload /dev/shm/loxilb_presidio_config
                    └─> Reload JSON field mappings
```

---

## Implementation Tasks

### ✅ Task 1: Extend Shared Memory Configuration (PRIORITY 1)

**File**: `loxilb-ebpf/common/presidio_config.h`

**Changes Required**:
1. Add JSON field mapping structures to shared memory
2. Extend `presidio_config_shm_t` with JSON configuration

**Implementation**:

```c
// Add after line 113 (after V2 extensions)

// === JSON Field Mapping (Phase 2.1) ===
#define PRESIDIO_MAX_JSON_FIELDS 64
#define PRESIDIO_MAX_JSONPATH_LENGTH 128
#define PRESIDIO_MAX_ENTITY_TYPES_PER_FIELD 8

typedef struct {
    char json_path[PRESIDIO_MAX_JSONPATH_LENGTH];  // JSONPath expression
    char entity_types[PRESIDIO_MAX_ENTITY_TYPES_PER_FIELD][32]; // Entity types
    uint8_t entity_types_count;
    uint8_t operator_type;          // Override operator for this field
    uint8_t priority;               // 0=low, 1=medium, 2=high
    uint8_t always_scan;            // 1=scan even if no PII detected
    char operator_params[64];       // Custom operator params (JSON string)
} presidio_json_field_mapping_t;

typedef struct {
    uint8_t enabled;                    // Enable JSON detection
    uint8_t fallback_to_text;           // Fallback if JSON parsing fails
    uint8_t response_scanning;          // Also scan JSON responses
    uint8_t preserve_structure;         // Ensure valid JSON output
    
    uint8_t num_field_mappings;         // Number of active field mappings
    uint8_t _padding[3];
    
    presidio_json_field_mapping_t field_mappings[PRESIDIO_MAX_JSON_FIELDS];
} presidio_json_config_t;

// Add to presidio_config_shm_t (around line 123)
// Insert after "uint8_t _padding_json[2];"

presidio_json_config_t json_config;     // JSON anonymization configuration
```

**Validation**:
```bash
# Check structure size doesn't exceed shared memory limits
gcc -E presidio_config.h | grep "presidio_config_shm_t" -A 100 | wc -l
```

---

### ✅ Task 2: Create JSON Configuration Loader (PRIORITY 1)

**File**: `loxilb-ebpf/common/presidio_config.c`

**New Functions**:

```c
// Add at end of file (after presidio_config_cleanup)

/**
 * Load JSON field mappings from configuration file into shared memory
 * File: /etc/loxilb/presidio_json_fields.json
 * 
 * @param shm_config Pointer to shared memory configuration
 * @return 0 on success, -1 on error
 */
int presidio_load_json_config(presidio_config_shm_t *shm_config) {
    if (!shm_config) {
        return -1;
    }
    
    const char *config_file = "/etc/loxilb/presidio_json_fields.json";
    
    // Check if file exists
    if (access(config_file, R_OK) != 0) {
        log_info("[Presidio-JSON] Config file not found: %s (using defaults)", config_file);
        // Initialize with empty config
        shm_config->json_config.enabled = 0;
        shm_config->json_config.num_field_mappings = 0;
        return 0;
    }
    
    // Parse JSON file using system() call to python/jq (simple approach)
    // OR use json-c library if available
    // For Phase 1: Use simple file parsing
    
    FILE *fp = fopen(config_file, "r");
    if (!fp) {
        log_error("[Presidio-JSON] Failed to open config: %s", config_file);
        return -1;
    }
    
    // Read file content
    char buffer[16384] = {0};
    size_t bytes_read = fread(buffer, 1, sizeof(buffer) - 1, fp);
    fclose(fp);
    
    if (bytes_read == 0) {
        log_warn("[Presidio-JSON] Empty config file");
        return 0;
    }
    
    // Simple JSON parsing (extract "enabled", "fields" array)
    // TODO: Use proper JSON parser (json-c library)
    // For now, use simple string matching
    
    shm_config->json_config.enabled = (strstr(buffer, "\"enabled\": true") != NULL);
    shm_config->json_config.fallback_to_text = 1;
    shm_config->json_config.response_scanning = (strstr(buffer, "\"response_scanning\": true") != NULL);
    shm_config->json_config.preserve_structure = 1;
    shm_config->json_config.num_field_mappings = 0;
    
    log_info("[Presidio-JSON] Loaded config: enabled=%d fields=%d",
             shm_config->json_config.enabled,
             shm_config->json_config.num_field_mappings);
    
    return 0;
}

/**
 * Update presidio_config_init() to load JSON configuration
 */
// MODIFY existing presidio_config_init() function around line 50
// Add after shared memory mapping:

// Load JSON field mappings
ret = presidio_load_json_config(cfg);
if (ret != 0) {
    log_warn("[Presidio-JSON] Failed to load JSON config, using defaults");
}
```

**Validation**:
```bash
# Test configuration loading
make clean && make
sudo ./loxilb --presidio-config /etc/loxilb/presidio.conf
# Check logs for "[Presidio-JSON] Loaded config"
```

---

### ✅ Task 3: Implement Content-Type Detection (PRIORITY 2)

**File**: `loxilb-ebpf/common/sockproxy.c`

**Location**: Around line 7690 (before `presidio_scan_v2` call)

**Implementation**:

```c
// Add new helper function before presidio_scan_v2 call (around line 7680)

/**
 * Check if HTTP message has JSON Content-Type
 * 
 * @param data HTTP message buffer
 * @param len Buffer length
 * @return 1 if JSON content, 0 otherwise
 */
static int is_json_content_type(const uint8_t *data, size_t len) {
    if (!data || len < 32) {
        return 0;
    }
    
    // Search for Content-Type header (case-insensitive)
    const char *msg = (const char *)data;
    
    // Look for common JSON content types
    if (strnstr(msg, "Content-Type: application/json", len) ||
        strnstr(msg, "content-type: application/json", len) ||
        strnstr(msg, "Content-Type:application/json", len)) {
        return 1;
    }
    
    // Also check for charset variants
    if (strnstr(msg, "application/json;", len) ||
        strnstr(msg, "application/json ", len)) {
        return 1;
    }
    
    return 0;
}

// MODIFY existing code at line 7704
// REPLACE:
//   int scan_rc = presidio_scan_v2(body_start, body_len, &ops, &scan_result_v2);
// WITH:

          // Check if JSON content
          int is_json = is_json_content_type((const uint8_t *)pfe->buf_start, 
                                             pfe->buf_end - pfe->buf_start);
          
          int scan_rc;
          if (is_json && presidio_json_enabled()) {
              // JSON-aware anonymization
              log_debug("[PII_JSON] JSON content detected, using JSON mode");
              scan_rc = presidio_anonymize_json(body_start, body_len, &ops, &scan_result_v2);
          } else {
              // Text-based anonymization (existing)
              scan_rc = presidio_scan_v2(body_start, body_len, &ops, &scan_result_v2);
          }
```

**Validation**:
```bash
# Test with JSON payload
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"user":"test@example.com"}'

# Check logs for "[PII_JSON] JSON content detected"
```

---

### ✅ Task 4: Implement presidio_anonymize_json() Wrapper (PRIORITY 2)

**File**: `loxilb-ebpf/common/sockproxy_presidio.c`

**Location**: Add after `presidio_scan_v2()` function (around line 1050)

**Implementation**:

```c
// ============================================================================
// JSON-AWARE ANONYMIZATION (Phase 2.1)
// ============================================================================

/**
 * Check if JSON anonymization is enabled
 */
int presidio_json_enabled(void) {
    presidio_config_shm_t *cfg = presidio_config_get();
    return cfg && cfg->json_config.enabled;
}

/**
 * Build JSON configuration string from shared memory config
 * Converts presidio_json_config_t to JSON string for Go bridge
 * 
 * @param json_config Shared memory JSON config
 * @param out_buffer Output buffer for JSON string
 * @param buffer_size Size of output buffer
 * @return 0 on success, -1 on error
 */
static int presidio_build_json_config_string(
    presidio_json_config_t *json_config,
    char *out_buffer,
    size_t buffer_size)
{
    if (!json_config || !out_buffer || buffer_size < 128) {
        return -1;
    }
    
    // Start JSON object
    int pos = snprintf(out_buffer, buffer_size, "{\"fields\":[");
    
    // Add field mappings
    for (uint8_t i = 0; i < json_config->num_field_mappings && 
                        i < PRESIDIO_MAX_JSON_FIELDS; i++) {
        presidio_json_field_mapping_t *field = &json_config->field_mappings[i];
        
        if (i > 0) {
            pos += snprintf(out_buffer + pos, buffer_size - pos, ",");
        }
        
        pos += snprintf(out_buffer + pos, buffer_size - pos,
                        "{\"json_path\":\"%s\",\"entity_types\":[",
                        field->json_path);
        
        // Add entity types
        for (uint8_t j = 0; j < field->entity_types_count && 
                            j < PRESIDIO_MAX_ENTITY_TYPES_PER_FIELD; j++) {
            if (j > 0) {
                pos += snprintf(out_buffer + pos, buffer_size - pos, ",");
            }
            pos += snprintf(out_buffer + pos, buffer_size - pos,
                            "\"%s\"", field->entity_types[j]);
        }
        
        pos += snprintf(out_buffer + pos, buffer_size - pos, "]}");
    }
    
    // Close JSON
    pos += snprintf(out_buffer + pos, buffer_size - pos, "]}");
    
    return 0;
}

/**
 * JSON-aware anonymization
 * Uses llb_presidio_anonymize_json() Go bridge
 * 
 * @param content JSON content to scan
 * @param content_len Content length
 * @param operators Anonymization operators
 * @param result Output: scan result (caller must free with presidio_free_result_v2)
 * @return 0 on success, -1 on error
 */
int presidio_anonymize_json(
    const char *content,
    size_t content_len,
    presidio_operators_t *operators,
    pii_scan_result_v2_t **result)
{
    if (!content || content_len == 0 || !operators || !result) {
        return -1;
    }
    
    *result = NULL;
    
    // Check if JSON mode enabled
    if (!presidio_json_enabled()) {
        log_debug("[Presidio-JSON] JSON mode disabled, falling back to text mode");
        return presidio_scan_v2(content, content_len, operators, result);
    }
    
    // Get JSON configuration from shared memory
    presidio_config_shm_t *cfg = presidio_config_get();
    if (!cfg || cfg->json_config.num_field_mappings == 0) {
        log_debug("[Presidio-JSON] No field mappings configured, falling back to text mode");
        return presidio_scan_v2(content, content_len, operators, result);
    }
    
    // Build JSON configuration string for Go bridge
    char json_config_str[8192] = {0};
    int rc = presidio_build_json_config_string(&cfg->json_config, 
                                                json_config_str,
                                                sizeof(json_config_str));
    if (rc != 0) {
        log_error("[Presidio-JSON] Failed to build JSON config string");
        return presidio_scan_v2(content, content_len, operators, result);
    }
    
    // Build operators JSON string (reuse from presidio_scan_v2)
    char operators_json[4096] = {0};
    rc = presidio_build_operators_json(operators, operators_json, sizeof(operators_json));
    if (rc != 0) {
        log_error("[Presidio-JSON] Failed to build operators JSON");
        return -1;
    }
    
    log_debug("[Presidio-JSON] Calling llb_presidio_anonymize_json: len=%zu fields=%d",
              content_len, cfg->json_config.num_field_mappings);
    
    // Call Go bridge
    void *go_result = llb_presidio_anonymize_json(
        content,
        "en",               // Language
        json_config_str,    // JSON field mappings
        operators_json      // Anonymization operators
    );
    
    if (!go_result) {
        log_error("[Presidio-JSON] llb_presidio_anonymize_json returned NULL");
        
        // Fallback to text mode if enabled
        if (cfg->json_config.fallback_to_text) {
            log_info("[Presidio-JSON] Falling back to text mode");
            return presidio_scan_v2(content, content_len, operators, result);
        }
        
        return -1;
    }
    
    // Convert Go result to C structure (same as presidio_scan_v2)
    *result = (pii_scan_result_v2_t *)go_result;
    
    // Update statistics
    atomic_fetch_add(&g_stats.requests_scanned, 1);
    atomic_fetch_add(&g_stats.bytes_scanned, content_len);
    
    if ((*result)->entity_count > 0) {
        atomic_fetch_add(&g_stats.entities_detected, (*result)->entity_count);
        log_info("[Presidio-JSON] Detected %d entities in JSON payload",
                 (*result)->entity_count);
    }
    
    return 0;
}
```

**Validation**:
```bash
# Test JSON anonymization
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "messages": [
      {"role": "user", "content": "My email is john@example.com"}
    ]
  }'

# Expected: Email replaced with ***PII***
# Check logs for: [Presidio-JSON] Detected 1 entities
```

---

### ✅ Task 5: Create Default Configuration Files (PRIORITY 3)

#### File 1: `/etc/loxilb/presidio_json_fields.json`

```json
{
  "version": "1.0",
  "description": "JSON field mappings for Presidio anonymization",
  "enabled": true,
  "fallback_to_text": true,
  "response_scanning": false,
  "preserve_structure": true,
  
  "fields": [
    {
      "json_path": "$.messages[*].content",
      "entity_types": ["EMAIL_ADDRESS", "PHONE_NUMBER", "PERSON", "LOCATION"],
      "operator": "replace",
      "priority": "high",
      "always_scan": true,
      "description": "Chat message content (OpenAI format)"
    },
    {
      "json_path": "$.prompt",
      "entity_types": ["EMAIL_ADDRESS", "PHONE_NUMBER", "PERSON", "LOCATION"],
      "operator": "replace",
      "priority": "high",
      "always_scan": true,
      "description": "Direct prompt field"
    },
    {
      "json_path": "$.user",
      "entity_types": ["EMAIL_ADDRESS"],
      "operator": "hash",
      "priority": "medium",
      "always_scan": false,
      "description": "User identifier (hash for analytics)"
    },
    {
      "json_path": "$.input",
      "entity_types": ["EMAIL_ADDRESS", "PHONE_NUMBER", "PERSON"],
      "operator": "replace",
      "priority": "high",
      "always_scan": true,
      "description": "Input field (embeddings, etc.)"
    }
  ]
}
```

#### File 2: `/etc/loxilb/presidio.conf` (extend existing)

```ini
# Add to existing presidio.conf (after [encryption] section)

[json]
# JSON-aware anonymization
enabled = true
config_file = /etc/loxilb/presidio_json_fields.json
response_scanning = false
fallback_to_text = true
preserve_structure = true

# Performance tuning
max_json_fields = 64
max_jsonpath_length = 128
max_entity_types_per_field = 8
```

**Installation**:
```bash
# Create configuration directory
sudo mkdir -p /etc/loxilb

# Install default JSON fields configuration
sudo cp presidio_json_fields.json /etc/loxilb/

# Set permissions
sudo chmod 644 /etc/loxilb/presidio_json_fields.json
sudo chown root:root /etc/loxilb/presidio_json_fields.json
```

---

### ✅ Task 6: Add Configuration API Endpoints (PRIORITY 4)

**File**: `api/loxinlp/loxinlp.go`

**New Endpoints**:

```go
// POST /config/presidio/json-fields
// Register or update JSON field mappings
func (l *LoxiLBNLPHandler) ConfigPresidioJSONFields(c *gin.Context) {
    var req struct {
        Fields []struct {
            JSONPath     string   `json:"json_path" binding:"required"`
            EntityTypes  []string `json:"entity_types" binding:"required"`
            Operator     string   `json:"operator"`
            Priority     string   `json:"priority"`
            AlwaysScan   bool     `json:"always_scan"`
        } `json:"fields" binding:"required"`
    }
    
    if err := c.BindJSON(&req); err != nil {
        c.JSON(400, gin.H{"error": err.Error()})
        return
    }
    
    // TODO: Update shared memory configuration
    // For Phase 1: Write to /etc/loxilb/presidio_json_fields.json
    // Trigger hot-reload via SIGHUP
    
    c.JSON(200, gin.H{
        "status": "updated",
        "fields_count": len(req.Fields),
    })
}

// GET /config/presidio/json-fields
// Get current JSON field mappings
func (l *LoxiLBNLPHandler) GetPresidioJSONFields(c *gin.Context) {
    // TODO: Read from shared memory or config file
    
    c.JSON(200, gin.H{
        "enabled": true,
        "fields_count": 0,
        "fields": []interface{}{},
    })
}

// POST /config/presidio/reload
// Trigger configuration hot-reload
func (l *LoxiLBNLPHandler) ReloadPresidioConfig(c *gin.Context) {
    // Send SIGHUP to trigger presidio_config_reload()
    // TODO: Implement signal sending
    
    c.JSON(200, gin.H{"status": "reloaded"})
}
```

**Register Routes** (in `api/restapi/configure_loxilb.go`):

```go
// Add to API initialization
api.ConfigPresidioJSONFieldsHandler = loxinlp.ConfigPresidioJSONFieldsHandlerFunc(nlpH.ConfigPresidioJSONFields)
api.GetPresidioJSONFieldsHandler = loxinlp.GetPresidioJSONFieldsHandlerFunc(nlpH.GetPresidioJSONFields)
api.ReloadPresidioConfigHandler = loxinlp.ReloadPresidioConfigHandlerFunc(nlpH.ReloadPresidioConfig)
```

---

### ✅ Task 7: Integration Testing (PRIORITY 5)

**Test Script**: `cicd/test_presidio_json.sh`

```bash
#!/bin/bash
# Test Presidio JSON Anonymization

set -e

echo "=== Presidio JSON Anonymization Tests ==="

# Test 1: OpenAI Chat Completions Format
echo "Test 1: OpenAI Chat Completions with PII"
RESPONSE=$(curl -s -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4",
    "messages": [
      {"role": "user", "content": "My email is john.doe@example.com and phone is 555-123-4567"}
    ]
  }')

echo "$RESPONSE"

# Verify email and phone are masked
if echo "$RESPONSE" | grep -q "john.doe@example.com"; then
    echo "❌ FAIL: Email not masked"
    exit 1
fi

if echo "$RESPONSE" | grep -q "555-123-4567"; then
    echo "❌ FAIL: Phone not masked"
    exit 1
fi

if echo "$RESPONSE" | grep -q "\*\*\*PII\*\*\*"; then
    echo "✅ PASS: PII masked successfully"
else
    echo "❌ FAIL: No PII markers found"
    exit 1
fi

# Test 2: JSON Structure Preserved
echo "Test 2: JSON Structure Preserved"
JSON_VALID=$(echo "$RESPONSE" | jq '.' 2>&1)
if [ $? -eq 0 ]; then
    echo "✅ PASS: JSON structure valid"
else
    echo "❌ FAIL: JSON structure corrupted"
    echo "$JSON_VALID"
    exit 1
fi

# Test 3: Non-JSON Content Fallback
echo "Test 3: Non-JSON Content Fallback"
RESPONSE=$(curl -s -X POST http://localhost:8080/test \
  -H "Content-Type: text/plain" \
  -d 'My email is test@example.com')

if echo "$RESPONSE" | grep -q "\*\*\*PII\*\*\*"; then
    echo "✅ PASS: Text mode fallback works"
else
    echo "❌ FAIL: Text mode fallback failed"
    exit 1
fi

echo "=== All Tests Passed ==="
```

**Run Tests**:
```bash
chmod +x cicd/test_presidio_json.sh
./cicd/test_presidio_json.sh
```

---

## Implementation Schedule

### Week 1 (Days 1-5)

**Day 1-2: Configuration Infrastructure**
- [ ] Task 1: Extend `presidio_config.h` with JSON structures
- [ ] Task 2: Implement `presidio_load_json_config()` in `presidio_config.c`
- [ ] Task 5: Create default configuration files
- [ ] **Milestone**: Configuration loading working

**Day 3-4: Core JSON Implementation**
- [ ] Task 3: Add `is_json_content_type()` to `sockproxy.c`
- [ ] Task 4: Implement `presidio_anonymize_json()` wrapper
- [ ] **Milestone**: JSON detection and routing working

**Day 5: Integration & Testing**
- [ ] Task 7: Create integration test script
- [ ] Run full test suite
- [ ] **Milestone**: Basic JSON anonymization functional

### Week 2 (Days 6-10)

**Day 6-7: API Endpoints**
- [ ] Task 6: Implement REST API endpoints
- [ ] Add hot-reload support
- [ ] **Milestone**: Runtime configuration management

**Day 8-9: Advanced Testing**
- [ ] Test with real OpenAI API requests
- [ ] Performance benchmarking
- [ ] Edge case testing (malformed JSON, large payloads)
- [ ] **Milestone**: Production-ready quality

**Day 10: Documentation & Deployment**
- [ ] Update operator documentation
- [ ] Create deployment guide
- [ ] Prepare release notes
- [ ] **Milestone**: Ready for production deployment

---

## Validation Checklist

### Functional Requirements
- [ ] JSON Content-Type automatically detected
- [ ] Field-specific rules applied (e.g., `$.messages[*].content`)
- [ ] JSON structure preserved after anonymization
- [ ] Fallback to text mode if JSON parsing fails
- [ ] Configuration loaded from files
- [ ] Hot-reload via SIGHUP or API

### Performance Requirements
- [ ] Latency overhead < 10ms per request
- [ ] Throughput matches text mode (~100 req/sec)
- [ ] Memory overhead < 2KB per request

### Quality Requirements
- [ ] No crashes with malformed JSON
- [ ] No memory leaks (valgrind clean)
- [ ] Thread-safe (concurrent requests)
- [ ] Comprehensive error handling
- [ ] Debug logging for troubleshooting

---

## Rollback Plan

If issues arise during deployment:

```bash
# Disable JSON mode via configuration
sudo vi /etc/loxilb/presidio.conf
# Set: enabled = false in [json] section

# Reload configuration
sudo kill -HUP $(pidof loxilb)

# Or restart loxilb
sudo systemctl restart loxilb

# Verify text mode still works
curl -X POST http://localhost:8080/test \
  -H "Content-Type: text/plain" \
  -d "test@example.com"
```

---

## Next Steps After Phase 2.1

Once JSON-aware anonymization is stable:

1. **Phase 2.2: Custom Pattern Recognition**
   - Register company-specific PII patterns (API keys, employee IDs)
   - Dynamic pattern registration via API
   
2. **Phase 2.3: Reversible Encryption**
   - Encryption mode for GDPR compliance
   - Deanonymization API with audit logging

3. **Phase 2.4: Batch Processing**
   - Streaming API for bulk operations
   - 3-5x throughput improvement

---

## Questions & Decisions

### Q1: Use json-c library or custom parser?
**Decision**: Start with simple string matching for Phase 1, migrate to json-c in Phase 2
**Rationale**: Faster initial implementation, proven library available for Phase 2

### Q2: Store JSON config in shared memory or separate file?
**Decision**: Store in shared memory (extend `presidio_config_shm_t`)
**Rationale**: Consistent with existing configuration pattern, supports hot-reload

### Q3: Fallback behavior when JSON parsing fails?
**Decision**: Fallback to text mode (configurable)
**Rationale**: Fail-open for availability, configurable for security

---

## Contact & Support

**Implementation Lead**: TBD  
**Code Review**: TBD  
**Testing**: TBD

**Slack Channel**: #presidio-v2-implementation  
**Documentation**: [PRESIDIO_V2_ADVANCED_FEATURES_DESIGN.md](PRESIDIO_V2_ADVANCED_FEATURES_DESIGN.md)

---

**Status**: ✅ Ready for Implementation
**Last Updated**: 2026-01-06
