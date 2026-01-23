# E2AP Protocol Integration Guide for LoxiLB

**Version:** 1.0  
**Date:** January 21, 2026  
**Status:** Integration Design Document

---

## Table of Contents

1. [Executive Summary](#1-executive-summary)
2. [Protocol Overview](#2-protocol-overview)
3. [Current NGAP Architecture Analysis](#3-current-ngap-architecture-analysis)
4. [E2AP Integration Architecture](#4-e2ap-integration-architecture)
5. [Implementation Roadmap](#5-implementation-roadmap)
6. [Technical Specifications](#6-technical-specifications)
7. [Code Integration Steps](#7-code-integration-steps)
8. [Testing Strategy](#8-testing-strategy)
9. [Appendix](#9-appendix)

---

## 1. Executive Summary

### 1.1 Purpose

This document outlines the integration of **E2AP (E2 Application Protocol)** into LoxiLB's Service Communication Proxy (SCP), following the proven architecture established for NGAP protocol integration. E2AP enables Near-RT RIC (RAN Intelligent Controller) communication with RAN nodes for intelligent RAN control and optimization.

### 1.2 Business Value

- **O-RAN Support**: Enable LoxiLB as O-RAN Service Communication Proxy for E2 interface
- **RIC Scalability**: Load balance E2 messages across multiple Near-RT RIC instances
- **xApp Optimization**: Support intelligent xApp selection based on E2 procedures
- **Market Expansion**: Enter O-RAN ecosystem (projected $10B+ market by 2027)

### 1.3 Key Deliverables

| Deliverable | Description | Timeline |
|-------------|-------------|----------|
| E2AP ASN.1 Library | Generated C code from 3GPP specs | Week 1-2 |
| e2ap_helper.c | E2 message parsing helpers | Week 3-4 |
| E2-aware Load Balancing | RIC selection algorithms | Week 5-6 |
| Integration Testing | O-RAN test scenarios | Week 7-8 |

**Total Timeline:** 8 weeks (2 months)

---

## 2. Protocol Overview

### 2.1 E2AP (E2 Application Protocol)

**Specification:** O-RAN WG3, 3GPP-inspired (aligned with TS 36.423/38.423)

**Purpose:** Communication protocol between:
- **E2 Node** (gNB, ng-eNB, en-gNB) ↔ **Near-RT RIC**
- Enables RAN control, monitoring, and optimization

**Key Features:**
- Service Models (KPMs, RAN Control, UE Context Management)
- Subscription management for RAN data
- RIC Service Updates and control procedures
- Real-time (near-RT: <1 second latency)

### 2.2 E2 Interface Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                    O-RAN Architecture                       │
│                                                             │
│  ┌────────────┐                      ┌─────────────────┐    │
│  │  Non-RT    │                      │   Near-RT RIC   │    │
│  │    RIC     │ ◄─────A1─────────►   │  (xApps)        │    │
│  │            │                      │  ┌───────────┐  │    │
│  └────────────┘                      │  │ xApp 1    │  │    │
│                                      │  │ xApp 2    │  │    │
│                                      │  │ xApp 3    │  │    │
│                                      │  └───────────┘  │    │
│                                      └────────┬────────┘    │
│                                               │             │
│                                               │ E2          │
│                                               │             │
│                        ┌──────────────────────┴──────┐      │
│                        │  LoxiLB E2 SCP (NEW)        │      │
│                        │  • Load Balancing           │      │
│                        │  • Service Model Routing    │      │
│                        │  • Subscription Management  │      │
│                        └──────────┬──────────────────┘      │
│                                   │ E2                      │
│                 ┌─────────────────┼──────────────────┐      │
│                 │                 │                  │      │
│          ┌──────▼──────┐   ┌──────▼──────┐   ┌──────▼──────┐│
│          │   gNB 1     │   │   gNB 2     │   │   gNB 3     ││
│          │  (E2 Node)  │   │  (E2 Node)  │   │  (E2 Node)  ││
│          └─────────────┘   └─────────────┘   └─────────────┘│
│                                                             │
└─────────────────────────────────────────────────────────────┘
```

### 2.3 E2AP vs NGAP Comparison

| Aspect | NGAP (N2) | E2AP |
|--------|-----------|------|
| **Specification** | 3GPP TS 38.413 | O-RAN WG3 E2AP v3.0 |
| **Interfaces** | gNB ↔ AMF | E2 Node ↔ Near-RT RIC |
| **Purpose** | UE connection, mobility | RAN optimization, control |
| **Latency** | < 50ms typical | < 1 second (near-RT) |
| **Message Types** | 50+ procedures | 20+ procedures + Service Models |
| **Load Balancing** | UE-based, Hash-based | Service Model-based, xApp-aware |
| **State Management** | UE sessions | RIC Subscriptions |
| **Transport** | SCTP | SCTP (mandatory) |

### 2.4 E2AP Key Procedures

| Procedure | Direction | Purpose |
|-----------|-----------|---------|
| **E2 Setup** | E2 Node → RIC | Register E2 Node, advertise capabilities |
| **E2 Setup Response** | RIC → E2 Node | Confirm registration |
| **RIC Subscription** | RIC → E2 Node | Subscribe to RAN metrics/events |
| **RIC Subscription Response** | E2 Node → RIC | Confirm subscription |
| **RIC Indication** | E2 Node → RIC | Periodic/event-driven RAN data |
| **RIC Control Request** | RIC → E2 Node | Command RAN action |
| **RIC Control Ack** | E2 Node → RIC | Confirm control |
| **RIC Service Update** | RIC → E2 Node | Update available services |
| **E2 Node Configuration Update** | E2 Node → RIC | Update node config |
| **E2 Reset** | Either | Reset E2 connection |

---

## 3. Current NGAP Architecture Analysis

### 3.1 Proven NGAP Integration Pattern

**Directory Structure:**
```
loxilb-scp/
├── loxilb-ebpf/
│   ├── proto/
│   │   └── ngap/              # NGAP ASN.1 generated code
│   │       ├── ngap.asn       # ASN.1 source (if kept)
│   │       ├── NGAP_*.c/.h    # 1000+ generated files
│   │       ├── Makefile       # Build library
│   │       └── libllbngap.a   # Compiled library
│   ├── common/
│   │   ├── ngap_helper.c      # NGAP parsing wrappers
│   │   ├── ngap_helper.h      # Helper API
│   │   ├── sockproxy.c        # Main proxy with N2 modes
│   │   └── sockproxy.h        # Proxy definitions
└── pkg/
    └── loxinet/
        ├── dpebpf_linux.go    # eBPF integration
        ├── rules.go           # Configuration mapping
        └── dpbroker.go        # Constants

```

### 3.2 Key Integration Points

#### 3.2.1 ASN.1 Code Generation
```bash
# Command used for NGAP (from header comment):
asn1c -pdu=all -fcompound-names -findirect-choice \
      -fno-include-deps -no-gen-BER -no-gen-XER \
      -no-gen-OER -no-gen-UPER -no-gen-JER \
      ngap.asn
```

**Result:**
- Generates C structs for all NGAP messages
- APER encoder/decoder (Aligned Packed Encoding Rules)
- Type descriptors for runtime introspection

#### 3.2.2 Helper Functions Pattern

**File:** `loxilb-ebpf/common/ngap_helper.c`

```c
// Extract UE identifier from NGAP message
int ngap_proto_unmarshal_ueid(void *msg, size_t len, 
                               uint32_t *identifier, int *do_buf);

// Select endpoint based on NGAP procedure
int ngap_proto_epsel_helper(void *msg, size_t len, 
                             int max_eps, int *do_buf);
```

**Pattern:**
1. Decode ASN.1 message using `aper_decode()`
2. Extract Information Elements (IEs) using switch/case
3. Return extracted data + routing decision
4. Signal special handling (broadcast, buffer setup message)

#### 3.2.3 Load Balancing Modes

**Constants:** `loxilb-ebpf/common/sockproxy.h`
```c
#define PROXY_SEL_RR      0    // Round-robin
#define PROXY_SEL_HASH    1    // Generic hash
#define PROXY_SEL_N2      2    // NGAP stateless
#define PROXY_SEL_N2_DET  3    // NGAP deterministic
```

**Integration:** `loxilb-ebpf/common/sockproxy.c`
```c
switch (epval->sel) {
case PROXY_SEL_N2:
    // Stateless NGAP routing
    *ep = ngap_proto_epsel_helper(inbuf, insz, n_rfd_active, &do_buf);
    break;
    
case PROXY_SEL_N2_DET:
    // Stateful NGAP with UE session tracking
    int sel_result = ngap_proto_epsel_helper(...);
    ngap_proto_unmarshal_ueid(..., &ue_identifier, ...);
    // UE session management logic
    break;
}
```

### 3.3 Build System Integration

**File:** `loxilb-ebpf/proto/ngap/Makefile`
```makefile
include Makefile.am.libasncodec

NAME=llbngap
LIBNAME=lib-$(NAME)

LIBS += -lm
CFLAGS += $(ASN_MODULE_CFLAGS) -DASN_PDU_COLLECTION -I.
ASN_LIBRARY ?= $(LIBNAME).a

all: $(ASN_LIBRARY)

$(ASN_LIBRARY): $(ASN_MODULE_SRCS:.c=.o)
	$(AR) rcs $@ $(ASN_MODULE_SRCS:.c=.o)
```

**CGO Linkage:** `pkg/loxinet/dpebpf_linux.go`
```go
/*
#cgo LDFLAGS: -L${SRCDIR}/../../loxilb-ebpf/proto/ngap -lllbngap -lm
*/
```

---

## 4. E2AP Integration Architecture

### 4.1 Proposed Directory Structure

```
loxilb-scp/
├── loxilb-ebpf/
│   ├── proto/
│   │   ├── ngap/              # Existing NGAP
│   │   └── e2ap/              # NEW: E2AP integration
│   │       ├── e2ap-v3.0.asn  # ASN.1 source from O-RAN
│   │       ├── E2AP_*.c/.h    # Generated E2AP structs
│   │       ├── Makefile       # Build lible2ap.a
│   │       └── lible2ap.a     # Compiled library
│   ├── common/
│   │   ├── ngap_helper.c      # Existing
│   │   ├── e2ap_helper.c      # NEW: E2AP parsing wrappers
│   │   ├── e2ap_helper.h      # NEW: E2AP helper API
│   │   ├── sockproxy.c        # Enhanced with E2 modes
│   │   └── sockproxy.h        # Add E2 constants
└── pkg/
    └── loxinet/
        ├── dpebpf_linux.go    # Add E2AP linkage
        ├── rules.go           # Add E2 selection modes
        └── dpbroker.go        # Add E2 constants
```

### 4.2 E2AP Helper Functions Design

**File:** `loxilb-ebpf/common/e2ap_helper.h`

```c
#ifndef __E2AP_PROTO_HELPER_H__
#define __E2AP_PROTO_HELPER_H__

#include <stdint.h>
#include <stddef.h>

/**
 * E2AP message classification
 */
typedef enum {
    E2AP_MSG_UNKNOWN = 0,
    E2AP_MSG_E2_SETUP_REQUEST,
    E2AP_MSG_E2_SETUP_RESPONSE,
    E2AP_MSG_RIC_SUBSCRIPTION_REQUEST,
    E2AP_MSG_RIC_SUBSCRIPTION_RESPONSE,
    E2AP_MSG_RIC_INDICATION,
    E2AP_MSG_RIC_CONTROL_REQUEST,
    E2AP_MSG_RIC_CONTROL_ACK,
    E2AP_MSG_RIC_SERVICE_UPDATE,
    E2AP_MSG_E2_RESET,
    E2AP_MSG_BROADCAST,
} e2ap_msg_type_t;

/**
 * E2AP message information structure
 */
typedef struct e2ap_msg_info {
    e2ap_msg_type_t msg_type;
    
    // E2 Node identification
    uint32_t global_e2node_id;    // Unique E2 Node ID
    bool has_e2node_id;
    
    // RIC Request ID (for subscriptions/indications)
    uint32_t ric_request_id;      // RIC Requestor ID
    uint32_t ric_instance_id;     // RIC Instance ID
    bool has_ric_request_id;
    
    // RAN Function ID (Service Model identifier)
    uint32_t ran_function_id;     // E2SM KPM, RC, etc.
    bool has_ran_function_id;
    
    // Action ID (for control procedures)
    uint32_t ric_action_id;
    bool has_ric_action_id;
    
    // Message flags
    bool is_broadcast;            // E2 Setup, Service Update
    bool is_indication;           // Periodic RAN data
    bool requires_subscription;   // Needs sub context
    bool should_buffer;           // Buffer setup message
    
} e2ap_msg_info_t;

/**
 * Parse E2AP message and extract key information
 * @param msg: E2AP message buffer
 * @param len: Message length
 * @param info: Output structure (populated on success)
 * @return: 0 on success, -1 on error, -2 for response messages
 */
int e2ap_proto_parse_full(void *msg, size_t len, e2ap_msg_info_t *info);

/**
 * Extract RIC Request ID for subscription tracking
 * @param msg: E2AP message buffer
 * @param len: Message length
 * @param request_id: Output RIC Request ID (combined)
 * @param do_buf: Output flag for message buffering
 * @return: 0 on success, negative on error
 */
int e2ap_proto_unmarshal_requestid(void *msg, size_t len, 
                                    uint64_t *request_id, int *do_buf);

/**
 * Select RIC endpoint based on E2AP procedure and Service Model
 * @param msg: E2AP message buffer
 * @param len: Message length
 * @param max_eps: Maximum number of endpoints
 * @param do_buf: Output flag for message buffering
 * @return: Selected endpoint index (0-based), -1 for broadcast, -2 for error
 */
int e2ap_proto_epsel_helper(void *msg, size_t len, 
                            int max_eps, int *do_buf);

/**
 * Extract RAN Function ID (Service Model identifier)
 * @param msg: E2AP message buffer
 * @param len: Message length
 * @param ran_function_id: Output RAN Function ID
 * @return: 0 on success, negative on error
 */
int e2ap_proto_extract_ranfunction(void *msg, size_t len,
                                   uint32_t *ran_function_id);

#endif /* __E2AP_PROTO_HELPER_H__ */
```

### 4.3 Load Balancing Modes

**Enhanced Constants:** `loxilb-ebpf/common/sockproxy.h`

```c
// Existing NGAP modes
#define PROXY_SEL_RR      0    // Round-robin
#define PROXY_SEL_HASH    1    // Generic hash
#define PROXY_SEL_N2      2    // NGAP stateless
#define PROXY_SEL_N2_DET  3    // NGAP deterministic

// NEW: E2AP modes
#define PROXY_SEL_E2      4    // E2AP stateless (RAN Function hash)
#define PROXY_SEL_E2_SUB  5    // E2AP subscription-aware (persistent)
#define PROXY_SEL_E2_XAPP 6    // E2AP xApp-aware (intelligent routing)
```

### 4.4 RIC Subscription Tracking

**Data Structure:** `loxilb-ebpf/common/sockproxy.h`

```c
/**
 * RIC Subscription session tracking (similar to proxy_ue_session_t)
 */
typedef struct ric_subscription_session {
    // Primary key: RIC Request ID (Requestor + Instance)
    uint64_t ric_request_id;     // Hash key
    
    // E2 Node identification
    uint32_t e2node_id;
    
    // Service Model
    uint32_t ran_function_id;    // E2SM-KPM, E2SM-RC, etc.
    
    // Binding to RIC endpoint
    int primary_ric_idx;         // Bound RIC (xApp instance)
    
    // State
    enum {
        SUB_STATE_PENDING,
        SUB_STATE_ACTIVE,
        SUB_STATE_FAILED,
        SUB_STATE_DELETING
    } state;
    
    // Timestamps
    time_t created_at;
    time_t last_indication;      // Last RIC Indication received
    
    // Statistics
    uint32_t indication_count;   // Number of indications received
    uint32_t missed_indications; // Gaps in expected reports
    
    UT_hash_handle hh;
} ric_subscription_session_t;
```

### 4.5 E2 Node Registry

**Data Structure:** `loxilb-ebpf/common/sockproxy.h`

```c
/**
 * E2 Node association tracking (similar to gnb_association_t)
 */
typedef struct e2node_association {
    // Hash key: SCTP association ID
    uint32_t sctp_assoc_id;
    
    // Transport identity
    uint32_t source_ip;
    uint16_t source_port;
    
    // E2 identity
    uint32_t global_e2node_id;   // GlobalE2node-ID
    char e2node_name[256];       // Human-readable name
    
    // Supported RAN Functions (Service Models)
    struct {
        uint32_t ran_function_id;
        char ran_function_name[64];  // "ORAN-E2SM-KPM", "ORAN-E2SM-RC"
        bool is_supported;
    } ran_functions[16];
    uint8_t num_ran_functions;
    
    // State
    enum {
        E2NODE_STATE_NEW,
        E2NODE_STATE_SETUP_COMPLETE,
        E2NODE_STATE_ACTIVE,
        E2NODE_STATE_SUSPENDED
    } state;
    
    // Statistics
    uint32_t total_subscriptions;
    uint32_t active_subscriptions;
    uint32_t indication_rate_per_sec;
    
    // Linked structures
    proxy_fd_ent_t *pfe;
    
    UT_hash_handle hh;
} e2node_association_t;
```

---

## 5. Implementation Roadmap

### Phase 1: E2AP ASN.1 Library Generation (Week 1-2)

**Objectives:**
- Obtain E2AP ASN.1 specification
- Generate C code using asn1c
- Build static library

**Tasks:**
1. **Download E2AP Specification**
   - Source: O-RAN WG3 E2AP v3.0 (latest stable)
   - Alternative: Extract from O-RAN SC repositories
   - Files: `e2ap-v3.0.asn`, `e2sm-kpm.asn`, `e2sm-rc.asn`

2. **Generate C Code**
   ```bash
   cd loxilb-ebpf/proto/e2ap
   
   # Download asn1c compiler (if not installed)
   git clone https://github.com/mouse07410/asn1c.git
   cd asn1c && autoreconf -iv && ./configure && make && sudo make install
   
   # Generate E2AP code (similar to NGAP)
   asn1c -pdu=all -fcompound-names -findirect-choice \
         -fno-include-deps -no-gen-BER -no-gen-XER \
         -no-gen-OER -no-gen-UPER -no-gen-JER \
         e2ap-v3.0.asn e2sm-kpm.asn e2sm-rc.asn
   
   # Verify generated files
   ls E2AP_*.c E2AP_*.h | wc -l  # Should see 200+ files
   ```

3. **Create Makefile**
   ```makefile
   # File: loxilb-ebpf/proto/e2ap/Makefile
   
   include Makefile.am.libasncodec
   
   NAME=lle2ap
   LIBNAME=lib-$(NAME)
   PREFIX?=/usr/local/sbin/
   
   LIBS += -lm
   CFLAGS += $(ASN_MODULE_CFLAGS) -DASN_PDU_COLLECTION -I.
   ASN_LIBRARY ?= $(LIBNAME).a
   
   .PHONY: all clean install
   
   all: $(ASN_LIBRARY)
   
   $(ASN_LIBRARY): $(ASN_MODULE_SRCS:.c=.o)
   	$(AR) rcs $@ $(ASN_MODULE_SRCS:.c=.o)
   
   .c.o:
   	$(CC) $(CFLAGS) -o $@ -c $<
   
   clean:
   	rm -f $(ASN_MODULE_SRCS:.c=.o) $(ASN_LIBRARY)
   
   install:
   	install -d $(PREFIX)
   	install -m 644 $(ASN_LIBRARY) $(PREFIX)
   ```

4. **Build and Verify**
   ```bash
   make clean && make
   ls -lh lible2ap.a  # Should be 5-10 MB
   ```

**Success Criteria:**
- E2AP library compiles without errors
- All E2AP message types available as C structs
- Library size 5-10 MB (similar to NGAP)

---

### Phase 2: E2AP Helper Implementation (Week 3-4)

**Objectives:**
- Implement e2ap_helper.c with parsing functions
- Extract key IEs from E2AP messages
- Integrate with sockproxy.c

**Implementation:**

**File:** `loxilb-ebpf/common/e2ap_helper.c`

```c
/*
 * Copyright (c) 2026 NetLOX Inc
 * E2AP Protocol Helper Functions
 */

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>
#include <errno.h>

#include "log.h"
#include "e2ap.h"
#include "e2ap_helper.h"

/**
 * Parse E2AP message and extract comprehensive information
 */
int e2ap_proto_parse_full(void *msg, size_t len, e2ap_msg_info_t *info)
{
    E2AP_E2AP_PDU_t pdu = { 0 };
    asn_dec_rval_t rc;
    
    memset(info, 0, sizeof(e2ap_msg_info_t));
    
    // Decode E2AP PDU
    rc = aper_decode(NULL, &asn_DEF_E2AP_E2AP_PDU, 
                     (void **)&pdu, msg, len, 0, 0);
    if (rc.code != RC_OK) {
        log_error("E2AP decode failed: %s", 
                  rc.code == RC_WMORE ? "truncated" : "malformed");
        return -EINVAL;
    }
    
    // Determine message type
    switch (pdu.present) {
    case E2AP_E2AP_PDU_PR_initiatingMessage:
        {
            E2AP_InitiatingMessage_t *im = pdu.choice.initiatingMessage;
            
            switch (im->procedureCode) {
            case E2AP_ProcedureCode_id_E2setup:
                info->msg_type = E2AP_MSG_E2_SETUP_REQUEST;
                info->is_broadcast = true;
                info->should_buffer = true;
                
                // Extract E2 Node ID from E2setupRequest
                extract_e2node_id_from_setup(im, info);
                break;
                
            case E2AP_ProcedureCode_id_RICsubscription:
                info->msg_type = E2AP_MSG_RIC_SUBSCRIPTION_REQUEST;
                info->requires_subscription = true;
                
                // Extract RIC Request ID and RAN Function ID
                extract_ric_request_id(im, info);
                extract_ran_function_id(im, info);
                break;
                
            case E2AP_ProcedureCode_id_RICindication:
                info->msg_type = E2AP_MSG_RIC_INDICATION;
                info->is_indication = true;
                info->requires_subscription = true;
                
                // Extract RIC Request ID for routing
                extract_ric_request_id(im, info);
                break;
                
            case E2AP_ProcedureCode_id_RICcontrol:
                info->msg_type = E2AP_MSG_RIC_CONTROL_REQUEST;
                
                // Extract RIC Request ID and Action ID
                extract_ric_request_id(im, info);
                extract_ric_action_id(im, info);
                break;
                
            case E2AP_ProcedureCode_id_RICserviceUpdate:
                info->msg_type = E2AP_MSG_RIC_SERVICE_UPDATE;
                info->is_broadcast = true;
                break;
                
            case E2AP_ProcedureCode_id_Reset:
                info->msg_type = E2AP_MSG_E2_RESET;
                info->is_broadcast = true;
                break;
                
            default:
                log_debug("E2AP: Unknown procedure code %d", im->procedureCode);
                info->msg_type = E2AP_MSG_UNKNOWN;
                break;
            }
        }
        break;
        
    case E2AP_E2AP_PDU_PR_successfulOutcome:
    case E2AP_E2AP_PDU_PR_unsuccessfulOutcome:
        // Response messages - usually RIC to E2 Node
        ASN_STRUCT_RESET(asn_DEF_E2AP_E2AP_PDU, &pdu);
        return -2; // Signal response message
        
    default:
        ASN_STRUCT_RESET(asn_DEF_E2AP_E2AP_PDU, &pdu);
        return -EINVAL;
    }
    
    ASN_STRUCT_RESET(asn_DEF_E2AP_E2AP_PDU, &pdu);
    return 0;
}

/**
 * Extract RIC Request ID (combines Requestor + Instance)
 */
int e2ap_proto_unmarshal_requestid(void *msg, size_t len, 
                                    uint64_t *request_id, int *do_buf)
{
    e2ap_msg_info_t info;
    int ret = e2ap_proto_parse_full(msg, len, &info);
    
    if (ret < 0) {
        return ret;
    }
    
    if (info.has_ric_request_id) {
        // Combine Requestor (32-bit) + Instance (32-bit) into 64-bit key
        *request_id = ((uint64_t)info.ric_request_id << 32) | 
                      info.ric_instance_id;
        *do_buf = info.should_buffer ? 1 : 0;
        return 0;
    }
    
    return -ENOENT;
}

/**
 * Select RIC endpoint based on E2AP message
 */
int e2ap_proto_epsel_helper(void *msg, size_t len, 
                            int max_eps, int *do_buf)
{
    e2ap_msg_info_t info;
    int ret = e2ap_proto_parse_full(msg, len, &info);
    
    if (ret < 0) {
        return ret;
    }
    
    *do_buf = info.should_buffer ? 1 : 0;
    
    // Broadcast messages (E2 Setup, Service Update) sent to all RICs
    if (info.is_broadcast) {
        log_debug("E2AP broadcast message detected");
        return -1; // Special value for broadcast
    }
    
    // For RIC Indications and Subscriptions, hash on RAN Function ID
    if (info.has_ran_function_id) {
        uint32_t hash = info.ran_function_id % max_eps;
        log_debug("E2AP: RAN Function %d → RIC %d", 
                  info.ran_function_id, hash);
        return hash;
    }
    
    // For Control messages, hash on RIC Request ID
    if (info.has_ric_request_id) {
        uint64_t combined = ((uint64_t)info.ric_request_id << 32) | 
                           info.ric_instance_id;
        uint32_t hash = (uint32_t)((combined >> 16) ^ (combined & 0xFFFF));
        return hash % max_eps;
    }
    
    // Default: round-robin
    return 0;
}

/**
 * Helper: Extract E2 Node ID from E2 Setup Request
 */
static void extract_e2node_id_from_setup(E2AP_InitiatingMessage_t *im,
                                         e2ap_msg_info_t *info)
{
    E2AP_E2setupRequest_t *setup = &im->value.choice.E2setupRequest;
    
    for (int i = 0; i < setup->protocolIEs.list.count; i++) {
        E2AP_E2setupRequestIEs_t *ie = setup->protocolIEs.list.array[i];
        
        switch (ie->id) {
        case E2AP_ProtocolIE_ID_id_GlobalE2node_ID:
            // Extract gNB-DU-ID, gNB-CU-UP-ID, etc.
            // Simplified: take numeric ID from GlobalE2node_ID
            info->global_e2node_id = extract_global_e2node_id(
                &ie->value.choice.GlobalE2node_ID);
            info->has_e2node_id = true;
            break;
        }
    }
}

/**
 * Helper: Extract RIC Request ID from message
 */
static void extract_ric_request_id(E2AP_InitiatingMessage_t *im,
                                   e2ap_msg_info_t *info)
{
    // RIC Request ID consists of:
    // - RIC Requestor ID (identifies requesting xApp)
    // - RIC Instance ID (identifies specific request instance)
    
    // Implementation depends on specific procedure
    // For RICsubscription:
    if (im->procedureCode == E2AP_ProcedureCode_id_RICsubscription) {
        E2AP_RICsubscriptionRequest_t *sub = 
            &im->value.choice.RICsubscriptionRequest;
        
        for (int i = 0; i < sub->protocolIEs.list.count; i++) {
            E2AP_RICsubscriptionRequest_IEs_t *ie = 
                sub->protocolIEs.list.array[i];
            
            if (ie->id == E2AP_ProtocolIE_ID_id_RICrequestID) {
                info->ric_request_id = 
                    ie->value.choice.RICrequestID.ricRequestorID;
                info->ric_instance_id = 
                    ie->value.choice.RICrequestID.ricInstanceID;
                info->has_ric_request_id = true;
                break;
            }
        }
    }
    
    // Similar logic for RICindication, RICcontrol...
}

/**
 * Helper: Extract RAN Function ID (Service Model identifier)
 */
static void extract_ran_function_id(E2AP_InitiatingMessage_t *im,
                                   e2ap_msg_info_t *info)
{
    // RAN Function ID identifies the Service Model
    // Examples: 
    //   - ID 1: ORAN-E2SM-KPM (Key Performance Monitoring)
    //   - ID 2: ORAN-E2SM-RC (RAN Control)
    //   - ID 3: ORAN-E2SM-NI (Network Interface)
    
    if (im->procedureCode == E2AP_ProcedureCode_id_RICsubscription) {
        E2AP_RICsubscriptionRequest_t *sub = 
            &im->value.choice.RICsubscriptionRequest;
        
        for (int i = 0; i < sub->protocolIEs.list.count; i++) {
            E2AP_RICsubscriptionRequest_IEs_t *ie = 
                sub->protocolIEs.list.array[i];
            
            if (ie->id == E2AP_ProtocolIE_ID_id_RANfunctionID) {
                info->ran_function_id = ie->value.choice.RANfunctionID;
                info->has_ran_function_id = true;
                break;
            }
        }
    }
}
```

**Integration in sockproxy.c:**

```c
// Add to sockproxy.c

#include "e2ap_helper.h"

// In proxy_send_to_downstream() function:

switch (epval->sel) {
case PROXY_SEL_RR:
    // ... existing code ...
    break;
    
case PROXY_SEL_N2:
case PROXY_SEL_N2_DET:
    // ... existing NGAP code ...
    break;
    
case PROXY_SEL_E2:
    // NEW: E2AP stateless routing
    *ep = e2ap_proto_epsel_helper(inbuf, insz, n_rfd_active, &do_buf);
    
    if (*ep < 0) {
        // Broadcast message - send to all RICs
        for (int i = 0; i < n_rfd_active; i++) {
            proxy_send_sctp_msg(&epval->eps[i], inbuf, insz);
        }
        return 0; // Skip normal send
    }
    break;
    
case PROXY_SEL_E2_SUB:
    // NEW: E2AP subscription-aware routing
    {
        uint64_t ric_request_id = 0;
        e2ap_proto_unmarshal_requestid(inbuf, insz, &ric_request_id, &do_buf);
        
        // Look up subscription session
        ric_subscription_session_t *sub_session;
        HASH_FIND_INT(epval->ric_subscriptions, &ric_request_id, sub_session);
        
        if (!sub_session) {
            // New subscription - create session
            int sel_result = e2ap_proto_epsel_helper(inbuf, insz, 
                                                     n_rfd_active, &do_buf);
            
            sub_session = create_ric_subscription_session(ric_request_id, 
                                                          sel_result);
            HASH_ADD_INT(epval->ric_subscriptions, ric_request_id, sub_session);
            
            *ep = sel_result;
        } else {
            // Existing subscription - use bound RIC
            *ep = sub_session->primary_ric_idx;
            sub_session->indication_count++;
            sub_session->last_indication = time(NULL);
        }
    }
    break;
    
case PROXY_SEL_E2_XAPP:
    // NEW: Intelligent xApp-aware routing (future enhancement)
    // Could route based on:
    // - xApp capabilities
    // - Load balancing metrics
    // - Service Model affinity
    *ep = e2ap_proto_epsel_helper(inbuf, insz, n_rfd_active, &do_buf);
    break;
    
default:
    // ... existing code ...
    break;
}
```

**Success Criteria:**
- E2AP messages correctly parsed
- RIC Request ID extraction working
- Basic load balancing functional

---

### Phase 3: Go Integration & Configuration (Week 5-6)

**Objectives:**
- Add E2AP constants to Go layer
- Configure E2AP selection modes via API
- Test end-to-end integration

**Implementation:**

**File:** `pkg/loxinet/dpbroker.go`

```go
// Add E2AP selection modes
const (
	EpRR       = 0  // Round-robin
	EpHash     = 1  // Hash-based
	EpN2       = 6  // NGAP stateless
	EpN2Det    = 7  // NGAP deterministic
	EpE2       = 8  // E2AP stateless (NEW)
	EpE2Sub    = 9  // E2AP subscription-aware (NEW)
	EpE2XApp   = 10 // E2AP xApp-aware (NEW)
)
```

**File:** `pkg/loxinet/rules.go`

```go
// In LoadBalancerServiceArg struct handling:

switch at.sel {
case cmn.LbSelRr:
	nWork.EpSel = EpRR
case cmn.LbSelHash:
	nWork.EpSel = EpHash
case cmn.LbSelN2:
	nWork.EpSel = EpN2
case cmn.LbSelN2Det:
	nWork.EpSel = EpN2Det
case cmn.LbSelE2:        // NEW
	nWork.EpSel = EpE2
case cmn.LbSelE2Sub:     // NEW
	nWork.EpSel = EpE2Sub
case cmn.LbSelE2XApp:    // NEW
	nWork.EpSel = EpE2XApp
default:
	return errors.New("malformed-lb-selection")
}
```

**File:** `pkg/loxinet/dpebpf_linux.go`

```go
/*
#cgo LDFLAGS: -L${SRCDIR}/../../loxilb-ebpf/proto/ngap -lllbngap \
              -L${SRCDIR}/../../loxilb-ebpf/proto/e2ap -llle2ap \
              -lm
*/

// In function DatapathH2A:

switch w.EpSel {
case EpRR:
	dat.sel_type = C.NAT_LB_SEL_RR
case EpHash:
	dat.sel_type = C.NAT_LB_SEL_HASH
case EpN2:
	dat.sel_type = C.NAT_LB_SEL_N2
case EpN2Det:
	dat.sel_type = C.NAT_LB_SEL_N2_DET
case EpE2:          // NEW
	dat.sel_type = C.NAT_LB_SEL_E2
case EpE2Sub:       // NEW
	dat.sel_type = C.NAT_LB_SEL_E2_SUB
case EpE2XApp:      // NEW
	dat.sel_type = C.NAT_LB_SEL_E2_XAPP
}
```

**File:** `loxilb-ebpf/common/llb_dpapi.h`

```c
// Add E2AP constants
enum {
  NAT_LB_SEL_RR      = 0,
  NAT_LB_SEL_HASH    = 1,
  NAT_LB_SEL_PRIO    = 2,
  NAT_LB_SEL_RR_PERSIST = 3,
  NAT_LB_SEL_LC      = 4,
  NAT_LB_SEL_N2      = 5,
  NAT_LB_SEL_N2_DET  = 6,
  NAT_LB_SEL_E2      = 7,  // NEW
  NAT_LB_SEL_E2_SUB  = 8,  // NEW
  NAT_LB_SEL_E2_XAPP = 9,  // NEW
};
```

**API Configuration Example:**

```bash
# Configure E2 SCP with subscription-aware load balancing
curl -X POST http://loxilb:11111/netlox/v1/config/loadbalancer \
  -d '{
    "serviceArguments": {
      "externalIP": "10.10.10.1",
      "port": 36421,
      "protocol": "sctp",
      "sel": "e2-sub",
      "mode": "fullproxy"
    },
    "endpoints": [
      {"endpointIP": "192.168.1.10", "targetPort": 36421},
      {"endpointIP": "192.168.1.11", "targetPort": 36421}
    ]
  }'
```

**Success Criteria:**
- E2AP modes configurable via API
- Go constants map to C correctly
- Configuration persists and reloads

---

### Phase 4: Testing & Validation (Week 7-8)

**Test Scenarios:**

#### 4.1 Unit Tests
```bash
# Test E2AP parsing
./test_e2ap_parser \
  --test-setup-request \
  --test-subscription-request \
  --test-indication
```

#### 4.2 Integration Tests with O-RAN SC Simulators

**Setup:**
```bash
# Use O-RAN SC E2 Simulator
git clone https://github.com/o-ran-sc/ric-plt-e2
cd ric-plt-e2/RIC-E2-TERMINATION

# Build E2 Node simulator
make e2sim

# Configure LoxiLB as E2 SCP
# E2 Node → LoxiLB:36421 → RIC:36422-36423
```

**Test Cases:**
1. **E2 Setup**: E2 Node registers, LoxiLB broadcasts to all RICs
2. **RIC Subscription**: RIC1 subscribes to E2SM-KPM, LoxiLB binds session
3. **RIC Indications**: Periodic reports routed to correct RIC
4. **RIC Control**: Control commands from RIC1 routed to E2 Node
5. **Failover**: RIC1 fails, subscriptions migrate to RIC2

#### 4.3 Performance Tests

**Load Test:**
```bash
# 100 E2 Nodes, 1000 subscriptions, 10K indications/sec
./e2_load_test \
  --e2-nodes 100 \
  --subscriptions-per-node 10 \
  --indication-rate 100
```

**Metrics:**
- Throughput: > 50K E2AP messages/sec
- Latency: < 5ms (p99)
- Memory: < 2GB for 100K subscriptions

---

## 6. Technical Specifications

### 6.1 E2AP ASN.1 Sources

**Primary Source:** O-RAN WG3 E2AP Specification v3.0

**Download Locations:**
1. O-RAN Alliance: https://specifications.o-ran.org/
2. O-RAN SC GitHub: https://github.com/o-ran-sc/ric-plt-e2/tree/master/RIC-E2-TERMINATION/3rdparty/oranE2/E2AP-v03.01
3. Alternative: Extract from existing O-RAN implementations

**Required ASN.1 Files:**
- `e2ap-v03.00.asn` - Core E2AP protocol
- `e2sm-kpm-v03.00.asn` - KPM Service Model
- `e2sm-rc-v02.00.asn` - RAN Control Service Model

### 6.2 Service Models (E2SMs)

| Service Model | ID | Purpose |
|---------------|---|---------|
| **E2SM-KPM** | 1 | Key Performance Monitoring |
| **E2SM-RC** | 2 | RAN Control (cell config, UE admission) |
| **E2SM-NI** | 3 | Network Interface monitoring |
| **E2SM-CCC** | 4 | Connected-mode Coverage Control |
| **E2SM-RSM** | 5 | RAN Slice Management |

### 6.3 Performance Requirements

| Metric | Target | Rationale |
|--------|--------|-----------|
| Message Throughput | 50K msg/sec | Support 1000 E2 Nodes @ 50 msg/sec each |
| Latency (p50) | < 1ms | Near-RT RIC requirement |
| Latency (p99) | < 5ms | Acceptable for non-critical xApps |
| Subscription Capacity | 100K concurrent | 1000 nodes × 100 subs/node |
| Memory per Subscription | < 200 bytes | Keep total memory < 20MB |
| E2 Node Capacity | 10K nodes | Enterprise/carrier scale |

---

## 7. Code Integration Steps

### 7.1 Step-by-Step Integration Checklist

```bash
# Step 1: Create E2AP directory
cd /path/to/loxilb-scp/loxilb-ebpf/proto
mkdir e2ap
cd e2ap

# Step 2: Download E2AP ASN.1 specifications
# Manual: Visit O-RAN specifications portal
# Or extract from O-RAN SC repository
wget https://github.com/o-ran-sc/ric-plt-e2/raw/master/RIC-E2-TERMINATION/3rdparty/oranE2/E2AP-v03.01/e2ap-v03.00.asn

# Step 3: Generate C code
asn1c -pdu=all -fcompound-names -findirect-choice \
      -fno-include-deps -no-gen-BER -no-gen-XER \
      -no-gen-OER -no-gen-UPER -no-gen-JER \
      e2ap-v03.00.asn e2sm-kpm-v03.00.asn e2sm-rc-v02.00.asn

# Step 4: Create Makefile (copy from ../ngap and adapt)
cp ../ngap/Makefile .
sed -i 's/llbngap/lle2ap/g' Makefile

# Step 5: Build library
make clean && make
ls -lh lible2ap.a

# Step 6: Create e2ap_helper.h
vi ../common/e2ap_helper.h
# (Copy content from section 4.2 above)

# Step 7: Create e2ap_helper.c
vi ../common/e2ap_helper.c
# (Copy content from Phase 2 above)

# Step 8: Update sockproxy.h
vi ../common/sockproxy.h
# Add:
# - #include "e2ap_helper.h"
# - PROXY_SEL_E2 constants
# - ric_subscription_session_t struct
# - e2node_association_t struct

# Step 9: Update sockproxy.c
vi ../common/sockproxy.c
# Add E2 mode cases in proxy_send_to_downstream()

# Step 10: Update Go integration
cd ../../pkg/loxinet
vi dpbroker.go    # Add EpE2 constants
vi rules.go       # Add LbSelE2 cases
vi dpebpf_linux.go # Add E2AP library linkage

# Step 11: Update C API constants
vi ../../loxilb-ebpf/common/llb_dpapi.h
# Add NAT_LB_SEL_E2* constants

# Step 12: Build and test
cd /path/to/loxilb-scp
make clean && make
./loxilb --help | grep e2  # Verify E2 modes listed
```

### 7.2 Verification Commands

```bash
# Check library linkage
ldd ./loxilb | grep e2ap
# Should show: lible2ap.a => /path/to/lible2ap.a

# Check symbols
nm -C loxilb | grep e2ap_proto
# Should show: e2ap_proto_parse_full, e2ap_proto_epsel_helper

# Test E2AP parsing (unit test)
./test_e2ap_helper
```

---

## 8. Testing Strategy

### 8.1 Development Testing

**Unit Tests:** `loxilb-ebpf/common/test_e2ap_helper.c`

```c
#include "e2ap_helper.h"
#include <assert.h>

void test_e2_setup_parsing() {
    // Craft E2 Setup Request message
    uint8_t e2_setup[] = { /* ... hexdump of E2 Setup ... */ };
    e2ap_msg_info_t info;
    
    int ret = e2ap_proto_parse_full(e2_setup, sizeof(e2_setup), &info);
    
    assert(ret == 0);
    assert(info.msg_type == E2AP_MSG_E2_SETUP_REQUEST);
    assert(info.is_broadcast == true);
    assert(info.has_e2node_id == true);
}

void test_ric_subscription_parsing() {
    uint8_t ric_sub[] = { /* ... */ };
    e2ap_msg_info_t info;
    
    int ret = e2ap_proto_parse_full(ric_sub, sizeof(ric_sub), &info);
    
    assert(ret == 0);
    assert(info.msg_type == E2AP_MSG_RIC_SUBSCRIPTION_REQUEST);
    assert(info.has_ric_request_id == true);
    assert(info.has_ran_function_id == true);
}

int main() {
    test_e2_setup_parsing();
    test_ric_subscription_parsing();
    printf("All tests passed!\n");
    return 0;
}
```

### 8.2 Integration Testing with O-RAN SC

**Test Environment:**
```
┌──────────────┐     ┌──────────────┐     ┌──────────────┐
│  E2Sim       │────►│   LoxiLB     │────►│  Near-RT RIC │
│  (E2 Node)   │     │   E2 SCP     │     │  (RIC1, RIC2)│
│              │ SCTP│              │ SCTP│              │
│ :36420       │     │ :36421       │     │ :36422-36423 │
└──────────────┘     └──────────────┘     └──────────────┘
```

**Test Steps:**
```bash
# Terminal 1: Start RIC instances
docker run -d --name ric1 -p 36422:36422/sctp oransc/ric-plt-e2
docker run -d --name ric2 -p 36423:36423/sctp oransc/ric-plt-e2

# Terminal 2: Start LoxiLB with E2 SCP
./loxilb --config /etc/loxilb/e2-scp.yaml

# Terminal 3: Start E2 Simulator
e2sim --server-ip 127.0.0.1 --server-port 36421

# Verify:
# 1. E2 Setup broadcast to both RICs
# 2. RIC1 subscribes to E2SM-KPM
# 3. Indications routed to RIC1 only
# 4. RIC2 subscribes to E2SM-RC
# 5. Control messages from RIC2 work correctly
```

### 8.3 Performance Testing

**Load Generator:** `test/e2_load_test.go`

```go
package main

import (
    "fmt"
    "time"
)

func main() {
    // Simulate 100 E2 Nodes
    for i := 0; i < 100; i++ {
        go func(nodeID int) {
            // Connect to LoxiLB E2 SCP
            conn := connectE2SCP("127.0.0.1:36421")
            
            // Send E2 Setup
            sendE2Setup(conn, nodeID)
            
            // Simulate 10 subscriptions per node
            for j := 0; j < 10; j++ {
                subID := nodeID*10 + j
                sendRICIndication(conn, subID, 100) // 100 Hz
            }
        }(i)
    }
    
    // Wait and report metrics
    time.Sleep(60 * time.Second)
    reportMetrics()
}
```

**Performance Targets:**
- 100 E2 Nodes × 10 subscriptions × 100 Hz = 100K msg/sec
- Latency < 5ms (p99)
- Zero packet loss
- Memory < 500MB

---

## 9. Appendix

### 9.1 E2AP Message Examples

**E2 Setup Request (Hex:**
```
00 00 00 1e 00 00 02 00 31 00 05 00 00 00 00 01 
00 32 00 0f 00 00 00 0e 67 6e 62 2d 30 30 30 30 
31 00 00 00 00 00
```

**Decoded:**
- Message Type: E2 Setup Request
- Global E2 Node ID: gNB-00001
- RAN Functions Supported: E2SM-KPM, E2SM-RC

### 9.2 Reference Implementations

**O-RAN SC Projects with E2AP:**
1. **RIC Platform E2 Termination**
   - Repo: https://github.com/o-ran-sc/ric-plt-e2
   - Language: C++
   - Features: Full E2AP stack, Service Models

2. **FlexRIC**
   - Repo: https://github.com/o-ran-sc/ric-plt-xapp-frame-cpp
   - Language: C++
   - Features: E2 Agent for OpenAirInterface

3. **NS-3 O-RAN Simulator**
   - Repo: https://github.com/o-ran-sc/sim-ns3-o-ran-e2
   - Language: C++
   - Features: E2 Node simulator for testing

### 9.3 Useful Links

- **O-RAN Alliance Specifications**: https://specifications.o-ran.org/
- **O-RAN SC GitHub**: https://github.com/o-ran-sc
- **asn1c Compiler**: https://github.com/mouse07410/asn1c
- **3GPP TS 36.423 (E-UTRAN X2AP)**: Similar protocol structure
- **LoxiLB Documentation**: https://loxilb-io.github.io/loxilbdocs/

### 9.4 ASN.1 Compiler Options Explained

```bash
asn1c -pdu=all                # Generate all PDU types
      -fcompound-names        # Use compound names (E2AP_xxx)
      -findirect-choice       # Indirect CHOICE types
      -fno-include-deps       # Don't include dependencies
      -no-gen-BER             # Skip BER encoder/decoder
      -no-gen-XER             # Skip XML encoding
      -no-gen-OER             # Skip OER encoding
      -no-gen-UPER            # Skip Unaligned PER
      -no-gen-JER             # Skip JSON encoding
      e2ap-v03.00.asn         # Input ASN.1 file
```

**Why APER only?**
- APER (Aligned PER) is mandatory for E2AP over SCTP
- Reduces binary size by 70% vs including all encodings
- Matches NGAP implementation pattern

### 9.5 Troubleshooting Guide

**Issue: E2AP library won't link**
```bash
# Check library exists
ls -lh loxilb-ebpf/proto/e2ap/lible2ap.a

# Verify CGO flags
grep "LDFLAGS.*e2ap" pkg/loxinet/dpebpf_linux.go

# Test manual linking
gcc test_e2ap.c -Lloxilb-ebpf/proto/e2ap -lle2ap -lm -o test
```

**Issue: E2AP messages not parsed**
```bash
# Enable debug logging
export LOXILB_LOG_LEVEL=DEBUG

# Check for decode errors
journalctl -u loxilb | grep "E2AP decode failed"

# Verify ASN.1 source is correct version
grep "version" loxilb-ebpf/proto/e2ap/e2ap-v03.00.asn
```

**Issue: RIC subscriptions not persisting**
```bash
# Check subscription hash table
gdb loxilb
(gdb) p epval->ric_subscriptions
(gdb) p *(ric_subscription_session_t *)epval->ric_subscriptions

# Verify subscription creation
grep "create_ric_subscription_session" /var/log/loxilb.log
```

---

## Document History

| Version | Date | Author | Changes |
|---------|------|--------|---------|
| 1.0 | 2026-01-21 | Integration Team | Initial E2AP integration guide |

---

**END OF E2AP INTEGRATION GUIDE**

---

## Key Differences: E2AP vs Legacy Load Balancing

### **Why Legacy Load Balancers Can't Support E2AP:**

**1. Protocol Awareness Gap**

| Feature | Legacy L4 LB | LoxiLB NGAP | LoxiLB E2AP (New) |
|---------|--------------|-------------|-------------------|
| **Transport Layer** | TCP/UDP | SCTP | SCTP |
| **Payload Parsing** | ❌ None | ✅ NGAP ASN.1 | ✅ E2AP ASN.1 |
| **Message Type Detection** | ❌ Blind | ✅ 50+ NGAP procedures | ✅ 20+ E2AP procedures |
| **Routing Logic** | 5-tuple hash | UE identifier | **Service Model + Subscription** |

**2. Critical E2AP-Specific Requirements**

```
┌───────────────────────────────────────────────────────────┐
│         E2AP Delta: What Makes It Different?              │
├───────────────────────────────────────────────────────────┤
│                                                           │
│  1️⃣ SERVICE MODEL AWARENESS                               │
│     • E2SM-KPM (Monitoring) → xApp1 (Analytics)           │
│     • E2SM-RC (Control) → xApp2 (Optimization)            │
│     • E2SM-NI (Network) → xApp3 (Management)              │
│     ❌ Legacy LB: Can't read RAN Function ID              │
│                                                           │
│  2️⃣ SUBSCRIPTION PERSISTENCE                              │
│     • RIC Request ID = (Requestor ID, Instance ID)        │
│     • 1 Subscription → 1000s of Indications               │
│     • Must route ALL indications to same RIC              │
│     ❌ Legacy LB: New connection = new backend            │
│                                                           │
│  3️⃣ BROADCAST SEMANTICS                                   │
│     • E2 Setup → ALL RICs (not load balanced)             │
│     • Service Update → ALL RICs                           │
│     • Legacy LB: Picks 1 backend only                     │
│                                                           │
│  4️⃣ MULTI-DIMENSIONAL ROUTING                             │
│     • E2 Node ID + RAN Function + RIC Request ID          │
│     • Dynamic xApp affinity (xApps come and go)           │
│     • ❌ Legacy LB: Static backend list                   │
│                                                           │
│  5️⃣ STATEFUL SESSION TRACKING                             │
│     • Track 100K+ active subscriptions                    │
│     • Per-subscription metrics (indication rate)          │
│     • Subscription lifecycle (PENDING → ACTIVE → DELETE)  │
│     • ❌ Legacy LB: Stateless or simple connection table  │
│                                                           │
└───────────────────────────────────────────────────────────┘
```

### **3. Concrete Example: Why Hash-Based LB Fails**

**Scenario:** E2 Node sends 3 messages for 1 subscription

```bash
# Message 1: RIC Subscription Request (RIC Request ID = 123)
# Legacy LB: hash(src_ip:port) = Backend 1
→ Goes to RIC Instance 1 ✅

# Message 2: RIC Indication #1 (RIC Request ID = 123)
# Legacy LB: New SCTP stream, hash(src_ip:port) = Backend 2
→ Goes to RIC Instance 2 ❌ WRONG!
# RIC Instance 2 has no subscription context → Drops message

# Message 3: RIC Indication #2 (RIC Request ID = 123)
# Legacy LB: hash(src_ip:port) = Backend 3
→ Goes to RIC Instance 3 ❌ WRONG!
# RIC Instance 3 has no subscription context → Drops message

# Result: 66% packet loss, subscription broken
```

**With E2AP-Aware Load Balancing:**
```bash
# Message 1: RIC Subscription Request (RIC Request ID = 123)
# E2AP LB: Parse message, extract RIC Request ID = 123
#          Create subscription session → Bind to RIC 1
→ Goes to RIC Instance 1 ✅

# Message 2: RIC Indication (RIC Request ID = 123)
# E2AP LB: Parse message, lookup RIC Request ID = 123
#          Found existing session → Use bound RIC 1
→ Goes to RIC Instance 1 ✅

# Message 3: RIC Indication (RIC Request ID = 123)
# E2AP LB: Lookup RIC Request ID = 123 → RIC 1
→ Goes to RIC Instance 1 ✅

# Result: 100% success, subscription works correctly
```

### **4. Detailed Delta Table**

| Capability | Legacy L4 LB | NGINX/HAProxy | LoxiLB NGAP | **LoxiLB E2AP** |
|------------|--------------|---------------|-------------|-----------------|
| **SCTP Support** | ⚠️ Limited | ⚠️ Limited | ✅ Native | ✅ Native |
| **ASN.1 Parsing** | ❌ | ❌ | ✅ NGAP only | ✅ **E2AP + NGAP** |
| **Protocol-Aware Routing** | ❌ | ❌ | ✅ UE-based | ✅ **Service Model-based** |
| **Session Affinity** | Simple IP hash | Cookie-based (HTTP) | UE identifier | **RIC Request ID** |
| **Broadcast Support** | ❌ | ❌ | Limited | ✅ **E2 Setup/Update** |
| **Subscription Tracking** | ❌ | ❌ | ❌ | ✅ **100K+ sessions** |
| **Service Model Awareness** | ❌ | ❌ | ❌ | ✅ **E2SM-KPM/RC/NI** |
| **xApp Affinity** | ❌ | ❌ | ❌ | ✅ **Intelligent routing** |
| **Indication Rate Monitoring** | ❌ | ❌ | ❌ | ✅ **Per-subscription** |
| **RAN Function ID Routing** | ❌ | ❌ | ❌ | ✅ **RAN Func → xApp** |

### **5. Code Delta: New Data Structures Required**

```c
// Legacy LB: Only needs basic connection tracking
struct connection {
    uint32_t src_ip;
    uint16_t src_port;
    int backend_index;  // That's it!
};

// NGAP LB: Adds UE session tracking
struct ue_session {
    uint32_t ue_ngap_id;      // UE identifier
    int primary_amf_idx;      // Bound AMF
    time_t last_activity;
};

// E2AP LB: Requires complex multi-dimensional tracking
struct ric_subscription_session {
    // Primary key
    uint64_t ric_request_id;      // (Requestor ID << 32) | Instance ID
    
    // Multi-dimensional identifiers
    uint32_t e2node_id;           // Which E2 Node
    uint32_t ran_function_id;     // Which Service Model (KPM, RC, NI)
    
    // Binding
    int primary_ric_idx;          // Which RIC/xApp instance
    
    // State machine
    enum {
        SUB_STATE_PENDING,
        SUB_STATE_ACTIVE,
        SUB_STATE_FAILED,
        SUB_STATE_DELETING
    } state;
    
    // Performance tracking
    uint32_t indication_count;    // Total indications received
    uint32_t missed_indications;  // Gaps detected
    time_t last_indication;       // For timeout detection
    
    // Service Model specific data
    union {
        struct {
            uint32_t measurement_period_ms;  // For KPM
            uint32_t granularity_ms;
        } kpm;
        struct {
            uint32_t control_action_id;      // For RC
            bool is_active;
        } rc;
    } sm_data;
};

struct e2node_association {
    uint32_t global_e2node_id;
    char e2node_name[256];
    
    // Capability matrix
    struct {
        uint32_t ran_function_id;
        char ran_function_name[64];
        bool is_supported;
    } ran_functions[16];  // E2SM-KPM, E2SM-RC, etc.
    
    uint32_t active_subscriptions;
    uint32_t indication_rate_per_sec;
};
```

### **6. Performance Delta**

| Metric | Legacy LB | NGAP LB | **E2AP LB** |
|--------|-----------|---------|-------------|
| **Throughput** | 1M pps | 100K msg/s | **50K msg/s** (more complex parsing) |
| **Latency (p50)** | < 100μs | < 500μs | **< 1ms** (ASN.1 decode + lookup) |
| **Memory per Session** | 50 bytes | 150 bytes | **200 bytes** (more metadata) |
| **Max Sessions** | 10M | 500K | **100K subscriptions** |
| **State Complexity** | O(1) | O(log N) | **O(log N) with hash** |

### **7. Why O-RAN Needs This**

```
Traditional 5G Architecture (Legacy LB works):
┌─────────┐     ┌────────┐     ┌─────────┐
│  gNB    │────►│ Simple │────►│  AMF    │
│         │     │   LB   │     │         │
└─────────┘     └────────┘     └─────────┘
                    ↑
                    └─ Just forward packets

O-RAN Architecture (Needs E2AP LB):
┌─────────┐     ┌──────────────┐     ┌─────────────┐
│ E2 Node │────►│  E2AP LB     │────►│ Near-RT RIC │
│         │     │  (LoxiLB)    │     │  ┌────────┐ │
│         │     │              │     │  │ xApp 1 │ │ ← KPM
│         │     │ • Parse E2AP │     │  │ xApp 2 │ │ ← RC
│         │     │ • Track Subs │     │  │ xApp 3 │ │ ← NI
│         │     │ • Route by   │     │  └────────┘ │
│         │     │   Service    │     └─────────────┘
│         │     │   Model      │
└─────────┘     └──────────────┘
                       ↑
                       └─ Must understand:
                          • Service Models
                          • Subscriptions
                          • xApp capabilities
```

### **Summary: The Delta**

**Legacy Load Balancers fail for E2AP because:**

1. **No SCTP multi-streaming awareness** - Can't track multiple SCTP streams per association
2. **No ASN.1 parsing** - Can't extract RIC Request ID or RAN Function ID
3. **No subscription persistence** - Each indication might go to a different backend
4. **No broadcast support** - Setup messages need to reach ALL RICs
5. **No Service Model concept** - Can't route KPM to analytics xApp, RC to optimization xApp
6. **No stateful session tracking** - 100K subscriptions × 1000 indications each = state explosion

**The E2AP LB delta is essentially:**
- **Deep Packet Inspection** for SCTP/E2AP
- **Stateful Application-Layer Routing** with subscription tracking
- **Service Model Intelligence** for xApp affinity
- **Broadcast & Unicast Hybrid** for different message types

