# Presidio V2 Advanced Features - Implementation Design

## Document Information
- **Status**: Design Phase
- **Version**: 1.0
- **Last Updated**: 2026-01-05
- **Authors**: loxilb-enterprise team
- **Related Documents**: 
  - [PRESIDIO_V2_PHASE1_IMPLEMENTATION.md](PRESIDIO_V2_PHASE1_IMPLEMENTATION.md)
  - [PRESIDIO_V2_GRPC_CONNECTION_SUMMARY.md](PRESIDIO_V2_GRPC_CONNECTION_SUMMARY.md)
  - [PRESIDIO_V2_QUICK_REFERENCE.md](PRESIDIO_V2_QUICK_REFERENCE.md)

## Executive Summary

This document outlines the design for implementing four advanced Presidio V2 features that extend beyond the current `AnalyzeAndAnonymize` integration:

1. **JSON-Aware Anonymization** - Structure-preserving PII detection for JSON payloads
2. **Custom Pattern Recognition** - Domain-specific PII pattern registration
3. **Reversible Encryption** - GDPR-compliant encrypted anonymization with deanonymization capability
4. **Batch Processing** - High-throughput streaming for bulk operations

**Current State**: Production system uses only `AnalyzeAndAnonymize()` (1 of 10 available gRPC methods)  
**Target State**: Full utilization of Presidio V2 unified service capabilities

## Configuration Management Architecture

### Design Principles

**Key Requirements**:
1. **Flexibility** - No hardcoded limits, all constraints configurable
2. **Hot-Reload** - Configuration changes without service restart
3. **Hierarchy** - Clear precedence between config sources
4. **Validation** - Fail-fast with clear error messages
5. **Auditability** - All config changes logged

### Configuration Hierarchy

```
Priority (highest to lowest):
1. Runtime API calls (dynamic, session-specific)
   └─ /config/presidio/* endpoints
2. Environment variables (deployment-specific)
   └─ PRESIDIO_* prefix
3. Configuration files (persistent settings)
   └─ /etc/loxilb/presidio_*.json
4. Compiled defaults (fallback values)
   └─ presidio_config.h constants
```

**Resolution Example**:
```c
// Resolve max_custom_recognizers setting
int get_max_custom_recognizers() {
    // 1. Check API override (in-memory cache)
    if (api_config.max_custom_recognizers > 0) {
        return api_config.max_custom_recognizers;
    }
    
    // 2. Check environment variable
    char *env_val = getenv("PRESIDIO_MAX_CUSTOM_RECOGNIZERS");
    if (env_val) {
        return atoi(env_val);
    }
    
    // 3. Check config file
    if (file_config.max_custom_recognizers > 0) {
        return file_config.max_custom_recognizers;
    }
    
    // 4. Use compiled default
    return PRESIDIO_DEFAULT_MAX_CUSTOM_RECOGNIZERS;  // 100
}
```

### Configuration File Formats

#### Master Configuration: `/etc/loxilb/presidio.conf`
```ini
[general]
server_url = 172.31.45.219:50051
timeout_ms = 5000
max_retries = 3

[limits]
max_json_fields = 100
max_custom_recognizers = 200
max_batch_size = 1000
max_jsonpath_length = 256
max_regex_length = 1024

[json]
enabled = true
fields_config = /etc/loxilb/presidio_json_fields.json
response_scanning = true
fallback_to_text = true

[patterns]
enabled = true
patterns_file = /etc/loxilb/presidio_custom_patterns.json
reload_interval_sec = 300
validate_regex = true

[encryption]
enabled = false
mode = mask
key_source = vault
vault_url = https://vault.company.com:8200
vault_path = secret/presidio/encryption_key
key_rotation_days = 90
audit_log = /var/log/loxilb/presidio_audit.log

[batch]
enabled = false
max_batch_size = 1000
stream_timeout_ms = 60000
max_concurrent_batches = 10
```

#### JSON Field Mappings: `/etc/loxilb/presidio_json_fields.json`
```json
{
  "version": "1.0",
  "fields": [
    {
      "json_path": "$.user.email",
      "entity_types": ["EMAIL_ADDRESS"],
      "operator": "replace",
      "priority": "high",
      "always_scan": true
    },
    {
      "json_path": "$.messages[*].content",
      "entity_types": ["PERSON", "LOCATION", "EMAIL_ADDRESS"],
      "operator": "replace",
      "priority": "high"
    }
  ]
}
```

#### Custom Patterns: `/etc/loxilb/presidio_custom_patterns.json`
```json
{
  "version": "1.0",
  "recognizers": [
    {
      "name": "EMPLOYEE_ID",
      "entity_type": "EMPLOYEE_ID",
      "pattern": "EMP-\\d{5}",
      "score": 0.95,
      "language": "en",
      "context": ["employee", "staff", "personnel"]
    }
  ]
}
```

### Dynamic Configuration Data Structures

**Replace hardcoded arrays with dynamic allocation**:

```c
// OLD: Fixed size arrays
typedef struct {
    presidio_json_field_mapping_t field_mappings[32];  // ❌ Hardcoded limit
    int field_mappings_count;
} presidio_json_config_t;

// NEW: Dynamic allocation
typedef struct {
    presidio_json_field_mapping_t **field_mappings;  // ✅ Pointer to array
    int field_mappings_count;
    int field_mappings_capacity;  // Allocated size
} presidio_json_config_t;

// Allocation function
int presidio_json_config_init(presidio_json_config_t *config, int max_fields) {
    config->field_mappings = calloc(max_fields, sizeof(presidio_json_field_mapping_t*));
    if (!config->field_mappings) return -ENOMEM;
    
    config->field_mappings_count = 0;
    config->field_mappings_capacity = max_fields;
    return 0;
}

// Cleanup function
void presidio_json_config_free(presidio_json_config_t *config) {
    for (int i = 0; i < config->field_mappings_count; i++) {
        free(config->field_mappings[i]);
    }
    free(config->field_mappings);
    config->field_mappings = NULL;
    config->field_mappings_count = 0;
    config->field_mappings_capacity = 0;
}
```

**Dynamic string allocation**:

```c
// OLD: Fixed-size strings
typedef struct {
    char json_path[64];              // ❌ Truncates long paths
    char entity_types[8][64];        // ❌ Max 8 types
} presidio_json_field_mapping_t;

// NEW: Dynamic strings
typedef struct {
    char *json_path;                 // ✅ Dynamically allocated
    char **entity_types;             // ✅ Array of strings
    int entity_types_count;
    int entity_types_capacity;
} presidio_json_field_mapping_t;

// Helper functions
int presidio_field_mapping_set_path(presidio_json_field_mapping_t *mapping, 
                                     const char *path) {
    if (mapping->json_path) free(mapping->json_path);
    mapping->json_path = strdup(path);
    return (mapping->json_path != NULL) ? 0 : -ENOMEM;
}

int presidio_field_mapping_add_entity_type(presidio_json_field_mapping_t *mapping,
                                            const char *entity_type) {
    if (mapping->entity_types_count >= mapping->entity_types_capacity) {
        // Grow array
        int new_capacity = mapping->entity_types_capacity * 2;
        char **new_array = realloc(mapping->entity_types, 
                                   new_capacity * sizeof(char*));
        if (!new_array) return -ENOMEM;
        
        mapping->entity_types = new_array;
        mapping->entity_types_capacity = new_capacity;
    }
    
    mapping->entity_types[mapping->entity_types_count] = strdup(entity_type);
    if (!mapping->entity_types[mapping->entity_types_count]) return -ENOMEM;
    
    mapping->entity_types_count++;
    return 0;
}
```

### Configuration Loading & Parsing

#### 1. Configuration Loader (new file: `presidio_config_loader.c`)

```c
#include <json-c/json.h>
#include "presidio_config.h"

// Load master configuration
int presidio_load_config(const char *config_file, presidio_master_config_t *config) {
    // Parse INI file using libini or custom parser
    FILE *fp = fopen(config_file, "r");
    if (!fp) {
        LL_ERR("Failed to open config file: %s\n", config_file);
        return -ENOENT;
    }
    
    // Read [limits] section
    char line[512];
    char section[64] = {0};
    
    while (fgets(line, sizeof(line), fp)) {
        // Section header
        if (sscanf(line, "[%63[^]]]\n", section) == 1) {
            LL_DBG("Config section: %s\n", section);
            continue;
        }
        
        // Key-value pairs
        char key[128], value[256];
        if (sscanf(line, "%127[^=]=%255[^\n]\n", key, value) == 2) {
            presidio_config_set_value(config, section, key, value);
        }
    }
    
    fclose(fp);
    
    // Validate configuration
    return presidio_validate_config(config);
}

// Load JSON field mappings
int presidio_load_json_fields(const char *json_file, 
                               presidio_json_config_t *config) {
    // Parse JSON using json-c library
    struct json_object *root = json_object_from_file(json_file);
    if (!root) {
        LL_ERR("Failed to parse JSON fields file: %s\n", json_file);
        return -EINVAL;
    }
    
    // Extract "fields" array
    struct json_object *fields_array;
    if (!json_object_object_get_ex(root, "fields", &fields_array)) {
        LL_ERR("Missing 'fields' array in JSON config\n");
        json_object_put(root);
        return -EINVAL;
    }
    
    int field_count = json_object_array_length(fields_array);
    LL_DBG("Loading %d JSON field mappings\n", field_count);
    
    // Initialize config with dynamic allocation
    int max_fields = config->field_mappings_capacity;
    if (field_count > max_fields) {
        LL_WARN("Config has %d fields but limit is %d, truncating\n",
                field_count, max_fields);
        field_count = max_fields;
    }
    
    for (int i = 0; i < field_count; i++) {
        struct json_object *field = json_object_array_get_idx(fields_array, i);
        
        // Allocate new mapping
        presidio_json_field_mapping_t *mapping = calloc(1, sizeof(*mapping));
        if (!mapping) {
            LL_ERR("Failed to allocate field mapping\n");
            continue;
        }
        
        // Parse json_path
        struct json_object *path_obj;
        if (json_object_object_get_ex(field, "json_path", &path_obj)) {
            const char *path = json_object_get_string(path_obj);
            presidio_field_mapping_set_path(mapping, path);
        }
        
        // Parse entity_types array
        struct json_object *types_array;
        if (json_object_object_get_ex(field, "entity_types", &types_array)) {
            int types_count = json_object_array_length(types_array);
            
            for (int j = 0; j < types_count; j++) {
                struct json_object *type_obj = json_object_array_get_idx(types_array, j);
                const char *entity_type = json_object_get_string(type_obj);
                presidio_field_mapping_add_entity_type(mapping, entity_type);
            }
        }
        
        // Add to config
        config->field_mappings[config->field_mappings_count++] = mapping;
    }
    
    json_object_put(root);
    return 0;
}

// Load custom patterns
int presidio_load_custom_patterns(const char *json_file,
                                   presidio_custom_recognizer_t ***recognizers,
                                   int *recognizers_count) {
    struct json_object *root = json_object_from_file(json_file);
    if (!root) return -EINVAL;
    
    struct json_object *recognizers_array;
    if (!json_object_object_get_ex(root, "recognizers", &recognizers_array)) {
        json_object_put(root);
        return -EINVAL;
    }
    
    int count = json_object_array_length(recognizers_array);
    *recognizers = calloc(count, sizeof(presidio_custom_recognizer_t*));
    if (!*recognizers) {
        json_object_put(root);
        return -ENOMEM;
    }
    
    for (int i = 0; i < count; i++) {
        struct json_object *rec = json_object_array_get_idx(recognizers_array, i);
        presidio_custom_recognizer_t *recognizer = calloc(1, sizeof(*recognizer));
        
        // Parse fields (name, entity_type, pattern, score, etc.)
        struct json_object *name_obj, *pattern_obj, *score_obj;
        
        if (json_object_object_get_ex(rec, "name", &name_obj)) {
            const char *name = json_object_get_string(name_obj);
            recognizer->name = strdup(name);
        }
        
        if (json_object_object_get_ex(rec, "pattern", &pattern_obj)) {
            const char *pattern = json_object_get_string(pattern_obj);
            recognizer->regex_pattern = strdup(pattern);
        }
        
        if (json_object_object_get_ex(rec, "score", &score_obj)) {
            recognizer->score = json_object_get_double(score_obj);
        }
        
        (*recognizers)[i] = recognizer;
    }
    
    *recognizers_count = count;
    json_object_put(root);
    return 0;
}
```

#### 2. Configuration Validation

```c
// Validate configuration values
int presidio_validate_config(presidio_master_config_t *config) {
    int errors = 0;
    
    // Validate limits
    if (config->limits.max_json_fields < 1 || config->limits.max_json_fields > 10000) {
        LL_ERR("Invalid max_json_fields: %d (must be 1-10000)\n",
               config->limits.max_json_fields);
        errors++;
    }
    
    if (config->limits.max_custom_recognizers > 1000) {
        LL_WARN("Large max_custom_recognizers (%d) may impact performance\n",
                config->limits.max_custom_recognizers);
    }
    
    // Validate encryption settings
    if (config->encryption.enabled && config->encryption.mode == PRESIDIO_MODE_ENCRYPT) {
        if (config->encryption.key_source == KEY_SOURCE_VAULT) {
            if (!config->encryption.vault_url || strlen(config->encryption.vault_url) == 0) {
                LL_ERR("Encryption enabled with vault but vault_url not set\n");
                errors++;
            }
        } else if (config->encryption.key_source == KEY_SOURCE_ENV) {
            char *key = getenv("PRESIDIO_ENCRYPTION_KEY");
            if (!key || strlen(key) < 16) {
                LL_ERR("PRESIDIO_ENCRYPTION_KEY must be at least 16 characters\n");
                errors++;
            }
        }
    }
    
    // Validate regex patterns
    if (config->patterns.enabled && config->patterns.validate_regex) {
        presidio_custom_recognizer_t **recognizers;
        int count;
        
        if (presidio_load_custom_patterns(config->patterns.patterns_file,
                                          &recognizers, &count) == 0) {
            for (int i = 0; i < count; i++) {
                if (!presidio_validate_regex(recognizers[i]->regex_pattern)) {
                    LL_ERR("Invalid regex pattern in recognizer '%s': %s\n",
                           recognizers[i]->name, recognizers[i]->regex_pattern);
                    errors++;
                }
            }
        }
    }
    
    return (errors == 0) ? 0 : -EINVAL;
}

// Validate regex for ReDoS vulnerabilities
int presidio_validate_regex(const char *pattern) {
    // Simple ReDoS checks (catastrophic backtracking patterns)
    const char *redos_patterns[] = {
        "(a+)+",      // Nested quantifiers
        "(a*)*",      // Nested quantifiers
        "(a|a)*",     // Alternation with overlap
        NULL
    };
    
    for (int i = 0; redos_patterns[i]; i++) {
        if (strstr(pattern, redos_patterns[i])) {
            LL_ERR("ReDoS vulnerability detected: pattern contains '%s'\n",
                   redos_patterns[i]);
            return 0;
        }
    }
    
    return 1;
}
```

#### 3. Hot-Reload Support

```c
// Signal handler for configuration reload
void presidio_config_reload_handler(int signum) {
    if (signum == SIGHUP) {
        LL_INFO("Received SIGHUP, reloading Presidio configuration...\n");
        presidio_reload_config();
    }
}

// Reload configuration without restart
int presidio_reload_config(void) {
    presidio_master_config_t new_config = {0};
    
    // Load new configuration
    int rc = presidio_load_config("/etc/loxilb/presidio.conf", &new_config);
    if (rc != 0) {
        LL_ERR("Failed to reload config, keeping existing configuration\n");
        return rc;
    }
    
    // Validate new configuration
    rc = presidio_validate_config(&new_config);
    if (rc != 0) {
        LL_ERR("Invalid configuration, keeping existing configuration\n");
        return rc;
    }
    
    // Atomic swap (use read-write lock for thread safety)
    pthread_rwlock_wrlock(&presidio_config_lock);
    
    presidio_master_config_t old_config = global_presidio_config;
    global_presidio_config = new_config;
    
    pthread_rwlock_unlock(&presidio_config_lock);
    
    // Clean up old configuration
    presidio_config_cleanup(&old_config);
    
    LL_INFO("Presidio configuration reloaded successfully\n");
    
    // Re-register custom recognizers
    if (new_config.patterns.enabled) {
        presidio_register_custom_patterns_from_config(&new_config);
    }
    
    return 0;
}

// Thread-safe configuration access
int presidio_get_config_value_int(const char *section, const char *key, int default_val) {
    pthread_rwlock_rdlock(&presidio_config_lock);
    
    int value = default_val;
    // ... lookup value in global_presidio_config ...
    
    pthread_rwlock_unlock(&presidio_config_lock);
    return value;
}
```

### Configuration API Endpoints

#### Runtime Configuration Management

```go
// pkg/loxinet/presidio_config_api.go

// GET /config/presidio
// Get current configuration
func GetPresidioConfig(c *gin.Context) {
    config := GetGlobalPresidioConfig()
    c.JSON(200, config)
}

// PUT /config/presidio/limits
// Update runtime limits
func UpdatePresidioLimits(c *gin.Context) {
    var req struct {
        MaxJSONFields         int `json:"max_json_fields"`
        MaxCustomRecognizers  int `json:"max_custom_recognizers"`
        MaxBatchSize          int `json:"max_batch_size"`
    }
    
    if err := c.BindJSON(&req); err != nil {
        c.JSON(400, gin.H{"error": err.Error()})
        return
    }
    
    // Validate limits
    if req.MaxJSONFields < 1 || req.MaxJSONFields > 10000 {
        c.JSON(400, gin.H{"error": "max_json_fields must be 1-10000"})
        return
    }
    
    // Update configuration (thread-safe)
    C.presidio_set_config_int(C.CString("limits"), C.CString("max_json_fields"),
                              C.int(req.MaxJSONFields))
    
    c.JSON(200, gin.H{"status": "updated"})
}

// POST /config/presidio/reload
// Trigger hot-reload
func ReloadPresidioConfig(c *gin.Context) {
    rc := C.presidio_reload_config()
    if rc != 0 {
        c.JSON(500, gin.H{"error": "Failed to reload configuration"})
        return
    }
    
    c.JSON(200, gin.H{"status": "reloaded"})
}
```

### Default Configuration Values

**Add to `presidio_config.h`**:

```c
// Default limits (configurable via presidio.conf)
#define PRESIDIO_DEFAULT_MAX_JSON_FIELDS 100
#define PRESIDIO_DEFAULT_MAX_CUSTOM_RECOGNIZERS 100
#define PRESIDIO_DEFAULT_MAX_BATCH_SIZE 1000
#define PRESIDIO_DEFAULT_MAX_JSONPATH_LENGTH 256
#define PRESIDIO_DEFAULT_MAX_REGEX_LENGTH 1024
#define PRESIDIO_DEFAULT_MAX_ENTITY_TYPES_PER_FIELD 16

// Configuration structure
typedef struct {
    int max_json_fields;
    int max_custom_recognizers;
    int max_batch_size;
    int max_jsonpath_length;
    int max_regex_length;
} presidio_limits_t;

typedef struct {
    presidio_limits_t limits;
    presidio_json_settings_t json;
    presidio_pattern_settings_t patterns;
    presidio_encryption_settings_t encryption;
    presidio_batch_settings_t batch;
} presidio_master_config_t;

// Global configuration (protected by rwlock)
extern presidio_master_config_t global_presidio_config;
extern pthread_rwlock_t presidio_config_lock;
```

---

## Architecture Overview

### ✅ Current Unified Architecture (Production)

```
┌─────────────────────────────────────────────────────────────┐
│                     sockproxy.c                             │
│  ┌────────────────────────────────────────────────────┐     │
│  │  HTTP Request Processing                           │     │
│  │  - Body extraction (line 7586)                     │     │
│  │  - presidio_scan_v2() call (line 7623)             │     │
│  │  - Operator-based anonymization                    │     │
│  └────────────────────┬───────────────────────────────┘     │
└───────────────────────┼─────────────────────────────────────┘
                        │
                        ▼
┌─────────────────────────────────────────────────────────────┐
│           sockproxy_presidio.c (Unified C Layer)            │
│  ✅ presidio_scan_v2() - Combined analyze+anonymize         │
│  ✅ presidio_decrypt() - Deanonymization                    │
│  ✅ presidio_anonymize_json() - JSON structure-aware        │
│  ✅ presidio_register_custom_recognizer() - Custom patterns │
│  ✅ presidio_scan_batch() - Batch streaming                 │
└────────────────────────┬────────────────────────────────────┘
                         │
                         ▼
┌─────────────────────────────────────────────────────────────┐
│           pii_detection.go (Unified Go Bridge)              │
│  ✅ llb_presidio_analyze_and_anonymize() - line 509         │
│  ✅ llb_presidio_deanonymize() - line 573                   │
│  ✅ llb_presidio_anonymize_json() - line 639                │
│  ✅ llb_presidio_register_custom_recognizer() - line 709    │
│  ✅ llb_presidio_scan_batch() - line 737                    │
│  Uses: pb "presidio_pb" (unified protobuf package)          │
└────────────────────────┬────────────────────────────────────┘
                         │ gRPC/HTTP2 (presidio.proto)
                         ▼
┌─────────────────────────────────────────────────────────────┐
│         Presidio Unified Server (172.31.45.219:50051)       │
│  All 10 RPCs available through single gRPC service          │
└─────────────────────────────────────────────────────────────┘
```

### Remaining Integration Work

```
┌─────────────────────────────────────────────────────────────┐
│                     sockproxy.c                             │
│  ┌────────────────────────────────────────────────────┐     │
│  │  NEW: Content-Type Detection                       │     │
│  │  ├─ application/json → presidio_anonymize_json()   │     │
│  │  ├─ text/* → presidio_scan_v2() [existing]         │     │
│  │  └─ batch mode → presidio_scan_batch()             │     │
│  └────────────────────────────────────────────────────┘     │
│                                                             │
│  ┌────────────────────────────────────────────────────┐     │
│  │  NEW: Encryption Mode Support                      │     │
│  │  - PRESIDIO_MODE_ENCRYPT flag                      │     │
│  │  - Store encrypted context for audit               │     │
│  └────────────────────────────────────────────────────┘     │
└───────────────────────┬─────────────────────────────────────┘
                        │
                        ▼
┌─────────────────────────────────────────────────────────────┐
│           sockproxy_presidio_v2.c (Enhanced)                │
│  EXISTING: llb_presidio_analyze_and_anonymize()             │
│  NEW FUNCTIONS:                                             │
│  ├─ llb_presidio_anonymize_json()         (line 382)        │
│  ├─ llb_presidio_deanonymize()            (line 331)        │
│  ├─ llb_presidio_scan_batch()             (line 477)        │
│  └─ llb_presidio_register_custom_recognizer() (line 428)    │
└────────────────────────┬────────────────────────────────────┘
                         │
                         ▼
┌─────────────────────────────────────────────────────────────┐
│           pii_v2.go (Enhanced Go Bridge)                    │
│  EXISTING: llb_presidio_analyze_and_anonymize (line 197)    │
│  ACTIVATE EXISTING IMPLEMENTATIONS:                         │
│  ├─ llb_presidio_anonymize_json          (line 291)         │
│  ├─ llb_presidio_deanonymize             (line 244)         │
│  ├─ llb_presidio_scan_batch              (line 432)         │
│  └─ llb_presidio_register_custom_recognizer (line 361)      │
│                                                             │
│  NEW: Configuration & State Management                      │
│  ├─ Custom recognizer registry (in-memory cache)            │
│  ├─ Encryption key management                               │
│  └─ Batch streaming handlers                                │
└────────────────────────┬────────────────────────────────────┘
                         │ gRPC/HTTP2
                         ▼
┌─────────────────────────────────────────────────────────────┐
│         Presidio V2 Server (Enhanced Usage)                 │
│  CURRENTLY USED: AnalyzeAndAnonymize                        │
│  PHASE 2 ADDITIONS:                                         │
│  ├─ AnonymizeJSON          (structure-aware)                │
│  ├─ Deanonymize            (encryption/decryption)          │
│  ├─ AnonymizeBatch         (streaming)                      │
│  └─ RegisterCustomRecognizer (custom patterns)              │
└─────────────────────────────────────────────────────────────┘
```

## Feature 1: JSON-Aware Anonymization

### Problem Statement
Current text-based anonymization treats JSON as plain text, which can:
- **Corrupt JSON structure** - Replacing PII may break quotes, braces, commas
- **Miss context** - Cannot apply field-specific rules (e.g., "email" field should always mask EMAIL_ADDRESS)
- **Inefficient** - Scans entire JSON string instead of targeted fields

### ✅ Implementation Status

**Go Layer**: `pii_detection.go` (line 639-698)
- ✅ CGO export: `llb_presidio_anonymize_json`
- ✅ gRPC call: Uses unified `client.AnonymizeJSON()`
- ✅ Field mapping: Converts C structs to protobuf
- ✅ Error handling: Comprehensive error paths

**C Layer**: `sockproxy_presidio.c` (line 914-967)
- ✅ C wrapper: `presidio_anonymize_json()`
- ✅ Operator integration: Supports all anonymization operators
- ✅ Memory management: Proper allocation/freeing

**Remaining Work**: Integration into sockproxy.c HTTP request processing

### Solution Design

#### 1.1 Content-Type Detection (sockproxy.c)

**Location**: [loxilb-ebpf/common/sockproxy.c](loxilb-ebpf/common/sockproxy.c#L7620-7650)

```c
// NEW: Add after line 7620
static int is_json_content(char *headers, int headers_len) {
    // Search for "Content-Type: application/json"
    const char *content_type = "Content-Type:";
    const char *json_type = "application/json";
    
    char *ct_header = strnstr(headers, content_type, headers_len);
    if (!ct_header) return 0;
    
    char *line_end = strnstr(ct_header, "\r\n", headers_len - (ct_header - headers));
    if (!line_end) return 0;
    
    return (strnstr(ct_header, json_type, line_end - ct_header) != NULL);
}

// MODIFY: Replace presidio_scan_v2() call at line 7652
if (is_json_content(headers, headers_len)) {
    // JSON-aware anonymization (use loaded configuration)
    presidio_json_config_t *json_config = presidio_get_json_config();  // Thread-safe access
    
    if (json_config && json_config->field_mappings_count > 0) {
        // Check if config needs reload (file changed)
        if (presidio_json_config_needs_reload(json_config)) {
            LL_INFO("JSON config file changed, reloading...\n");
            presidio_reload_json_config();
            json_config = presidio_get_json_config();
        }
        
        scan_rc = presidio_anonymize_json(body_start, body_len, &ops, 
                                           json_config, &scan_result_v2);
        
        LL_DBG("JSON anonymization: scanned %d fields, found %d entities\n",
               json_config->field_mappings_count,
               scan_result_v2 ? scan_result_v2->entity_count : 0);
    } else {
        // Fallback to text mode if JSON config not available
        LL_WARN("JSON config not loaded, falling back to text mode\n");
        scan_rc = presidio_scan_v2(body_start, body_len, &ops, &scan_result_v2);
    }
} else {
    // Text-based anonymization (existing)
    scan_rc = presidio_scan_v2(body_start, body_len, &ops, &scan_result_v2);
}
```

**New Data Structure**: Add to `presidio_config.h`

```c
// Dynamic JSON field mapping (no hardcoded sizes)
typedef struct {
    char *json_path;                 // Dynamically allocated JSONPath expression
    char **entity_types;             // Array of entity type strings (dynamic)
    int entity_types_count;
    int entity_types_capacity;       // Allocated size for growth
    char *operator;                  // Optional: custom operator for this field
    int priority;                    // 0=low, 1=medium, 2=high
    int always_scan;                 // 1=scan regardless of heuristics
} presidio_json_field_mapping_t;

typedef struct {
    presidio_json_field_mapping_t **field_mappings;  // Dynamic array of pointers
    int field_mappings_count;
    int field_mappings_capacity;     // Allocated size (from config: max_json_fields)
    int preserve_structure;          // 1=keep JSON valid, 0=allow malformed
    char *config_file_path;          // Path to JSON fields config file
    time_t config_mtime;             // Last modified time for hot-reload
} presidio_json_config_t;

// Initialization and cleanup functions
int presidio_json_config_init(presidio_json_config_t *config, int max_fields);
void presidio_json_config_free(presidio_json_config_t *config);
int presidio_json_config_add_field(presidio_json_config_t *config,
                                    const char *json_path,
                                    const char **entity_types,
                                    int entity_types_count);
int presidio_json_config_load_from_file(presidio_json_config_t *config,
                                         const char *config_file);
```

**Configuration Loading**:

```c
// Load JSON field mappings from configuration file
int presidio_json_config_load_from_file(presidio_json_config_t *config,
                                         const char *config_file) {
    // Get max_json_fields from master configuration
    int max_fields = presidio_get_config_value_int("limits", "max_json_fields",
                                                    PRESIDIO_DEFAULT_MAX_JSON_FIELDS);
    
    // Initialize config with dynamic allocation
    int rc = presidio_json_config_init(config, max_fields);
    if (rc != 0) return rc;
    
    // Parse JSON file and populate field_mappings
    rc = presidio_load_json_fields(config_file, config);
    if (rc != 0) {
        presidio_json_config_free(config);
        return rc;
    }
    
    // Store config file path for hot-reload
    config->config_file_path = strdup(config_file);
    
    // Get file modification time
    struct stat st;
    if (stat(config_file, &st) == 0) {
        config->config_mtime = st.st_mtime;
    }
    
    LL_INFO("Loaded %d JSON field mappings from %s\n",
            config->field_mappings_count, config_file);
    
    return 0;
}
```

#### 1.2 Go Bridge (pii_detection.go)

**Location**: [pkg/loxinet/pii_detection.go](pkg/loxinet/pii_detection.go#L639-698)

**Status**: ✅ **Fully Implemented** - Function `llb_presidio_anonymize_json` exists in unified codebase

**Implementation Details**:
1. ✅ **CGO Export**: Function exported at line 639
2. ✅ **Field mapping conversion**: Lines 650-675 convert C structs to protobuf
3. ✅ **gRPC call**: Uses unified `client.AnonymizeJSON()` at line 683
4. ✅ **Error handling**: Comprehensive error handling lines 684-698

**C Wrapper**:
```c
// sockproxy_presidio.c - ALREADY IMPLEMENTED
int presidio_anonymize_json(
    const char *json_content,
    int content_len,
    presidio_operators_t *ops,
    presidio_json_config_t *json_config,
    pii_scan_result_v2_t **result
) {
    // Convert json_config to C string (JSON format)
    char config_json[4096] = {0};
    // ... serialize json_config to JSON string
    
    // Call Go bridge
    void *go_result = llb_presidio_anonymize_json(
        json_content,
        "en",
        config_json,  // Field mappings as JSON
        operators
    );
    
    // Convert response (same as analyze_and_anonymize)
    return convert_go_result_to_v2(go_result);
}
```

#### 1.3 Configuration Management

**API Endpoint**: Add to [api/loxinlp/loxinlp.go](api/loxinlp/loxinlp.go)

```go
// POST /config/presidio/json-fields
// Register JSON field mappings for automatic detection
type PresidioJSONFieldConfig struct {
    JSONPath     string   `json:"json_path"`     // "$.user.email"
    EntityTypes  []string `json:"entity_types"`  // ["EMAIL_ADDRESS"]
    AlwaysMask   bool     `json:"always_mask"`   // true=mask regardless of detection
}
```

### Performance Impact
- **Latency**: +5-10ms per request (JSON parsing overhead)
- **Accuracy**: 95%+ (avoids JSON corruption)
- **Throughput**: Same as text mode (no additional gRPC calls)

---

## Feature 2: Custom Pattern Recognition

### Problem Statement
Presidio detects standard PII (email, phone, SSN) but misses:
- **Company-specific identifiers** - Employee IDs, customer numbers, API keys
- **Domain patterns** - Internal document references, project codes
- **Regional formats** - Non-US phone numbers, local ID formats

### Solution Design

#### 2.1 Initialization Hook (sockproxy.c)

**Location**: Add to `presidio_init_v2()` in [loxilb-ebpf/common/sockproxy.c](loxilb-ebpf/common/sockproxy.c)

```c
// NEW: Custom recognizer registration at startup (load from config)
int presidio_register_custom_patterns(void) {
    // Get custom patterns configuration file path
    const char *patterns_file = presidio_get_config_value_str("patterns",
                                                               "patterns_file",
                                                               "/etc/loxilb/presidio_custom_patterns.json");
    
    // Check if custom patterns are enabled
    int patterns_enabled = presidio_get_config_value_int("patterns",
                                                          "enabled",
                                                          0);
    
    if (!patterns_enabled) {
        LL_INFO("Custom patterns disabled in configuration\n");
        return 0;
    }
    
    // Load recognizers from configuration file
    presidio_recognizer_registry_t *registry = presidio_get_recognizer_registry();
    
    int rc = presidio_registry_load_from_file(registry, patterns_file);
    if (rc != 0) {
        LL_ERR("Failed to load custom patterns from %s: %d\n", patterns_file, rc);
        // Don't fail initialization, just warn
        return 0;
    }
    
    // Register each recognizer with Presidio server via gRPC
    pthread_rwlock_rdlock(&registry->lock);
    
    for (int i = 0; i < registry->recognizers_count; i++) {
        presidio_custom_recognizer_t *recognizer = registry->recognizers[i];
        
        // Call llb_presidio_register_custom_recognizer() via Go bridge
        rc = presidio_register_recognizer_with_server(recognizer);
        if (rc != 0) {
            LL_WARN("Failed to register recognizer '%s' with Presidio server: %d\n",
                    recognizer->name, rc);
        } else {
            LL_DBG("Registered custom recognizer: %s (pattern: %s, score: %.2f)\n",
                   recognizer->name, recognizer->regex_pattern, recognizer->score);
        }
    }
    
    pthread_rwlock_unlock(&registry->lock);
    
    LL_INFO("Registered %d custom recognizers from %s\n",
            registry->recognizers_count, patterns_file);
    
    return 0;
}

// MODIFY: Call from presidio_init_v2()
int presidio_init_v2(void) {
    int rc = llb_presidio_v2_init(...);
    if (rc == 0) {
        rc = presidio_register_custom_patterns();
    }
    return rc;
}
```

**New Data Structure**: Add to `presidio_config.h`

```c
// Dynamic custom recognizer (no hardcoded limits)
typedef struct {
    char *name;                      // Recognizer identifier (dynamic string)
    char *entity_type;               // Entity type to assign
    char *regex_pattern;             // Regex pattern (supports long patterns)
    float score;                     // Confidence score (0.0-1.0)
    char *language;                  // Language code ("en", "es", etc.)
    char **context_words;            // Array of context word strings (dynamic)
    int context_words_count;
    int context_words_capacity;      // Allocated size
    time_t registered_at;            // Registration timestamp
    char *registered_by;             // User/process that registered this
} presidio_custom_recognizer_t;

// Custom recognizer registry
typedef struct {
    presidio_custom_recognizer_t **recognizers;  // Dynamic array
    int recognizers_count;
    int recognizers_capacity;        // From config: max_custom_recognizers
    pthread_rwlock_t lock;           // Thread-safe access
} presidio_recognizer_registry_t;

// Registry management functions
int presidio_registry_init(presidio_recognizer_registry_t *registry, int max_recognizers);
void presidio_registry_free(presidio_recognizer_registry_t *registry);
int presidio_registry_add(presidio_recognizer_registry_t *registry,
                          presidio_custom_recognizer_t *recognizer);
int presidio_registry_remove(presidio_recognizer_registry_t *registry,
                             const char *recognizer_name);
int presidio_registry_find(presidio_recognizer_registry_t *registry,
                           const char *recognizer_name,
                           presidio_custom_recognizer_t **out_recognizer);
int presidio_registry_load_from_file(presidio_recognizer_registry_t *registry,
                                     const char *config_file);
```

**Configuration Loading**:

```c
// Load custom recognizers from configuration file
int presidio_registry_load_from_file(presidio_recognizer_registry_t *registry,
                                     const char *config_file) {
    // Get max_custom_recognizers from configuration
    int max_recognizers = presidio_get_config_value_int("limits",
                                                         "max_custom_recognizers",
                                                         PRESIDIO_DEFAULT_MAX_CUSTOM_RECOGNIZERS);
    
    // Initialize registry
    int rc = presidio_registry_init(registry, max_recognizers);
    if (rc != 0) return rc;
    
    // Load recognizers from JSON file
    presidio_custom_recognizer_t **recognizers = NULL;
    int recognizers_count = 0;
    
    rc = presidio_load_custom_patterns(config_file, &recognizers, &recognizers_count);
    if (rc != 0) {
        LL_ERR("Failed to load custom patterns from %s: %d\n", config_file, rc);
        return rc;
    }
    
    // Add recognizers to registry
    for (int i = 0; i < recognizers_count; i++) {
        rc = presidio_registry_add(registry, recognizers[i]);
        if (rc != 0) {
            LL_WARN("Failed to add recognizer '%s': %d\n",
                    recognizers[i]->name, rc);
        }
    }
    
    free(recognizers);  // Array itself (not individual recognizers)
    
    LL_INFO("Loaded %d/%d custom recognizers from %s\n",
            registry->recognizers_count, recognizers_count, config_file);
    
    return 0;
}
```

#### 2.2 Dynamic Registration API

**API Endpoint**: Add to [api/loxinlp/loxinlp.go](api/loxinlp/loxinlp.go)

```go
// POST /config/presidio/recognizers
// Register custom PII pattern at runtime
type CustomRecognizerRequest struct {
    Name        string   `json:"name"`         // "EMPLOYEE_ID"
    EntityType  string   `json:"entity_type"`  // "EMPLOYEE_ID"
    Pattern     string   `json:"pattern"`      // "EMP-\\d{5}"
    Score       float32  `json:"score"`        // 0.95
    Language    string   `json:"language"`     // "en"
    Context     []string `json:"context"`      // ["employee", "staff"]
}
```

**Implementation**: Call `llb_presidio_register_custom_recognizer()` from API handler

#### 2.3 Configuration File Support

**File**: `/etc/loxilb/presidio_custom_patterns.json`

```json
{
  "custom_recognizers": [
    {
      "name": "EMPLOYEE_ID",
      "entity_type": "EMPLOYEE_ID",
      "pattern": "EMP-\\d{5}",
      "score": 0.95,
      "language": "en"
    },
    {
      "name": "API_KEY",
      "entity_type": "API_KEY",
      "pattern": "sk_[a-zA-Z0-9]{32}",
      "score": 0.99,
      "language": "en",
      "context": ["key", "token", "secret"]
    }
  ]
}
```

**Load at Startup**: Parse JSON and call `presidio_register_recognizer()` for each entry

### Performance Impact
- **Initialization**: +100-200ms (one-time at startup)
- **Runtime**: Negligible (Presidio server caches recognizers)
- **Limit**: Max 100 custom recognizers per instance

---

## Feature 3: Reversible Encryption (Deanonymization)

### Problem Statement
Current anonymization is **irreversible** - once PII is masked with `***PII***`, original data is lost. This prevents:
- **Audit trails** - Compliance officers cannot review original data
- **GDPR compliance** - Data subject access requests cannot be fulfilled
- **Debugging** - Support teams cannot investigate issues with real data

### Solution Design

#### 3.1 Encryption Mode Configuration

**Config File**: Add to [options/presidio_config.h](options/presidio_config.h)

```c
typedef enum {
    PRESIDIO_MODE_MASK = 0,      // Irreversible masking (existing)
    PRESIDIO_MODE_ENCRYPT = 1,   // Reversible encryption (new)
    PRESIDIO_MODE_REDACT = 2     // Complete removal (new)
    PRESIDIO_MODE_HASH = 3       // One-way hash (for analytics)
} presidio_mode_t;

typedef enum {
    KEY_SOURCE_ENV = 0,          // Environment variable
    KEY_SOURCE_FILE = 1,         // File on disk
    KEY_SOURCE_VAULT = 2         // HashiCorp Vault or similar
} presidio_key_source_t;

typedef struct {
    int enabled;                     // 1=encryption enabled, 0=disabled
    presidio_mode_t mode;            // Anonymization mode
    presidio_key_source_t key_source;// Where to load encryption key
    char *encryption_key;            // Key (dynamically loaded based on key_source)
    char *vault_url;                 // Vault URL (if key_source=KEY_SOURCE_VAULT)
    char *vault_path;                // Vault secret path
    char *key_file_path;             // Key file path (if key_source=KEY_SOURCE_FILE)
    int key_rotation_days;           // Days between key rotations
    time_t key_loaded_at;            // Timestamp when key was loaded
    int store_metadata;              // 1=save context for deanonymization
    char *audit_log_path;            // Path to audit log file
    FILE *audit_log_fp;              // Open file handle for audit log
} presidio_encryption_config_t;

// Encryption configuration functions
int presidio_encryption_config_init(presidio_encryption_config_t *config);
void presidio_encryption_config_free(presidio_encryption_config_t *config);
int presidio_encryption_load_key(presidio_encryption_config_t *config);
int presidio_encryption_rotate_key(presidio_encryption_config_t *config);
int presidio_encryption_needs_key_rotation(presidio_encryption_config_t *config);
```

**Key Loading Implementation**:

```c
// Load encryption key based on configured source
int presidio_encryption_load_key(presidio_encryption_config_t *config) {
    if (!config->enabled) return 0;
    
    // Free existing key if already loaded
    if (config->encryption_key) {
        memset(config->encryption_key, 0, strlen(config->encryption_key));
        free(config->encryption_key);
        config->encryption_key = NULL;
    }
    
    switch (config->key_source) {
        case KEY_SOURCE_ENV: {
            // Load from environment variable
            char *key = getenv("PRESIDIO_ENCRYPTION_KEY");
            if (!key) {
                LL_ERR("PRESIDIO_ENCRYPTION_KEY not set\n");
                return -EINVAL;
            }
            
            if (strlen(key) < 16) {
                LL_ERR("Encryption key must be at least 16 characters\n");
                return -EINVAL;
            }
            
            config->encryption_key = strdup(key);
            LL_INFO("Loaded encryption key from environment\n");
            break;
        }
        
        case KEY_SOURCE_FILE: {
            // Load from file
            FILE *fp = fopen(config->key_file_path, "r");
            if (!fp) {
                LL_ERR("Failed to open key file: %s\n", config->key_file_path);
                return -ENOENT;
            }
            
            char key_buffer[128] = {0};
            if (!fgets(key_buffer, sizeof(key_buffer), fp)) {
                LL_ERR("Failed to read key from file\n");
                fclose(fp);
                return -EIO;
            }
            fclose(fp);
            
            // Trim newline
            key_buffer[strcspn(key_buffer, "\n")] = 0;
            
            if (strlen(key_buffer) < 16) {
                LL_ERR("Encryption key in file must be at least 16 characters\n");
                return -EINVAL;
            }
            
            config->encryption_key = strdup(key_buffer);
            memset(key_buffer, 0, sizeof(key_buffer));  // Clear buffer
            
            LL_INFO("Loaded encryption key from file: %s\n", config->key_file_path);
            break;
        }
        
        case KEY_SOURCE_VAULT: {
            // Load from HashiCorp Vault (requires vault client library)
            // TODO: Implement vault integration
            LL_ERR("Vault key source not yet implemented\n");
            return -ENOSYS;
        }
        
        default:
            LL_ERR("Unknown key source: %d\n", config->key_source);
            return -EINVAL;
    }
    
    config->key_loaded_at = time(NULL);
    return 0;
}

// Check if key rotation is needed
int presidio_encryption_needs_key_rotation(presidio_encryption_config_t *config) {
    if (!config->enabled || config->key_rotation_days <= 0) {
        return 0;
    }
    
    time_t now = time(NULL);
    time_t days_since_load = (now - config->key_loaded_at) / (24 * 3600);
    
    return (days_since_load >= config->key_rotation_days);
}
```

**Environment Variable**: `PRESIDIO_ENCRYPTION_KEY=your-16-char-key` (if key_source=env)

#### 3.2 Encryption Flow (sockproxy.c)

```c
// MODIFY: Line 7652 - Add encryption mode support
presidig_encryption_config_t *enc_config = presidio_get_encryption_config();

if (enc_config && enc_config->enabled && enc_config->mode == PRESIDIO_MODE_ENCRYPT) {
    // Check if key rotation is needed
    if (presidio_encryption_needs_key_rotation(enc_config)) {
        LL_WARN("Encryption key needs rotation (age: %ld days)\n",
                (time(NULL) - enc_config->key_loaded_at) / (24 * 3600));
        // Alert but continue (rotation should be done via admin API)
    }
    
    // Set encryption operator
    ops.default_op.type = PRESIDIO_OP_ENCRYPT;
    
    // Build encryption params JSON with actual key
    snprintf(ops.default_op.params, sizeof(ops.default_op.params) - 1,
             "{\"key\":\"%s\",\"algorithm\":\"AES-256-GCM\"}",
             enc_config->encryption_key);
    
    LL_DBG("Using encryption mode for PII anonymization\n");
}

// After anonymization (line 7700+)
if (enc_config && enc_config->enabled && 
    enc_config->store_metadata && scan_result_v2) {
    // Store encrypted context for later deanonymization
    int rc = presidio_store_encrypted_context(
        request_id,                       // Unique request identifier
        scan_result_v2->original_text,
        scan_result_v2->anonymized_text,
        scan_result_v2->entities,
        scan_result_v2->entity_count,
        enc_config->encryption_key
    );
    
    if (rc != 0) {
        LL_WARN("Failed to store encrypted context for request %s: %d\n",
                request_id, rc);
    } else {
        LL_DBG("Stored encrypted context for request %s (%d entities)\n",
               request_id, scan_result_v2->entity_count);
    }
}
```

#### 3.3 Deanonymization API

**API Endpoint**: Add to [api/loxinlp/loxinlp.go](api/loxinlp/loxinlp.go)

```go
// POST /presidio/deanonymize
// Decrypt previously encrypted PII (requires admin role)
type DeanonymizeRequest struct {
    EncryptedText string `json:"encrypted_text"`  // Encrypted result
    RequestID     string `json:"request_id"`      // Original request ID
    Reason        string `json:"reason"`          // Audit trail reason
}

type DeanonymizeResponse struct {
    OriginalText string `json:"original_text"`
    AuditLog     string `json:"audit_log"`       // Logged access
}
```

**Implementation**:
```go
func HandleDeanonymize(req *DeanonymizeRequest) (*DeanonymizeResponse, error) {
    // 1. Verify admin authorization
    if !req.IsAdmin() {
        return nil, errors.New("Unauthorized: admin role required")
    }
    
    // 2. Log audit trail
    auditLog := fmt.Sprintf("[%s] Admin %s accessed PII for request %s: %s",
        time.Now(), req.UserID, req.RequestID, req.Reason)
    logAudit(auditLog)
    
    // 3. Call deanonymization
    encryptionKey := os.Getenv("PRESIDIO_ENCRYPTION_KEY")
    originalText := C.llb_presidio_deanonymize(
        C.CString(req.EncryptedText),
        C.CString(encryptionKey),
    )
    defer C.free(unsafe.Pointer(originalText))
    
    return &DeanonymizeResponse{
        OriginalText: C.GoString(originalText),
        AuditLog:     auditLog,
    }, nil
}
```

#### 3.4 Key Management

**Security Requirements**:
1. **Key Storage**: Use environment variable or secure vault (e.g., HashiCorp Vault)
2. **Key Rotation**: Support key versioning for re-encryption
3. **Access Control**: Deanonymization requires admin role + audit logging
4. **Encryption Standard**: AES-256-GCM for encryption

**Key Configuration**:
```bash
# /etc/loxilb/presidio.conf
export PRESIDIO_ENCRYPTION_KEY="your-secure-key-16-chars"
export PRESIDIO_ENCRYPTION_MODE="encrypt"  # or "mask"
```

### Performance Impact
- **Encryption Overhead**: +2-5ms per request (AES encryption)
- **Storage**: +500 bytes per request (encrypted context)
- **Deanonymization**: 10-20ms (admin-only operation)

### Compliance Benefits
- ✅ **GDPR Article 15** - Data subject access requests
- ✅ **SOC 2 Type II** - Audit trail for PII access
- ✅ **HIPAA** - Protected health information recovery
- ✅ **CCPA** - Consumer data access rights

---

## Feature 4: Batch Processing

### Problem Statement
Current implementation processes **one request at a time**, which is inefficient for:
- **Log anonymization** - Processing thousands of log files
- **Data lake scanning** - Bulk data discovery
- **Analytics pipelines** - High-throughput streaming

**Current Throughput**: ~100 requests/sec (limited by sequential gRPC calls)  
**Target Throughput**: 300-500 requests/sec (with streaming)

### Solution Design

#### 4.1 Batch API Implementation

**New Function**: Add to [loxilb-ebpf/common/sockproxy.c](loxilb-ebpf/common/sockproxy.c)

```c
// NEW: Batch processing function
int presidio_scan_batch(
    const char **texts,          // Array of text pointers
    int *text_lengths,           // Array of lengths
    int batch_size,              // Number of texts
    presidio_operators_t *ops,
    pii_scan_result_v2_t ***results  // Output: array of results
) {
    if (batch_size <= 0 || batch_size > 1000) {
        LL_DBG("Invalid batch_size: %d (max 1000)\n", batch_size);
        return -1;
    }
    
    // Allocate results array
    *results = (pii_scan_result_v2_t**)malloc(sizeof(pii_scan_result_v2_t*) * batch_size);
    if (!*results) return -1;
    
    // Call Go bridge with streaming
    void *go_stream = llb_presidio_scan_batch_start();
    
    for (int i = 0; i < batch_size; i++) {
        // Send request
        llb_presidio_scan_batch_send(go_stream, texts[i], text_lengths[i], operators);
        
        // Receive response (async)
        (*results)[i] = llb_presidio_scan_batch_recv(go_stream);
    }
    
    llb_presidio_scan_batch_close(go_stream);
    
    return 0;
}
```

#### 4.2 Go Bridge Streaming (pii_v2.go)

**Location**: [pkg/loxinet/pii_v2.go](pkg/loxinet/pii_v2.go#L432-534)

**Status**: ✅ **Already Implemented** - Streaming logic exists (lines 474-534)

**Required Changes**: Expose streaming functions to C

```go
// ADD: Streaming state management
type BatchStream struct {
    stream    pb.PresidioService_AnonymizeBatchClient
    ctx       context.Context
    cancel    context.CancelFunc
    responses chan *C.pii_scan_result_v2_t
}

//export llb_presidio_scan_batch_start
func llb_presidio_scan_batch_start() unsafe.Pointer {
    ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
    
    stream, err := grpcClient.AnonymizeBatch(ctx)
    if err != nil {
        cancel()
        return nil
    }
    
    batchStream := &BatchStream{
        stream:    stream,
        ctx:       ctx,
        cancel:    cancel,
        responses: make(chan *C.pii_scan_result_v2_t, 100),
    }
    
    // Start receiver goroutine
    go func() {
        for {
            resp, err := stream.Recv()
            if err != nil {
                close(batchStream.responses)
                return
            }
            result := convertAnonymizeResponseToV2(resp)
            batchStream.responses <- result
        }
    }()
    
    return unsafe.Pointer(batchStream)
}

//export llb_presidio_scan_batch_send
func llb_presidio_scan_batch_send(streamPtr unsafe.Pointer, text *C.char, operators *C.char) C.int {
    stream := (*BatchStream)(streamPtr)
    
    req := &pb.AnonymizeRequest{
        Text:      C.GoString(text),
        Language:  "en",
        Operators: parseOperators(C.GoString(operators)),
    }
    
    if err := stream.stream.Send(req); err != nil {
        return C.int(-1)
    }
    return C.int(0)
}

//export llb_presidio_scan_batch_recv
func llb_presidio_scan_batch_recv(streamPtr unsafe.Pointer) *C.pii_scan_result_v2_t {
    stream := (*BatchStream)(streamPtr)
    result, ok := <-stream.responses
    if !ok {
        return nil
    }
    return result
}

//export llb_presidio_scan_batch_close
func llb_presidio_scan_batch_close(streamPtr unsafe.Pointer) {
    stream := (*BatchStream)(streamPtr)
    stream.stream.CloseSend()
    stream.cancel()
}
```

#### 4.3 Batch API Endpoint

**API Endpoint**: Add to [api/loxinlp/loxinlp.go](api/loxinlp/loxinlp.go)

```go
// POST /presidio/batch
// Process multiple texts in one call
type BatchAnonymizeRequest struct {
    Texts     []string            `json:"texts"`      // Up to 1000 texts
    Operators map[string]Operator `json:"operators"`  // Anonymization rules
}

type BatchAnonymizeResponse struct {
    Results []AnonymizeResult `json:"results"`
    Stats   BatchStats        `json:"stats"`
}

type BatchStats struct {
    TotalTexts      int     `json:"total_texts"`
    ProcessedTexts  int     `json:"processed_texts"`
    FailedTexts     int     `json:"failed_texts"`
    TotalEntities   int     `json:"total_entities"`
    ProcessingTimeMs int64  `json:"processing_time_ms"`
    Throughput      float64 `json:"throughput_per_sec"`
}
```

### Performance Impact
- **Throughput**: 3-5x improvement (300-500 requests/sec)
- **Latency**: Reduced by 60% (amortized gRPC overhead)
- **Memory**: +10MB per 1000 texts (streaming buffers)
- **CPU**: Same (server-side processing unchanged)

### Use Cases
1. **Log Anonymization**: Process application logs before storage
2. **Data Migration**: Anonymize data during database transfers
3. **Analytics**: Bulk PII detection in data warehouses
4. **Compliance Scans**: Periodic scanning of document repositories

---

## Implementation Roadmap

### Phase 2.1: JSON-Aware Anonymization (HIGH PRIORITY)
**Timeline**: Week 1-2  
**Complexity**: Medium  
**Risk**: Low (isolated feature)

**Tasks**:
- [ ] Add `presidio_json_config_t` to `presidio_config.h`
- [ ] Implement `is_json_content()` in `sockproxy.c`
- [ ] Add `presidio_anonymize_json()` to `sockproxy_presidio_v2.c`
- [ ] Create API endpoint for JSON field mappings
- [ ] Add configuration file support
- [ ] Write integration tests
- [ ] Update documentation

**Acceptance Criteria**:
- JSON payloads remain valid after anonymization
- Field-specific rules applied correctly
- Fallback to text mode if JSON parsing fails
- Performance within 10ms overhead

### Phase 2.2: Custom Pattern Recognition (MEDIUM PRIORITY)
**Timeline**: Week 2-3  
**Complexity**: Medium  
**Risk**: Medium (regex validation required)

**Tasks**:
- [ ] Add `presidio_custom_recognizer_t` to `presidio_config.h`
- [ ] Implement `presidio_register_custom_patterns()` in `sockproxy.c`
- [ ] Create API endpoint for dynamic registration
- [ ] Add configuration file parser
- [ ] Implement pattern validation (regex syntax check)
- [ ] Add pattern testing endpoint
- [ ] Write pattern management documentation

**Acceptance Criteria**:
- Custom patterns detected alongside standard PII
- Patterns loaded from config file at startup
- API allows dynamic registration without restart
- Invalid patterns rejected with clear error messages
- Max 100 custom patterns supported

### Phase 2.3: Reversible Encryption (COMPLIANCE)
**Timeline**: Week 3-4  
**Complexity**: High  
**Risk**: High (security implications)

**Tasks**:
- [ ] Design key management system
- [ ] Add `presidio_encryption_config_t` to config
- [ ] Implement `presidio_store_encrypted_context()`
- [ ] Create deanonymization API with authorization
- [ ] Add audit logging for all deanonymization
- [ ] Implement key rotation mechanism
- [ ] Security review with pen testing
- [ ] Write compliance documentation

**Acceptance Criteria**:
- AES-256-GCM encryption standard used
- Deanonymization requires admin role + audit log
- Key stored securely (environment variable or vault)
- Encrypted context stored with request metadata
- Performance overhead < 5ms per request
- GDPR compliance validated

### Phase 2.4: Batch Processing (PERFORMANCE)
**Timeline**: Week 4-5  
**Complexity**: High  
**Risk**: Medium (streaming complexity)

**Tasks**:
- [ ] Implement `presidio_scan_batch()` in `sockproxy.c`
- [ ] Add streaming functions to `pii_v2.go`
- [ ] Create batch API endpoint
- [ ] Add async processing queue
- [ ] Implement batch size limits and throttling
- [ ] Write load testing scripts
- [ ] Performance benchmarking (target 300+ req/sec)

**Acceptance Criteria**:
- 3-5x throughput improvement measured
- Max batch size 1000 texts
- Graceful handling of partial failures
- Memory usage bounded (< 100MB for max batch)
- Streaming works reliably under load

---

## Testing Strategy

### Unit Tests
```go
// pkg/loxinet/pii_v2_test.go
func TestAnonymizeJSON(t *testing.T) {
    json := `{"email": "user@example.com", "prompt": "Hello John"}`
    result := llb_presidio_anonymize_json(json, "en", config, ops)
    
    assert.Contains(t, result, `"email": "***PII***"`)
    assert.True(t, isValidJSON(result))
}

func TestCustomRecognizer(t *testing.T) {
    pattern := "EMP-\\d{5}"
    err := llb_presidio_register_custom_recognizer("EMPLOYEE_ID", pattern, 0.95)
    assert.NoError(t, err)
    
    text := "Employee EMP-12345 accessed system"
    result := llb_presidio_analyze_and_anonymize(text, "en", ops)
    assert.Contains(t, result.entities, "EMPLOYEE_ID")
}

func TestDeanonymize(t *testing.T) {
    original := "Email: user@example.com"
    encrypted := llb_presidio_analyze_and_anonymize(original, "en", encryptOps)
    decrypted := llb_presidio_deanonymize(encrypted, encryptionKey)
    
    assert.Equal(t, original, decrypted)
}

func TestBatchProcessing(t *testing.T) {
    texts := []string{"text1", "text2", "text3"}
    results := llb_presidio_scan_batch(texts, ops)
    
    assert.Len(t, results, 3)
    for _, result := range results {
        assert.NotNil(t, result.anonymized_text)
    }
}
```

### Integration Tests
```bash
# cicd/test_presidio_v2_advanced.sh
#!/bin/bash

# Test 1: JSON anonymization
curl -X POST http://localhost:11111/proxy \
  -H "Content-Type: application/json" \
  -d '{"email": "user@example.com"}' | jq '.email' | grep "***PII***"

# Test 2: Custom pattern detection
curl -X POST http://localhost:11111/config/presidio/recognizers \
  -d '{"name": "EMPLOYEE_ID", "pattern": "EMP-\\d{5}", "score": 0.95}'

curl -X POST http://localhost:11111/proxy \
  -d "Employee EMP-12345" | grep "***PII***"

# Test 3: Deanonymization
ENCRYPTED=$(curl -X POST http://localhost:11111/proxy \
  -d "Email: test@example.com" | jq -r '.encrypted_text')

curl -X POST http://localhost:11111/presidio/deanonymize \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -d "{\"encrypted_text\": \"$ENCRYPTED\", \"reason\": \"audit\"}" \
  | grep "test@example.com"

# Test 4: Batch processing
curl -X POST http://localhost:11111/presidio/batch \
  -d '{"texts": ["email1@test.com", "email2@test.com"]}' \
  | jq '.results | length' | grep "2"
```

### Performance Tests
```python
# tests/performance/test_batch_throughput.py
import grpc
import time
from presidio_v2_pb2 import AnonymizeRequest

def test_batch_throughput():
    texts = ["Sample text " + str(i) for i in range(1000)]
    
    start = time.time()
    with grpc.insecure_channel('localhost:50051') as channel:
        stub = PresidioServiceStub(channel)
        stream = stub.AnonymizeBatch()
        
        for text in texts:
            stream.send(AnonymizeRequest(text=text, language="en"))
        
        results = [stream.recv() for _ in texts]
    
    duration = time.time() - start
    throughput = len(texts) / duration
    
    assert throughput > 300, f"Throughput {throughput:.1f} req/sec < 300 req/sec"
    print(f"✓ Batch throughput: {throughput:.1f} req/sec")
```

---

## Configuration Reference

### Environment Variables
```bash
# Presidio V2 gRPC server
export PRESIDIO_V2_SERVER="172.31.45.219:50051"
export PRESIDIO_V2_TIMEOUT="5000"  # milliseconds

# Encryption settings
export PRESIDIO_ENCRYPTION_KEY="your-16-char-key"
export PRESIDIO_ENCRYPTION_MODE="encrypt"  # or "mask"

# Custom patterns config
export PRESIDIO_PATTERNS_FILE="/etc/loxilb/presidio_custom_patterns.json"

# Batch processing
export PRESIDIO_BATCH_MAX_SIZE="1000"
export PRESIDIO_BATCH_TIMEOUT="60000"  # milliseconds
```

### Configuration Files

**File**: `/etc/loxilb/presidio.conf`
```ini
[v2]
server = 172.31.45.219:50051
timeout = 5000
version = 2

[encryption]
enabled = true
mode = encrypt
key_file = /etc/loxilb/presidio_encryption_key

[json]
enabled = true
fields_config = /etc/loxilb/presidio_json_fields.json

[custom_patterns]
enabled = true
patterns_file = /etc/loxilb/presidio_custom_patterns.json
max_patterns = 100

[batch]
enabled = true
max_size = 1000
timeout = 60000
```

---

## Monitoring and Observability

### Metrics to Add
```c
// sockproxy.c - Add Prometheus metrics
presidio_json_requests_total{status="success|failure"}
presidio_custom_pattern_matches{entity_type="EMPLOYEE_ID|API_KEY"}
presidio_deanonymize_requests_total{authorized="true|false"}
presidio_batch_size_histogram{bucket="0-10|10-100|100-1000"}
presidio_batch_throughput_per_sec
presidio_encryption_errors_total
```

### Logging Enhancements
```c
// Add structured logging
LL_DBG("[PRESIDIO_JSON] fd=%d field_mappings=%d preserved_structure=true\n", 
       fd, json_config.field_mappings_count);

LL_DBG("[PRESIDIO_CUSTOM] pattern=%s matches=%d entity_type=%s\n",
       recognizer.name, match_count, recognizer.entity_type);

LL_AUDIT("[PRESIDIO_DEAUTH] user=%s reason=%s request_id=%s timestamp=%ld\n",
         admin_user, reason, request_id, time(NULL));

LL_DBG("[PRESIDIO_BATCH] batch_size=%d processed=%d failed=%d throughput=%.1f/sec\n",
       batch_size, processed, failed, throughput);
```

---

## Security Considerations

### 1. Encryption Key Management
- **Storage**: Never hardcode keys in source code
- **Access**: Restrict key file permissions to root only (`chmod 600`)
- **Rotation**: Implement key versioning for seamless rotation
- **Audit**: Log all key access attempts

### 2. Deanonymization Authorization
- **Role-Based Access**: Only admin users can deanonymize
- **Audit Trail**: Log all deanonymization requests with reason
- **Rate Limiting**: Max 100 deanonymization requests per hour per user
- **Compliance**: Align with GDPR Article 32 (security of processing)

### 3. Custom Pattern Validation
- **Regex Safety**: Validate patterns for ReDoS vulnerabilities
- **Input Sanitization**: Escape special characters in patterns
- **Rate Limiting**: Max 10 pattern registrations per minute
- **Authorization**: Require admin role for pattern registration

### 4. Batch Processing Security
- **Size Limits**: Enforce max 1000 texts per batch to prevent DoS
- **Timeout Protection**: Abort batches exceeding 60-second timeout
- **Memory Limits**: Cap batch processing memory at 100MB
- **Input Validation**: Reject malformed batch requests

---

## Migration Path from Phase 1

### Step 1: Enable JSON Detection (No Breaking Changes)
```bash
# Update config
echo "PRESIDIO_JSON_ENABLED=true" >> /etc/loxilb/presidio.conf

# Restart loxilb
systemctl restart loxilb

# Verify JSON detection
curl -X POST http://localhost:11111/proxy \
  -H "Content-Type: application/json" \
  -d '{"email": "test@example.com"}' \
  | jq '.email'
# Expected: "***PII***" (not broken JSON)
```

### Step 2: Register Custom Patterns (Optional)
```bash
# Add company-specific patterns
cat > /etc/loxilb/presidio_custom_patterns.json <<EOF
{
  "custom_recognizers": [
    {
      "name": "EMPLOYEE_ID",
      "entity_type": "EMPLOYEE_ID",
      "pattern": "EMP-\\\\d{5}",
      "score": 0.95
    }
  ]
}
EOF

# Reload config
systemctl reload loxilb
```

### Step 3: Enable Encryption (High Security Environments)
```bash
# Generate encryption key
ENCRYPTION_KEY=$(openssl rand -hex 8)  # 16 characters
echo "export PRESIDIO_ENCRYPTION_KEY=$ENCRYPTION_KEY" >> /etc/environment

# Enable encryption mode
sed -i 's/PRESIDIO_ENCRYPTION_MODE=.*/PRESIDIO_ENCRYPTION_MODE=encrypt/' /etc/loxilb/presidio.conf

# Restart with encryption
systemctl restart loxilb
```

### Step 4: Enable Batch API (Performance Optimization)
```bash
# Enable batch endpoint
echo "PRESIDIO_BATCH_ENABLED=true" >> /etc/loxilb/presidio.conf

# Update API clients to use batch endpoint
# POST /presidio/batch instead of multiple POST /proxy calls
```

---

## Rollback Plan

### Disable Individual Features
```bash
# Disable JSON anonymization (fallback to text mode)
sed -i 's/PRESIDIO_JSON_ENABLED=true/PRESIDIO_JSON_ENABLED=false/' /etc/loxilb/presidio.conf

# Disable custom patterns
sed -i 's/PRESIDIO_PATTERNS_ENABLED=true/PRESIDIO_PATTERNS_ENABLED=false/' /etc/loxilb/presidio.conf

# Disable encryption (revert to masking)
sed -i 's/PRESIDIO_ENCRYPTION_MODE=encrypt/PRESIDIO_ENCRYPTION_MODE=mask/' /etc/loxilb/presidio.conf

# Disable batch API
sed -i 's/PRESIDIO_BATCH_ENABLED=true/PRESIDIO_BATCH_ENABLED=false/' /etc/loxilb/presidio.conf

systemctl restart loxilb
```

### Full Rollback to Phase 1
```bash
# Checkout Phase 1 version
git checkout presidio_v2_phase1_stable

# Rebuild
make clean && make

# Restart
systemctl restart loxilb

# Verify Phase 1 functionality
curl -X POST http://localhost:11111/proxy -d "test@example.com" | grep "***PII***"
```

---

## Success Criteria

### Phase 2.1 (JSON-Aware)
- ✅ 95%+ JSON validity after anonymization
- ✅ Field-specific rules applied correctly
- ✅ Performance overhead < 10ms
- ✅ Zero production incidents for 1 week

### Phase 2.2 (Custom Patterns)
- ✅ Company-specific PII detected (EMP-12345, API keys)
- ✅ Patterns loaded from config file
- ✅ Dynamic registration via API working
- ✅ No false positives reported

### Phase 2.3 (Encryption)
- ✅ Deanonymization recovers original text correctly
- ✅ Audit logs capture all admin access
- ✅ Security review passed
- ✅ GDPR compliance validated

### Phase 2.4 (Batch)
- ✅ 3x+ throughput improvement measured (300+ req/sec)
- ✅ Memory usage < 100MB for max batch
- ✅ Graceful handling of partial failures
- ✅ Load testing passed (1000 concurrent batches)

---

## Conclusion

This design provides a comprehensive roadmap for extending Presidio V2 integration with four advanced features:

1. **JSON-Aware Anonymization** - Highest priority, improves accuracy and prevents corruption
2. **Custom Pattern Recognition** - Enables company-specific PII detection
3. **Reversible Encryption** - Unlocks compliance use cases (GDPR, SOC 2, HIPAA)
4. **Batch Processing** - 3-5x performance improvement for bulk operations

All Go bridge functions are **already implemented** in [pii_v2.go](pkg/loxinet/pii_v2.go) - the primary work is:
- **C integration** (sockproxy.c, sockproxy_presidio_v2.c)
- **Configuration management** (config files, environment variables)
- **API endpoints** (REST APIs for feature control)
- **Testing and validation** (unit, integration, performance tests)

**Next Steps**: Review this design, prioritize features, and begin Phase 2.1 implementation (JSON-Aware Anonymization).
