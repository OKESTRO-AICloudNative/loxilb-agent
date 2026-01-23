# Presidio V2 Phase 2.2: Custom Pattern Recognition - Implementation Guide

## Overview

Phase 2.2 adds support for custom PII pattern recognition, allowing loxilb to detect domain-specific, company-specific, or regional PII patterns beyond the standard built-in recognizers (email, SSN, credit card, etc.).

## Implementation Status: ✅ COMPLETE

### Components Implemented

1. **Data Structures** (`presidio_config.h`)
   - `presidio_pattern_config_t` - Individual regex pattern definition
   - `presidio_custom_recognizer_config_t` - Complete recognizer with patterns and context
   - `presidio_recognizer_registry_t` - In-memory registry with thread-safe access

2. **Registry Management** (`presidio_config.c`)
   - `presidio_registry_init()` - Initialize registry
   - `presidio_registry_add()` - Add/update recognizer
   - `presidio_registry_remove()` - Remove recognizer by name
   - `presidio_registry_find()` - Find recognizer by name
   - `presidio_registry_get_all()` - Get all recognizers
   - `presidio_registry_count()` - Get count of registered recognizers
   - `presidio_registry_load_from_file()` - Load from JSON config file

3. **Pattern Validation** (`presidio_config.c`)
   - `presidio_validate_regex()` - Regex syntax and ReDoS vulnerability check
   - `presidio_validate_recognizer()` - Complete recognizer validation

4. **Integration** (`sockproxy_presidio.c`)
   - `presidio_register_custom_patterns()` - Register all patterns at startup
   - `presidio_reload_custom_patterns()` - Hot-reload patterns from file

5. **Initialization Hook** (`sockproxy.c`)
   - Automatic loading and registration at startup (line 10950+)

## Configuration File Format

**Location**: `/etc/loxilb/presidio_custom_patterns.json`

**Example** (see: `etc/presidio_custom_patterns.json.example`):

```json
{
  "custom_recognizers": [
    {
      "name": "EMPLOYEE_ID",
      "entity_type": "CUSTOM_EMPLOYEE_ID",
      "enabled": true,
      "score": 0.85,
      "patterns": [
        {
          "name": "EMP_PATTERN_STANDARD",
          "regex": "EMP-[0-9]{6}",
          "score": 0.9
        }
      ],
      "context_words": [
        "employee",
        "staff",
        "worker"
      ]
    }
  ]
}
```

### Field Descriptions

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `name` | string | Yes | Unique recognizer name (max 64 chars) |
| `entity_type` | string | Yes | Entity type for detected PII (max 64 chars) |
| `enabled` | boolean | No | Enable/disable recognizer (default: true) |
| `score` | float | No | Default confidence score 0.0-1.0 (default: 0.8) |
| `patterns` | array | Yes | 1-8 regex patterns for detection |
| `patterns[].name` | string | Yes | Pattern identifier |
| `patterns[].regex` | string | Yes | Regex pattern (max 512 chars) |
| `patterns[].score` | float | No | Pattern-specific score (overrides default) |
| `context_words` | array | No | 0-16 context words to boost detection |

## Usage Examples

### Example 1: Employee ID Detection

```json
{
  "name": "EMPLOYEE_ID",
  "entity_type": "CUSTOM_EMPLOYEE_ID",
  "enabled": true,
  "patterns": [
    {
      "name": "STANDARD_FORMAT",
      "regex": "EMP-[0-9]{6}",
      "score": 0.9
    },
    {
      "name": "ALTERNATIVE_FORMAT",
      "regex": "EMPLOYEE-ID-[0-9]{8}",
      "score": 0.85
    }
  ],
  "context_words": ["employee", "staff", "personnel"]
}
```

**Detects**:
- `EMP-123456`
- `EMPLOYEE-ID-12345678`
- Higher confidence when near words: "employee", "staff", "personnel"

### Example 2: API Key Detection

```json
{
  "name": "API_KEY",
  "entity_type": "CUSTOM_API_KEY",
  "enabled": true,
  "score": 0.95,
  "patterns": [
    {
      "name": "SECRET_KEY",
      "regex": "sk-[a-zA-Z0-9]{32}",
      "score": 0.95
    },
    {
      "name": "PUBLIC_KEY",
      "regex": "pk-[a-zA-Z0-9]{32}",
      "score": 0.9
    }
  ],
  "context_words": ["api_key", "secret_key", "token", "credential"]
}
```

**Detects**:
- `sk-abc123def456...` (32 chars)
- `pk-xyz789uvw012...` (32 chars)

### Example 3: Customer Number

```json
{
  "name": "CUSTOMER_NUMBER",
  "entity_type": "CUSTOM_CUSTOMER_NUMBER",
  "enabled": true,
  "patterns": [
    {
      "name": "CUSTOMER_ID",
      "regex": "CUST[0-9]{10}",
      "score": 0.85
    }
  ],
  "context_words": ["customer", "client", "account"]
}
```

## Startup Sequence

```
1. sockproxy_main()
   └─> presidio_config_init()                    // Load shared memory config
       └─> presidio_v2_init()                     // Initialize gRPC client
           └─> presidio_registry_init()           // Initialize registry
               └─> presidio_registry_load_from_file()  // Load patterns from JSON
                   └─> presidio_register_custom_patterns()  // Register with Presidio
                       └─> For each recognizer:
                           └─> presidio_validate_recognizer()  // Validate
                               └─> presidio_register_custom_recognizer()  // Call Go bridge
                                   └─> llb_presidio_register_custom_recognizer()  // gRPC call
```

## Pattern Validation

### ReDoS Protection

The `presidio_validate_regex()` function checks for catastrophic backtracking patterns:

**Dangerous Patterns** (rejected):
- `(a+)+` - Nested quantifiers
- `(a*)*` - Nested quantifiers
- `(a+)*` - Nested quantifiers
- Unbalanced parentheses
- Patterns > 512 characters

**Safe Patterns** (allowed):
- `[0-9]{6}` - Fixed-length character class
- `[A-Z]+-[0-9]{4}` - Simple concatenation
- `(abc|def|ghi)` - Simple alternation

### Score Validation

- Must be between 0.0 and 1.0
- Pattern scores override default recognizer score
- Higher scores = higher confidence in detection

## Limits and Constraints

| Resource | Limit | Constant |
|----------|-------|----------|
| Max custom recognizers | 100 | `PRESIDIO_MAX_CUSTOM_RECOGNIZERS` |
| Max patterns per recognizer | 8 | `PRESIDIO_MAX_PATTERNS_PER_RECOGNIZER` |
| Max context words per recognizer | 16 | `PRESIDIO_MAX_CONTEXT_WORDS` |
| Max regex length | 512 chars | `PRESIDIO_MAX_REGEX_LENGTH` |
| Config file size | 1 MB | Hardcoded in `presidio_registry_load_from_file()` |

## Hot-Reload Support

To reload custom patterns without restarting:

```c
// C API
int ret = presidio_reload_custom_patterns();
```

**Sequence**:
1. Clear existing registry
2. Re-initialize empty registry
3. Load patterns from file
4. Re-register all patterns with Presidio server

**Note**: Currently requires manual trigger. Future enhancement: File watch or API endpoint.

## Testing

### Manual Testing

1. **Create configuration file**:
   ```bash
   sudo cp /path/to/presidio_custom_patterns.json.example /etc/loxilb/presidio_custom_patterns.json
   ```

2. **Enable custom recognizers** (in shared memory config):
   ```c
   pii_cfg->custom_recognizers_enabled = 1;
   ```

3. **Restart loxilb**:
   ```bash
   sudo systemctl restart loxilb
   ```

4. **Check logs**:
   ```bash
   journalctl -u loxilb | grep "Presidio.*Custom"
   ```

   **Expected output**:
   ```
   [Presidio] ✓ Custom recognizer registry initialized
   [Presidio] Loaded 3 custom recognizer(s) from configuration
   [Presidio] ✓ Registered: EMPLOYEE_ID (entity: CUSTOM_EMPLOYEE_ID, patterns: 2)
   [Presidio] ✓ Registered: API_KEY (entity: CUSTOM_API_KEY, patterns: 1)
   [Presidio] Registration complete: 3 success, 0 failed
   ```

### Test HTTP Request

```bash
curl -X POST http://localhost:8080/api/test \
  -H "Content-Type: application/json" \
  -d '{"employee_id": "EMP-123456", "api_key": "sk-abc123def456789012345678901234"}'
```

**Expected anonymization**:
```json
{
  "employee_id": "<CUSTOM_EMPLOYEE_ID>",
  "api_key": "<CUSTOM_API_KEY>"
}
```

## Logging

### Info Level
- `[Presidio-Registry] ✓ Initialized custom recognizer registry`
- `[Presidio-Registry] ✓ Added recognizer: NAME`
- `[Presidio-Custom] ✓ Registered: NAME (entity: TYPE, patterns: N)`
- `[Presidio-Custom] Registration complete: X success, Y failed`

### Warning Level
- `[Presidio-Validate] Potential ReDoS: nested quantifiers detected`
- `[Presidio-Registry] Registry full: X/Y`
- `[Presidio-Custom] Some custom patterns failed to register`

### Error Level
- `[Presidio-Validate] Unbalanced parentheses in regex`
- `[Presidio-Custom] ✗ Failed to register: NAME`

## Troubleshooting

### Pattern Not Detected

1. **Check pattern registration**:
   ```bash
   journalctl -u loxilb | grep "Registered: YOUR_PATTERN"
   ```

2. **Verify pattern syntax**:
   - Test regex online: https://regex101.com/
   - Ensure proper escaping in JSON

3. **Check score threshold**:
   - Default Presidio threshold: 0.7
   - Pattern score must be >= threshold

### ReDoS Warning

If you see `Potential ReDoS` warning:

1. **Simplify pattern**:
   - Avoid nested quantifiers: `(a+)+`
   - Use fixed-length: `[0-9]{6}` instead of `[0-9]+`

2. **Split complex patterns**:
   - Multiple simple patterns > one complex pattern

### Registry Full

If you hit 100 recognizer limit:

1. **Consolidate patterns**:
   - Combine similar patterns into one recognizer
   - Use alternation: `(pattern1|pattern2|pattern3)`

2. **Remove unused recognizers**:
   - Set `"enabled": false` to disable
   - Or increase `PRESIDIO_MAX_CUSTOM_RECOGNIZERS` and recompile

## Future Enhancements

### Phase 2.3 Candidates

1. **API Endpoints** (Not yet implemented)
   - `POST /config/presidio/recognizers` - Add recognizer
   - `GET /config/presidio/recognizers` - List all
   - `DELETE /config/presidio/recognizers/{name}` - Remove
   - `POST /config/presidio/recognizers/test` - Test pattern

2. **File Watch** (Not yet implemented)
   - Monitor `/etc/loxilb/presidio_custom_patterns.json`
   - Auto hot-reload on changes
   - Uses `inotify` on Linux

3. **Pattern Statistics** (Not yet implemented)
   - Count detections per custom pattern
   - False positive tracking
   - Performance metrics

## API Reference

### C Functions

```c
// Registry management
int presidio_registry_init(void);
void presidio_registry_cleanup(void);
int presidio_registry_add(presidio_custom_recognizer_config_t *recognizer);
int presidio_registry_remove(const char *name);
int presidio_registry_find(const char *name, presidio_custom_recognizer_config_t **out);
int presidio_registry_get_all(presidio_custom_recognizer_config_t **recognizers, int *count);
int presidio_registry_count(void);
int presidio_registry_load_from_file(const char *filepath);

// Pattern validation
int presidio_validate_regex(const char *pattern);
int presidio_validate_recognizer(presidio_custom_recognizer_config_t *recognizer);

// Integration
int presidio_register_custom_patterns(void);
int presidio_reload_custom_patterns(void);
```

## Related Documentation

- [PRESIDIO_V2_ADVANCED_FEATURES_DESIGN.md](../claudedocs/TASK_12_AI_SECURITY/PRESIDIO_V2_ADVANCED_FEATURES_DESIGN.md) - Overall design
- [PRESIDIO_V2_PHASE1_IMPLEMENTATION.md](../claudedocs/TASK_12_AI_SECURITY/PRESIDIO_V2_PHASE1_IMPLEMENTATION.md) - Phase 1 unified API
- [presidio_custom_patterns.json.example](../etc/presidio_custom_patterns.json.example) - Configuration template

## Summary

Phase 2.2 successfully implements custom pattern recognition for Presidio integration:

✅ **Implemented**:
- Custom recognizer registry with thread-safe access
- Pattern validation with ReDoS protection
- Configuration file support with full JSON parsing (json-c)
- Automatic registration at startup
- Hot-reload capability

✅ **Working**:
- Go bridge already functional (`llb_presidio_register_custom_recognizer`)
- gRPC communication to Presidio server
- Pattern detection and anonymization

⏳ **Future**:
- REST API endpoints for runtime management
- File watch for automatic hot-reload
- Pattern detection statistics

**Next Phase**: Phase 2.3 - Reversible Encryption (Deanonymization)
