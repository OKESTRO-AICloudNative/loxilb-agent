# Security Module Integration Guide

**Version:** 1.0  
**Date:** January 2026  
**Authors:** LoxiLB Enterprise Team

---

## Table of Contents

1. [Overview](#overview)
2. [Architecture Pattern](#architecture-pattern)
3. [Prerequisites](#prerequisites)
4. [Step-by-Step Implementation](#step-by-step-implementation)
5. [File Structure and Naming](#file-structure-and-naming)
6. [Configuration Layer](#configuration-layer)
7. [C Bridge Layer](#c-bridge-layer)
8. [Go Integration Layer](#go-integration-layer)
9. [REST API Layer](#rest-api-layer)
10. [Testing and Validation](#testing-and-validation)
11. [Common Pitfalls](#common-pitfalls)
12. [Reference Examples](#reference-examples)

---

## Overview

This guide provides a comprehensive template for integrating new gRPC-based security modules into the LoxiLB Enterprise platform. The integration pattern follows the battle-tested Presidio and LlamaFirewall implementations.

### What This Guide Covers

- File-backed shared memory configuration (hot-reload support)
- C-to-Go bridge layer (CGO exports)
- gRPC client integration
- REST API endpoints
- Circuit breaker pattern
- Statistics and monitoring
- Error handling and logging

### Target Audience

Developers who need to integrate new security scanning services (e.g., malware detection, content filtering, threat intelligence lookups) into the LoxiLB data plane.

---

## Architecture Pattern

### Three-Layer Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                     REST API Layer (Go)                      │
│              api/restapi/handler/newsecurity.go              │
│              - Enable/disable endpoints                      │
│              - Configuration management                      │
│              - Status and statistics                         │
└──────────────────────────┬──────────────────────────────────┘
                           │
┌──────────────────────────▼──────────────────────────────────┐
│               Go Integration Layer (Go)                      │
│              pkg/loxinet/newsecurity.go                      │
│              - gRPC client connection                        │
│              - CGO exports (llb_newsecurity_*)               │
│              - Protocol translation                          │
│              - Connection pooling                            │
└──────────────────────────┬──────────────────────────────────┘
                           │ CGO
┌──────────────────────────▼──────────────────────────────────┐
│                  C Bridge Layer (C)                          │
│         loxilb-ebpf/common/sockproxy_newsecurity.c           │
│              - HTTP/HTTPS interception                       │
│              - Request/response parsing                      │
│              - Circuit breaker logic                         │
│              - Statistics tracking                           │
└──────────────────────────┬──────────────────────────────────┘
                           │
┌──────────────────────────▼──────────────────────────────────┐
│              Configuration Layer (C + Go)                    │
│         loxilb-ebpf/common/newsecurity_config.{c,h}          │
│         pkg/newsecurity/config.go                            │
│              - File-backed shared memory                     │
│              - Version-tracked hot-reload                    │
│              - Multi-process coordination                    │
└─────────────────────────────────────────────────────────────┘
```

### Data Flow

```
HTTP/HTTPS Request (sockproxy.c)
    ↓
sockproxy_newsecurity.c (C layer)
    ↓ Check config: newsecurity_config_is_enabled()
    ↓ Extract content (headers, body)
    ↓ CGO call: llb_newsecurity_scan()
    ↓
pkg/loxinet/newsecurity.go (Go layer)
    ↓ gRPC call → External Security Service
    ↓ Parse gRPC response
    ↓ Return security_scan_result_t to C
    ↓
sockproxy_newsecurity.c
    ↓ Apply decision: ALLOW / BLOCK / LOG
    ↓
Continue or reject request
```

---

## Prerequisites

### Development Environment

- Go 1.23.0+
- GCC 11+ (for CGO)
- Protocol Buffers compiler (`protoc`)
- Python 3.9+ (for gRPC service implementation)

### Required Tools

```bash
# Install gRPC tools
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

# Install Python dependencies
pip install grpcio grpcio-tools
```

### Knowledge Requirements

- C programming (pointers, memory management)
- Go programming (CGO, goroutines, channels)
- gRPC and Protocol Buffers
- Shared memory concepts (mmap, file-backed memory)

---

## Step-by-Step Implementation

### Phase 1: Define Your Service

**Task:** Define what your security module will do.

**Example:** Content Policy Scanner

- **Purpose:** Scan API requests/responses for policy violations
- **Input:** HTTP method, path, headers, body
- **Output:** Decision (ALLOW/BLOCK), confidence score, violation details
- **gRPC Service:** `ContentPolicyService`

**Planning Checklist:**

- [ ] Service name and purpose
- [ ] Input/output data structures
- [ ] gRPC proto definition
- [ ] Default server address and port
- [ ] Configuration parameters (timeouts, thresholds)
- [ ] Circuit breaker thresholds

---

## File Structure and Naming

### Required Files

Replace `NEWSECURITY` with your module name (e.g., `contentpolicy`, `malwarecheck`, `threatintel`).

```
loxilb-enterprise/
├── loxilb-ebpf/common/
│   ├── newsecurity_config.h          # Configuration structure (shared memory)
│   ├── newsecurity_config.c          # Configuration implementation (C reader)
│   ├── sockproxy_newsecurity.h       # C bridge header
│   └── sockproxy_newsecurity.c       # C bridge implementation
├── pkg/
│   ├── newsecurity/
│   │   └── config.go                 # Go configuration writer
│   └── loxinet/
│       ├── newsecurity.go            # Go gRPC client + CGO exports
│       └── newsecurity_pb/           # Generated protobuf code
│           ├── newsecurity.pb.go
│           └── newsecurity_grpc.pb.go
├── api/restapi/handler/
│   └── newsecurity.go                # REST API handlers
└── 3rdparty/
    └── newsecurity-service/          # External gRPC service (optional)
        ├── proto/newsecurity.proto
        ├── server.py
        └── requirements.txt
```

### Naming Conventions

| Component | Pattern | Example |
|-----------|---------|---------|
| Shared memory path | `/dev/shm/loxilb_{module}_config` | `/dev/shm/loxilb_contentpolicy_config` |
| C config struct | `{module}_config_shm_t` | `contentpolicy_config_shm_t` |
| C runtime struct | `{module}_runtime_config_t` | `contentpolicy_runtime_config_t` |
| C functions | `{module}_config_*()` | `contentpolicy_config_init()` |
| C bridge functions | `sockproxy_{module}_*()` | `sockproxy_contentpolicy_scan()` |
| CGO exports | `llb_{module}_*()` | `llb_contentpolicy_scan()` |
| Go struct | `{Module}Client` | `ContentPolicyClient` |
| Go package | `{module}` | `contentpolicy` |
| REST endpoints | `/config/{module}/*` | `/config/contentpolicy/enable` |

---

## Configuration Layer

### Step 1: Create Configuration Header

**File:** `loxilb-ebpf/common/newsecurity_config.h`

```c
/*
 * Copyright (c) 2026 LoxiLB Authors
 * SPDX short identifier: BSD-3-Clause
 */

#ifndef __NEWSECURITY_CONFIG_H__
#define __NEWSECURITY_CONFIG_H__

#include <stdint.h>
#include <stdbool.h>

#ifdef __cplusplus
extern "C" {
#endif

// Shared memory path
#define NEWSECURITY_CONFIG_SHM_PATH "/dev/shm/loxilb_newsecurity_config"

// Configuration structure (stored in shared memory)
typedef struct {
    // Core settings
    uint8_t enabled;              // 0=disabled, 1=enabled
    char server_url[256];         // gRPC server address
    uint32_t timeout_sec;         // Request timeout
    uint8_t fail_closed;          // 0=fail-open, 1=fail-closed
    float threshold;              // Confidence threshold (0.0-1.0)

    // Circuit breaker settings
    uint32_t circuit_breaker_threshold;         // Failures before opening
    uint32_t circuit_breaker_timeout_sec;       // Wait before retry
    uint32_t circuit_breaker_success_threshold; // Successes to close

    // Module-specific settings (add your own)
    uint8_t scan_requests;        // Scan requests
    uint8_t scan_responses;       // Scan responses
    uint32_t max_body_size;       // Max body size to scan

    // Version control (REQUIRED - do not remove)
    uint64_t config_version;      // Incremented on each update
    uint64_t last_update_ts;      // Unix timestamp

    // Reserved for future expansion
    uint8_t _reserved[96];
} newsecurity_config_shm_t;

// Runtime tracking structure (local to C process)
typedef struct {
    int shm_fd;                          // /dev/shm file descriptor
    void *shm_addr;                      // mmap base address
    uint64_t last_reload_version;        // Last seen config_version
    newsecurity_config_shm_t shm_config; // Local copy
} newsecurity_runtime_config_t;

// Function declarations
int newsecurity_config_init(void);
int newsecurity_config_reload(void);
newsecurity_config_shm_t* newsecurity_config_get(void);
int newsecurity_config_is_enabled(void);
void newsecurity_config_cleanup(void);
void newsecurity_config_dump(void);

#ifdef __cplusplus
}
#endif

#endif /* __NEWSECURITY_CONFIG_H__ */
```

### Step 2: Implement Configuration C Code

**File:** `loxilb-ebpf/common/newsecurity_config.c`

```c
/*
 * Copyright (c) 2026 LoxiLB Authors
 * SPDX short identifier: BSD-3-Clause
 */

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>
#include <unistd.h>
#include <fcntl.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <errno.h>
#include <time.h>
#include "newsecurity_config.h"
#include "log.h"

// Global runtime configuration
static newsecurity_runtime_config_t g_newsecurity_runtime = {
    .shm_fd = -1,
    .shm_addr = NULL,
    .last_reload_version = 0,
};

/**
 * Initialize configuration from shared memory
 * @return 0 on success, -1 on error
 */
int newsecurity_config_init(void) {
    // Open shared memory file (read-only)
    int fd = open(NEWSECURITY_CONFIG_SHM_PATH, O_RDONLY);
    if (fd < 0) {
        if (errno == ENOENT) {
            log_info("[NewSecurity-Config] Shared memory not found - using defaults");

            // Initialize with defaults
            memset(&g_newsecurity_runtime.shm_config, 0, sizeof(newsecurity_config_shm_t));
            g_newsecurity_runtime.shm_config.enabled = 0;
            strcpy(g_newsecurity_runtime.shm_config.server_url, "localhost:50053");
            g_newsecurity_runtime.shm_config.timeout_sec = 10;
            g_newsecurity_runtime.shm_config.fail_closed = 0;
            g_newsecurity_runtime.shm_config.threshold = 0.8f;
            g_newsecurity_runtime.shm_config.circuit_breaker_threshold = 5;
            g_newsecurity_runtime.shm_config.circuit_breaker_timeout_sec = 60;
            g_newsecurity_runtime.shm_config.circuit_breaker_success_threshold = 3;
            g_newsecurity_runtime.shm_config.scan_requests = 1;
            g_newsecurity_runtime.shm_config.scan_responses = 0;
            g_newsecurity_runtime.shm_config.max_body_size = 65536;
            g_newsecurity_runtime.shm_config.config_version = 0;
            g_newsecurity_runtime.shm_config.last_update_ts = 0;

            return 0;
        }

        log_error("[NewSecurity-Config] Failed to open shared memory: %s", strerror(errno));
        return -1;
    }

    // Get file size
    struct stat st;
    if (fstat(fd, &st) < 0) {
        log_error("[NewSecurity-Config] fstat failed: %s", strerror(errno));
        close(fd);
        return -1;
    }

    // Validate size
    size_t expected_size = sizeof(newsecurity_config_shm_t);
    if (st.st_size != expected_size) {
        log_warn("[NewSecurity-Config] Size mismatch: got %ld, expected %zu",
                 st.st_size, expected_size);
        close(fd);

        // Fallback to defaults
        memset(&g_newsecurity_runtime.shm_config, 0, sizeof(newsecurity_config_shm_t));
        g_newsecurity_runtime.shm_config.enabled = 0;
        return 0;
    }

    // Map shared memory (read-only)
    void *addr = mmap(NULL, expected_size, PROT_READ, MAP_SHARED, fd, 0);
    if (addr == MAP_FAILED) {
        log_error("[NewSecurity-Config] mmap failed: %s", strerror(errno));
        close(fd);
        return -1;
    }

    // Save mapping info
    g_newsecurity_runtime.shm_fd = fd;
    g_newsecurity_runtime.shm_addr = addr;

    // Copy configuration
    memcpy(&g_newsecurity_runtime.shm_config, addr, sizeof(newsecurity_config_shm_t));
    g_newsecurity_runtime.last_reload_version = g_newsecurity_runtime.shm_config.config_version;

    log_info("[NewSecurity-Config] ✓ Loaded from shared memory: version=%lu enabled=%d",
             g_newsecurity_runtime.shm_config.config_version,
             g_newsecurity_runtime.shm_config.enabled);

    return 0;
}

/**
 * Reload configuration from shared memory (hot-reload)
 * @return 0=reloaded, 1=no changes, -1=error
 */
int newsecurity_config_reload(void) {
    // Check if shared memory is mapped
    if (g_newsecurity_runtime.shm_fd < 0 || g_newsecurity_runtime.shm_addr == NULL) {
        return newsecurity_config_init();
    }

    // Get file size
    struct stat st;
    if (fstat(g_newsecurity_runtime.shm_fd, &st) < 0) {
        log_error("[NewSecurity-Config] Reload fstat failed: %s", strerror(errno));
        return -1;
    }

    size_t expected_size = sizeof(newsecurity_config_shm_t);
    if (st.st_size != expected_size) {
        log_warn("[NewSecurity-Config] Size changed during reload");
        munmap(g_newsecurity_runtime.shm_addr, expected_size);
        close(g_newsecurity_runtime.shm_fd);
        g_newsecurity_runtime.shm_fd = -1;
        g_newsecurity_runtime.shm_addr = NULL;
        return newsecurity_config_init();
    }

    // Read version from shared memory
    newsecurity_config_shm_t *shm_config = (newsecurity_config_shm_t *)g_newsecurity_runtime.shm_addr;
    uint64_t current_version = shm_config->config_version;

    // Check if version changed
    if (current_version == g_newsecurity_runtime.last_reload_version) {
        return 1;  // No changes
    }

    // Check if server URL changed
    int url_changed = 0;
    if (strcmp(g_newsecurity_runtime.shm_config.server_url, shm_config->server_url) != 0) {
        url_changed = 1;
        log_info("[NewSecurity-Config] 🔄 Server URL changed: %s → %s",
                 g_newsecurity_runtime.shm_config.server_url,
                 shm_config->server_url);
    }

    // Copy new configuration
    memcpy(&g_newsecurity_runtime.shm_config, shm_config, sizeof(newsecurity_config_shm_t));
    g_newsecurity_runtime.last_reload_version = current_version;

    log_info("[NewSecurity-Config] ♻️ Reloaded configuration: version=%lu enabled=%d",
             current_version, g_newsecurity_runtime.shm_config.enabled);

    // Weak symbol callback for URL changes
    if (url_changed) {
        extern int llb_newsecurity_update_config(const char *server_url) __attribute__((weak));

        if (llb_newsecurity_update_config != NULL) {
            int ret = llb_newsecurity_update_config(shm_config->server_url);
            if (ret != 0) {
                log_warn("[NewSecurity-Config] Failed to update gRPC client");
            } else {
                log_info("[NewSecurity-Config] ✓ gRPC client updated: %s",
                         shm_config->server_url);
            }
        }
    }

    return 0;
}

/**
 * Get configuration pointer
 */
newsecurity_config_shm_t* newsecurity_config_get(void) {
    return &g_newsecurity_runtime.shm_config;
}

/**
 * Check if enabled
 */
int newsecurity_config_is_enabled(void) {
    return g_newsecurity_runtime.shm_config.enabled;
}

/**
 * Cleanup resources
 */
void newsecurity_config_cleanup(void) {
    if (g_newsecurity_runtime.shm_addr != NULL) {
        munmap(g_newsecurity_runtime.shm_addr, sizeof(newsecurity_config_shm_t));
        g_newsecurity_runtime.shm_addr = NULL;
    }
    if (g_newsecurity_runtime.shm_fd >= 0) {
        close(g_newsecurity_runtime.shm_fd);
        g_newsecurity_runtime.shm_fd = -1;
    }
}

/**
 * Dump configuration (debugging)
 */
void newsecurity_config_dump(void) {
    newsecurity_config_shm_t *cfg = &g_newsecurity_runtime.shm_config;

    log_info("[NewSecurity-Config] ━━━ Configuration Dump ━━━");
    log_info("  enabled:         %d", cfg->enabled);
    log_info("  server_url:      %s", cfg->server_url);
    log_info("  timeout_sec:     %u", cfg->timeout_sec);
    log_info("  fail_closed:     %d", cfg->fail_closed);
    log_info("  threshold:       %.2f", cfg->threshold);
    log_info("  config_version:  %lu", cfg->config_version);
    log_info("[NewSecurity-Config] ━━━━━━━━━━━━━━━━━━━━━━━");
}
```

### Step 3: Implement Go Configuration Writer

**File:** `pkg/newsecurity/config.go`

```go
/*
 * Copyright (c) 2026 LoxiLB Authors
 * SPDX short identifier: BSD-3-Clause
 */

package newsecurity

/*
#cgo CFLAGS: -I../../loxilb-ebpf/common
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include "newsecurity_config.h"
*/
import "C"

import (
	"fmt"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
	tk "github.com/loxilb-io/loxilib"
)

const (
	newsecuritySharedMemPath = "/dev/shm/loxilb_newsecurity_config"
	newsecurityConfigSize    = C.sizeof_newsecurity_config_shm_t
)

// NewSecurityConfigManager manages shared memory configuration
type NewSecurityConfigManager struct {
	sharedMem []byte
	config    *C.newsecurity_config_shm_t
}

var globalNewSecurityConfigMgr *NewSecurityConfigManager

// GlobalConfigMgr returns singleton config manager
func GlobalConfigMgr() *NewSecurityConfigManager {
	return globalNewSecurityConfigMgr
}

// NewNewSecurityConfigManager creates config manager
func NewNewSecurityConfigManager() (*NewSecurityConfigManager, error) {
	nscm := &NewSecurityConfigManager{}

	if err := nscm.initSharedMemory(); err != nil {
		return nil, err
	}

	if err := nscm.writeDefaultConfig(); err != nil {
		tk.LogIt(tk.LogWarning, "[NewSecurity-Config] Failed to write defaults: %v\n", err)
	}

	globalNewSecurityConfigMgr = nscm
	return nscm, nil
}

// initSharedMemory creates and maps shared memory
func (nscm *NewSecurityConfigManager) initSharedMemory() error {
	file, err := os.OpenFile(newsecuritySharedMemPath, os.O_RDWR|os.O_CREATE, 0644)
	if err != nil {
		return fmt.Errorf("failed to open shared memory: %w", err)
	}
	defer file.Close()

	if err := file.Truncate(int64(newsecurityConfigSize)); err != nil {
		return fmt.Errorf("failed to truncate shared memory: %w", err)
	}

	sharedMem, err := unix.Mmap(
		int(file.Fd()),
		0,
		int(newsecurityConfigSize),
		unix.PROT_READ|unix.PROT_WRITE,
		unix.MAP_SHARED,
	)
	if err != nil {
		return fmt.Errorf("failed to mmap shared memory: %w", err)
	}

	nscm.sharedMem = sharedMem
	nscm.config = (*C.newsecurity_config_shm_t)(unsafe.Pointer(&sharedMem[0]))

	tk.LogIt(tk.LogInfo, "[NewSecurity-Config] ✓ Shared memory initialized: %s\n",
		newsecuritySharedMemPath)
	return nil
}

// writeDefaultConfig initializes with defaults
func (nscm *NewSecurityConfigManager) writeDefaultConfig() error {
	if nscm.config == nil {
		return fmt.Errorf("shared memory not initialized")
	}

	C.memset(unsafe.Pointer(nscm.config), 0, C.sizeof_newsecurity_config_shm_t)

	nscm.config.enabled = 0
	serverURL := "localhost:50053"
	cStr := C.CString(serverURL)
	defer C.free(unsafe.Pointer(cStr))
	C.strncpy(&nscm.config.server_url[0], cStr, 255)

	nscm.config.timeout_sec = 10
	nscm.config.fail_closed = 0
	nscm.config.threshold = 0.8
	nscm.config.circuit_breaker_threshold = 5
	nscm.config.circuit_breaker_timeout_sec = 60
	nscm.config.circuit_breaker_success_threshold = 3
	nscm.config.scan_requests = 1
	nscm.config.scan_responses = 0
	nscm.config.max_body_size = 65536
	nscm.config.config_version = 1
	nscm.config.last_update_ts = C.uint64_t(time.Now().Unix())

	if err := unix.Msync(nscm.sharedMem, unix.MS_SYNC); err != nil {
		return fmt.Errorf("failed to sync: %w", err)
	}

	tk.LogIt(tk.LogInfo, "[NewSecurity-Config] ✓ Default config written\n")
	return nil
}

// NewSecurityConfig represents configuration
type NewSecurityConfig struct {
	Enabled       bool    `json:"enabled"`
	ServerURL     string  `json:"server_url"`
	TimeoutSec    int     `json:"timeout_sec"`
	FailClosed    bool    `json:"fail_closed"`
	Threshold     float32 `json:"threshold"`
	ScanRequests  bool    `json:"scan_requests"`
	ScanResponses bool    `json:"scan_responses"`
	MaxBodySize   uint32  `json:"max_body_size"`
}

// UpdateConfig updates shared memory
func (nscm *NewSecurityConfigManager) UpdateConfig(cfg NewSecurityConfig) error {
	if nscm.config == nil {
		return fmt.Errorf("shared memory not initialized")
	}

	if cfg.Enabled {
		nscm.config.enabled = 1
	} else {
		nscm.config.enabled = 0
	}

	if cfg.ServerURL != "" {
		cStr := C.CString(cfg.ServerURL)
		defer C.free(unsafe.Pointer(cStr))
		C.strncpy(&nscm.config.server_url[0], cStr, 255)
	}

	if cfg.TimeoutSec > 0 {
		nscm.config.timeout_sec = C.uint32_t(cfg.TimeoutSec)
	}

	if cfg.FailClosed {
		nscm.config.fail_closed = 1
	} else {
		nscm.config.fail_closed = 0
	}

	if cfg.Threshold > 0 {
		nscm.config.threshold = C.float(cfg.Threshold)
	}

	// Increment version
	nscm.config.config_version++
	nscm.config.last_update_ts = C.uint64_t(time.Now().Unix())

	if err := unix.Msync(nscm.sharedMem, unix.MS_SYNC); err != nil {
		return fmt.Errorf("failed to sync: %w", err)
	}

	tk.LogIt(tk.LogInfo, "[NewSecurity-Config] ✓ Config updated (version=%d)\n",
		nscm.config.config_version)
	return nil
}

// GetConfig reads configuration
func (nscm *NewSecurityConfigManager) GetConfig() (*NewSecurityConfig, error) {
	if nscm.config == nil {
		return nil, fmt.Errorf("shared memory not initialized")
	}

	cfg := &NewSecurityConfig{
		Enabled:       nscm.config.enabled == 1,
		ServerURL:     C.GoString(&nscm.config.server_url[0]),
		TimeoutSec:    int(nscm.config.timeout_sec),
		FailClosed:    nscm.config.fail_closed == 1,
		Threshold:     float32(nscm.config.threshold),
		ScanRequests:  nscm.config.scan_requests == 1,
		ScanResponses: nscm.config.scan_responses == 1,
		MaxBodySize:   uint32(nscm.config.max_body_size),
	}

	return cfg, nil
}

// Close unmaps shared memory
func (nscm *NewSecurityConfigManager) Close() error {
	if nscm.sharedMem != nil {
		if err := unix.Munmap(nscm.sharedMem); err != nil {
			return err
		}
		nscm.sharedMem = nil
		nscm.config = nil
	}
	return nil
}
```

---

## C Bridge Layer

### Step 4: Create C Bridge Header

**File:** `loxilb-ebpf/common/sockproxy_newsecurity.h`

```c
/*
 * Copyright (c) 2026 LoxiLB Authors
 * SPDX short identifier: BSD-3-Clause
 */

#ifndef __SOCKPROXY_NEWSECURITY_H__
#define __SOCKPROXY_NEWSECURITY_H__

#include <stdint.h>
#include <stdbool.h>
#include <stdatomic.h>

// Scan result structure (must match CGO definition)
typedef struct {
    uint8_t decision;        // 0=unspecified, 1=allow, 2=block
    char *reason;            // Explanation (caller must free)
    float score;             // Confidence score (0.0-1.0)
    uint8_t status;          // 0=unspecified, 1=success, 2=error
    char error_msg[256];     // Error description
} newsecurity_scan_result_t;

// Statistics
typedef struct {
    _Atomic uint64_t requests_scanned;
    _Atomic uint64_t threats_detected;
    _Atomic uint64_t requests_blocked;
    _Atomic uint64_t scan_errors;
    _Atomic uint64_t circuit_breaker_opens;
    _Atomic uint64_t circuit_breaker_rejects;
} newsecurity_stats_t;

// CGO Function declarations (implemented in Go)
extern int llb_newsecurity_init(const char *server_url);
extern int llb_newsecurity_scan(
    const char *content,
    newsecurity_scan_result_t *result
);
extern int llb_newsecurity_health_check(void);
extern void llb_newsecurity_free_result(newsecurity_scan_result_t *result);
extern int llb_newsecurity_close(void);

// C Helper functions
int sockproxy_newsecurity_init(const char *server_url);
int sockproxy_newsecurity_scan_request(
    const char *method,
    const char *path,
    const char *body,
    newsecurity_scan_result_t *result
);
bool sockproxy_newsecurity_should_block(newsecurity_scan_result_t *result);
newsecurity_stats_t* newsecurity_get_stats(void);
void newsecurity_reset_stats(void);

#endif /* __SOCKPROXY_NEWSECURITY_H__ */
```

### Step 5: Implement C Bridge

**File:** `loxilb-ebpf/common/sockproxy_newsecurity.c`

```c
/*
 * Copyright (c) 2026 LoxiLB Authors
 * SPDX short identifier: BSD-3-Clause
 */

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>
#include <stdatomic.h>
#include <errno.h>
#include <time.h>
#include "sockproxy_newsecurity.h"
#include "newsecurity_config.h"
#include "log.h"

// Global statistics
static newsecurity_stats_t g_stats = {0};

// Circuit breaker state
typedef struct {
    _Atomic int state;                // 0=closed, 1=open, 2=half-open
    _Atomic uint64_t failure_count;
    _Atomic uint64_t success_count;
    _Atomic time_t last_failure_time;
} circuit_breaker_t;

static circuit_breaker_t g_circuit_breaker = {
    .state = 0,  // CLOSED
    .failure_count = 0,
    .success_count = 0,
    .last_failure_time = 0,
};

/**
 * Initialize client
 */
int sockproxy_newsecurity_init(const char *server_url) {
    int ret = llb_newsecurity_init(server_url);
    if (ret != 0) {
        log_error("[NewSecurity] Initialization failed for %s\n", server_url);
        return -1;
    }

    log_info("[NewSecurity] Initialized with server: %s\n", server_url);
    return 0;
}

/**
 * Check circuit breaker
 */
static int newsecurity_circuit_breaker_allow_request(void) {
    int state = atomic_load(&g_circuit_breaker.state);

    if (state == 0) {  // CLOSED
        return 1;
    }

    if (state == 1) {  // OPEN
        time_t now = time(NULL);
        time_t last_failure = atomic_load(&g_circuit_breaker.last_failure_time);
        newsecurity_config_shm_t *cfg = newsecurity_config_get();
        uint32_t timeout = cfg ? cfg->circuit_breaker_timeout_sec : 60;

        if ((now - last_failure) >= timeout) {
            atomic_store(&g_circuit_breaker.state, 2);  // HALF_OPEN
            log_info("[NewSecurity-CB] Circuit HALF-OPEN (testing recovery)\n");
            return 1;
        }

        atomic_fetch_add(&g_stats.circuit_breaker_rejects, 1);
        return 0;
    }

    // HALF_OPEN - allow test request
    return 1;
}

/**
 * Record success
 */
static void newsecurity_circuit_breaker_record_success(void) {
    int state = atomic_load(&g_circuit_breaker.state);

    if (state == 2) {  // HALF_OPEN
        uint64_t successes = atomic_fetch_add(&g_circuit_breaker.success_count, 1) + 1;
        newsecurity_config_shm_t *cfg = newsecurity_config_get();
        uint32_t threshold = cfg ? cfg->circuit_breaker_success_threshold : 3;

        if (successes >= threshold) {
            atomic_store(&g_circuit_breaker.state, 0);  // CLOSED
            atomic_store(&g_circuit_breaker.failure_count, 0);
            atomic_store(&g_circuit_breaker.success_count, 0);
            log_info("[NewSecurity-CB] Circuit CLOSED\n");
        }
    }
}

/**
 * Record failure
 */
static void newsecurity_circuit_breaker_record_failure(void) {
    int state = atomic_load(&g_circuit_breaker.state);
    newsecurity_config_shm_t *cfg = newsecurity_config_get();
    if (!cfg) return;

    if (state == 0) {  // CLOSED
        uint64_t failures = atomic_fetch_add(&g_circuit_breaker.failure_count, 1) + 1;

        if (failures >= cfg->circuit_breaker_threshold) {
            atomic_store(&g_circuit_breaker.state, 1);  // OPEN
            atomic_store(&g_circuit_breaker.last_failure_time, time(NULL));
            atomic_fetch_add(&g_stats.circuit_breaker_opens, 1);
            log_warn("[NewSecurity-CB] Circuit OPENED\n");
        }
    } else if (state == 2) {  // HALF_OPEN
        atomic_store(&g_circuit_breaker.state, 1);  // OPEN
        atomic_store(&g_circuit_breaker.last_failure_time, time(NULL));
        atomic_store(&g_circuit_breaker.success_count, 0);
        log_warn("[NewSecurity-CB] Circuit RE-OPENED\n");
    }
}

/**
 * Scan request
 */
int sockproxy_newsecurity_scan_request(
    const char *method,
    const char *path,
    const char *body,
    newsecurity_scan_result_t *result
) {
    if (!newsecurity_config_is_enabled()) {
        result->decision = 1;  // ALLOW
        result->status = 1;    // SUCCESS
        result->score = 0.0f;
        result->reason = NULL;
        result->error_msg[0] = '\0';
        return 0;
    }

    // Check circuit breaker
    if (!newsecurity_circuit_breaker_allow_request()) {
        newsecurity_config_shm_t *cfg = newsecurity_config_get();
        if (cfg && cfg->fail_closed) {
            result->decision = 2;  // BLOCK
            strcpy(result->error_msg, "Circuit breaker open (fail-closed)");
        } else {
            result->decision = 1;  // ALLOW
            strcpy(result->error_msg, "Circuit breaker open (fail-open)");
        }
        result->status = 2;  // ERROR
        result->score = 0.0f;
        result->reason = NULL;
        return 0;
    }

    // Combine method, path, body
    char content[8192];
    int len = snprintf(content, sizeof(content), "%s %s\n%s",
                      method ? method : "UNKNOWN",
                      path ? path : "/",
                      body ? body : "");

    if (len >= sizeof(content)) {
        strcpy(result->error_msg, "Content too large");
        result->decision = 1;  // ALLOW (fail-open)
        result->status = 2;    // ERROR
        result->score = 0.0f;
        result->reason = NULL;
        atomic_fetch_add(&g_stats.scan_errors, 1);
        newsecurity_circuit_breaker_record_failure();
        return -1;
    }

    // Track request
    atomic_fetch_add(&g_stats.requests_scanned, 1);

    // Call Go bridge
    int ret = llb_newsecurity_scan(content, result);

    if (ret != 0) {
        newsecurity_circuit_breaker_record_failure();
        atomic_fetch_add(&g_stats.scan_errors, 1);

        newsecurity_config_shm_t *cfg = newsecurity_config_get();
        if (cfg && cfg->fail_closed) {
            result->decision = 2;  // BLOCK
        } else {
            result->decision = 1;  // ALLOW
        }
        return -1;
    }

    newsecurity_circuit_breaker_record_success();

    if (result->decision == 2) {  // BLOCK
        atomic_fetch_add(&g_stats.threats_detected, 1);
        atomic_fetch_add(&g_stats.requests_blocked, 1);
    }

    return 0;
}

/**
 * Check if should block
 */
bool sockproxy_newsecurity_should_block(newsecurity_scan_result_t *result) {
    if (!result) return false;

    if (result->decision == 2) {  // BLOCK
        return true;
    }

    newsecurity_config_shm_t *cfg = newsecurity_config_get();
    if (cfg && result->score >= cfg->threshold) {
        return true;
    }

    return false;
}

/**
 * Get statistics
 */
newsecurity_stats_t* newsecurity_get_stats(void) {
    return &g_stats;
}

/**
 * Reset statistics
 */
void newsecurity_reset_stats(void) {
    memset(&g_stats, 0, sizeof(newsecurity_stats_t));
}
```

---

## Go Integration Layer

Due to length constraints, I'll create the remaining sections in a separate document. Would you like me to:

1. Create Part 2 with Go Integration Layer, REST API Layer, and Testing?
2. Create Part 3 with gRPC Service Implementation and Deployment?
3. Create a Quick Start guide?

Which would you prefer first?
