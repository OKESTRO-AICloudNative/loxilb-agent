# MCP Server Design for LoxiLB AI Workload Agent

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.0.0 |
| Status | Design Specification |
| Author | LoxiLB Team |
| Date | 2026-02-09 |
| Target | AI Infrastructure Operators |
| Protocol | Model Context Protocol (MCP) v1.0 |

---

## Executive Summary

This document specifies a Model Context Protocol (MCP) server that exposes loxilb-ebpf-agent capabilities to LLM agents. The MCP server enables AI infrastructure operators to use natural language for observability, diagnosis, and troubleshooting of AI workloads through conversational interfaces.

### Key Benefits

- **Natural Language Interface**: Query metrics using plain English instead of PromQL
- **Intelligent Analysis**: LLM-powered root cause analysis and recommendations
- **Automated Troubleshooting**: Step-by-step remediation guidance
- **Context-Aware**: Correlates events across CUDA, vLLM, and system layers
- **Proactive Alerts**: Predictive anomaly detection with explanations

---

## Architecture Overview

```
┌─────────────────────────────────────────────────────────────────────┐
│                    LLM Agent (Claude, GPT-4, etc.)                  │
│                                                                     │
│  "Why is P99 latency high for vllm-server?"                         │
│  "Show me GPU memory leaks in the last hour"                        │
│  "How can I optimize batch size for better throughput?"             │
└────────────────────────────┬────────────────────────────────────────┘
                             │ MCP Protocol (JSON-RPC)
                             │
┌────────────────────────────▼────────────────────────────────────────┐
│                    MCP Server (Go + JSON-RPC)                       │
│  ┌─────────────────────────────────────────────────────────────┐    │
│  │ Tool Registry (25 MCP Tools)                                │    │
│  │  • Metrics Query    • Analysis      • Diagnosis             │    │
│  │  • Troubleshooting  • Alerts        • Configuration         │    │
│  └─────────────────────────────────────────────────────────────┘    │
│  ┌─────────────────────────────────────────────────────────────┐    │
│  │ Intelligent Layers                                          │    │
│  │  • Context Builder     • Correlation Engine                 │    │
│  │  • Anomaly Detector    • Recommendation Engine              │    │
│  └─────────────────────────────────────────────────────────────┘    │
└────────────────────────────┬────────────────────────────────────────┘
                             │
        ┌────────────────────┼────────────────────┐
        │                    │                    │
┌───────▼────────┐  ┌────────▼─────────┐  ┌──────▼──────────┐
│ Prometheus API │  │ Agent REST API   │  │ eBPF Ring Buffer│
│ (Queries)      │  │ (Analysis)       │  │ (Events)        │
└────────────────┘  └──────────────────┘  └─────────────────┘
        │                    │                    │
┌───────▼────────────────────▼────────────────────▼───────────┐
│           loxilb-ebpf-agent (Userspace)                     │
│  • Common Probe  • vLLM Probe  • CUDA Probe                 │
└─────────────────────────────────────────────────────────────┘
```

---

## Agent Discovery & Management

### Discovery Mechanisms

The MCP server supports two methods for discovering distributed loxilb-agents:

#### Method 1: Prometheus Service Discovery (Recommended)

Query Prometheus targets API to discover all active agents dynamically.

**Advantages**:
- Automatic discovery of new agents
- Reflects Prometheus scrape configuration
- Handles agent failures automatically
- No manual configuration updates

**Implementation**:
```go
// pkg/mcp/discovery/prometheus_sd.go
type PrometheusServiceDiscovery struct {
    prometheusURL string
    client        *http.Client
    cache         *AgentCache
    refreshInterval time.Duration
}

func (sd *PrometheusServiceDiscovery) DiscoverAgents(ctx context.Context) ([]*AgentEndpoint, error) {
    // Query Prometheus targets API
    resp, err := sd.client.Get(fmt.Sprintf("%s/api/v1/targets", sd.prometheusURL))
    if err != nil {
        return nil, err
    }
    
    var targets PrometheusTargetsResponse
    json.NewDecoder(resp.Body).Decode(&targets)
    
    agents := []*AgentEndpoint{}
    for _, target := range targets.Data.ActiveTargets {
        // Filter for loxilb-agent targets
        if target.Labels["job"] == "loxilb-agent" {
            agents = append(agents, &AgentEndpoint{
                Node:     target.Labels["instance"],
                Address:  target.ScrapeURL,
                Labels:   target.Labels,
                Health:   target.Health,
                LastSeen: target.LastScrape,
            })
        }
    }
    
    sd.cache.Update(agents)
    return agents, nil
}

// Background refresh
func (sd *PrometheusServiceDiscovery) StartDiscovery(ctx context.Context) {
    ticker := time.NewTicker(sd.refreshInterval)
    defer ticker.Stop()
    
    for {
        select {
        case <-ticker.C:
            agents, err := sd.DiscoverAgents(ctx)
            if err != nil {
                log.Errorf("Agent discovery failed: %v", err)
                continue
            }
            log.Infof("Discovered %d agents", len(agents))
        case <-ctx.Done():
            return
        }
    }
}
```

**Prometheus Query Example**:
```bash
# Get all loxilb-agent targets
curl -s http://localhost:9090/api/v1/targets | \
  jq '.data.activeTargets[] | select(.labels.job == "loxilb-agent") | 
      {instance, health, labels}'
```

---

#### Method 2: Static Configuration

Define agent endpoints in a configuration file (similar to `prometheus.yml`).

**Advantages**:
- Simple and predictable
- Works without Prometheus dependency
- Explicit control over agent list

**Configuration File**: `config/agents.yaml`

```yaml
# Agent discovery configuration
agent_discovery:
  method: "static"  # or "prometheus"
  
  # Static agent list
  static_configs:
    - targets:
        - node: "node-gpu-1"
          address: "http://172.31.43.237:11111"
          labels:
            datacenter: "us-west-2a"
            gpu_type: "a100"
            role: "inference"
        
        - node: "node-gpu-2"
          address: "http://172.31.43.238:11111"
          labels:
            datacenter: "us-west-2a"
            gpu_type: "a100"
            role: "inference"
        
        - node: "node-gpu-3"
          address: "http://172.31.43.239:11111"
          labels:
            datacenter: "us-west-2b"
            gpu_type: "h100"
            role: "training"
  
  # Prometheus service discovery (alternative)
  prometheus_sd:
    enabled: true
    prometheus_url: "http://localhost:9090"
    refresh_interval: "30s"
    job_name: "loxilb-agent"  # Filter by Prometheus job
    
  # Health check configuration
  health_check:
    enabled: true
    interval: "15s"
    timeout: "5s"
    unhealthy_threshold: 3
```

**Implementation**:
```go
// pkg/mcp/discovery/static_sd.go
type StaticServiceDiscovery struct {
    config *StaticConfig
    cache  *AgentCache
}

func (sd *StaticServiceDiscovery) LoadAgents() ([]*AgentEndpoint, error) {
    agents := []*AgentEndpoint{}
    
    for _, target := range sd.config.StaticConfigs.Targets {
        agents = append(agents, &AgentEndpoint{
            Node:    target.Node,
            Address: target.Address,
            Labels:  target.Labels,
            Health:  "unknown",
        })
    }
    
    // Perform health checks
    sd.healthCheckAll(agents)
    sd.cache.Update(agents)
    
    return agents, nil
}

func (sd *StaticServiceDiscovery) healthCheckAll(agents []*AgentEndpoint) {
    var wg sync.WaitGroup
    for _, agent := range agents {
        wg.Add(1)
        go func(a *AgentEndpoint) {
            defer wg.Done()
            
            resp, err := http.Get(fmt.Sprintf("%s/health", a.Address))
            if err != nil || resp.StatusCode != 200 {
                a.Health = "unhealthy"
            } else {
                a.Health = "healthy"
            }
        }(agent)
    }
    wg.Wait()
}
```

---

### Agent Registry

**File**: `pkg/mcp/discovery/registry.go`

```go
type AgentRegistry struct {
    mu       sync.RWMutex
    agents   map[string]*AgentEndpoint  // key: node name
    discovery ServiceDiscovery
}

type AgentEndpoint struct {
    Node         string
    Address      string  // http://ip:port
    Labels       map[string]string
    Health       string  // "healthy", "unhealthy", "unknown"
    LastSeen     time.Time
    PID          int     // Primary process ID (if single workload)
    ProcessList  []int   // Multiple PIDs if multi-workload node
}

// Query methods
func (r *AgentRegistry) GetAgent(node string) (*AgentEndpoint, error)
func (r *AgentRegistry) GetAllAgents() []*AgentEndpoint
func (r *AgentRegistry) GetHealthyAgents() []*AgentEndpoint
func (r *AgentRegistry) GetAgentsByLabel(label, value string) []*AgentEndpoint
func (r *AgentRegistry) GetAgentByPID(pid int) (*AgentEndpoint, error)
```

---

### Cross-Agent Query Capabilities

MCP tools support querying multiple agents:

```go
// Query single agent
request := GetCurrentMetricsRequest{
    Node: "node-gpu-1",  // Optional: specify node
    PID:  12345,
}

// Query all agents
request := GetCurrentMetricsRequest{
    Node: "*",  // Wildcard: query all agents
}

// Query by label selector
request := GetCurrentMetricsRequest{
    LabelSelector: "role=inference,gpu_type=a100",
}
```

---

## MCP Tool Catalog

### Category 1: Metrics Query Tools

#### Tool 1.1: `get_current_metrics`

**Purpose**: Retrieve real-time metrics for a specific process or workload.

**Input Schema**:
```json
{
  "name": "get_current_metrics",
  "description": "Get current metrics for AI workload monitoring across distributed agents",
  "inputSchema": {
    "type": "object",
    "properties": {
      "node": {
        "type": "string",
        "description": "Node name (e.g., 'node-gpu-1'), '*' for all nodes, or omit for PID-based lookup"
      },
      "pid": {
        "type": "integer",
        "description": "Process ID to query (required if node not specified)"
      },
      "label_selector": {
        "type": "string",
        "description": "Label selector (e.g., 'role=inference,gpu_type=a100')",
        "pattern": "^[a-z0-9_]+=.+$"
      },
      "metrics": {
        "type": "array",
        "items": {"type": "string"},
        "description": "Metric names to retrieve (e.g., 'latency', 'gpu_util', 'memory')",
        "default": ["all"]
      },
      "time_range": {
        "type": "string",
        "description": "Time range (e.g., '5m', '1h', '24h')",
        "default": "5m"
      },
      "aggregation": {
        "type": "string",
        "enum": ["none", "avg", "sum", "min", "max"],
        "description": "Aggregation method when querying multiple nodes",
        "default": "none"
      }
    },
    "oneOf": [
      {"required": ["node"]},
      {"required": ["pid"]},
      {"required": ["label_selector"]}
    ]
  }
}
```

**Output Example** (single node):
```json
{
  "node": "node-gpu-1",
  "pid": 12345,
  "process_name": "vllm-server",
  "timestamp": "2026-02-09T14:30:00Z",
  "metrics": {
    "latency": {
      "p50": 48.2,
      "p95": 125.5,
      "p99": 198.5,
      "unit": "ms"
    },
    "gpu_utilization": {
      "value": 82.5,
      "unit": "percent",
      "device_id": 0
    },
    "memory": {
      "allocated_gb": 18.2,
      "freed_gb": 17.8,
      "net_gb": 0.4
    },
    "throughput": {
      "requests_per_sec": 125.3,
      "tokens_per_sec": 15420
    }
  },
  "health_status": "warning",
  "active_alerts": ["HighP99Latency"]
}
```

**Output Example** (multiple nodes with aggregation):
```json
{
  "query": {
    "label_selector": "role=inference",
    "aggregation": "avg",
    "nodes_matched": 3
  },
  "timestamp": "2026-02-09T14:30:00Z",
  "aggregated_metrics": {
    "latency": {
      "p50": 46.5,
      "p95": 128.3,
      "p99": 215.7,
      "unit": "ms"
    },
    "gpu_utilization": {
      "value": 79.8,
      "unit": "percent"
    },
    "throughput": {
      "requests_per_sec": 378.9,
      "tokens_per_sec": 46890
    }
  },
  "per_node_metrics": [
    {
      "node": "node-gpu-1",
      "pid": 12345,
      "metrics": {
        "latency": {"p50": 48.2, "p95": 125.5, "p99": 198.5},
        "gpu_utilization": {"value": 82.5},
        "throughput": {"requests_per_sec": 125.3}
      },
      "health_status": "warning"
    },
    {
      "node": "node-gpu-2",
      "pid": 12346,
      "metrics": {
        "latency": {"p50": 45.8, "p95": 132.0, "p99": 245.2},
        "gpu_utilization": {"value": 78.2},
        "throughput": {"requests_per_sec": 132.1}
      },
      "health_status": "healthy"
    },
    {
      "node": "node-gpu-3",
      "pid": 12347,
      "metrics": {
        "latency": {"p50": 45.5, "p95": 127.5, "p99": 203.4},
        "gpu_utilization": {"value": 78.8},
        "throughput": {"requests_per_sec": 121.5}
      },
      "health_status": "healthy"
    }
  ],
  "comparison": {
    "best_node": "node-gpu-3",
    "worst_node": "node-gpu-2",
    "variance": {
      "p99_latency_ms": 46.7,
      "gpu_utilization_percent": 4.3
    }
  }
}
```

**Implementation**:
```go
// pkg/mcp/tools/metrics.go
type GetCurrentMetricsRequest struct {
    Node          string   `json:"node,omitempty"`
    PID           int      `json:"pid,omitempty"`
    LabelSelector string   `json:"label_selector,omitempty"`
    Metrics       []string `json:"metrics"`
    TimeRange     string   `json:"time_range"`
    Aggregation   string   `json:"aggregation"`
}

func (s *MCPServer) GetCurrentMetrics(ctx context.Context, req GetCurrentMetricsRequest) (*MetricsResponse, error) {
    // Discover target agents based on request
    agents, err := s.discoverTargetAgents(req)
    if err != nil {
        return nil, fmt.Errorf("agent discovery failed: %w", err)
    }
    
    // Query metrics from all target agents
    results := make([]NodeMetrics, len(agents))
    var wg sync.WaitGroup
    var mu sync.Mutex
    
    for i, agent := range agents {
        wg.Add(1)
        go func(idx int, a *AgentEndpoint) {
            defer wg.Done()
            
            // Query Prometheus with instance filter
            queries := s.buildPrometheusQueries(a, req)
            metricsData := s.prometheusClient.QueryBatch(ctx, queries)
            
            // Get active alerts for this agent
            alerts := s.alertManager.GetActiveAlerts(a.Node)
            
            mu.Lock()
            results[idx] = NodeMetrics{
                Node:         a.Node,
                PID:          a.PID,
                Metrics:      parseMetrics(metricsData),
                HealthStatus: determineHealth(metricsData, alerts),
                ActiveAlerts: alerts,
            }
            mu.Unlock()
        }(i, agent)
    }
    wg.Wait()
    
    // Aggregate if requested
    if req.Aggregation != "none" && len(results) > 1 {
        return &MetricsResponse{
            Query:             buildQueryInfo(req, len(agents)),
            AggregatedMetrics: aggregateMetrics(results, req.Aggregation),
            PerNodeMetrics:    results,
            Comparison:        compareNodes(results),
        }, nil
    }
    
    // Single node response
    if len(results) == 1 {
        return &MetricsResponse{
            Node:         results[0].Node,
            PID:          results[0].PID,
            Metrics:      results[0].Metrics,
            HealthStatus: results[0].HealthStatus,
            ActiveAlerts: results[0].ActiveAlerts,
        }, nil
    }
    
    // Multiple nodes without aggregation
    return &MetricsResponse{
        Query:          buildQueryInfo(req, len(agents)),
        PerNodeMetrics: results,
    }, nil
}

func (s *MCPServer) discoverTargetAgents(req GetCurrentMetricsRequest) ([]*AgentEndpoint, error) {
    // Query by node name
    if req.Node != "" {
        if req.Node == "*" {
            return s.agentRegistry.GetHealthyAgents(), nil
        }
        agent, err := s.agentRegistry.GetAgent(req.Node)
        if err != nil {
            return nil, err
        }
        return []*AgentEndpoint{agent}, nil
    }
    
    // Query by PID
    if req.PID != 0 {
        agent, err := s.agentRegistry.GetAgentByPID(req.PID)
        if err != nil {
            return nil, err
        }
        return []*AgentEndpoint{agent}, nil
    }
    
    // Query by label selector
    if req.LabelSelector != "" {
        return s.agentRegistry.GetAgentsByLabelSelector(req.LabelSelector), nil
    }
    
    return nil, fmt.Errorf("must specify node, pid, or label_selector")
}

func (s *MCPServer) buildPrometheusQueries(agent *AgentEndpoint, req GetCurrentMetricsRequest) []string {
    // Build queries with instance filter
    instanceLabel := fmt.Sprintf(`instance="%s"`, agent.Node)
    
    return []string{
        fmt.Sprintf(`histogram_quantile(0.50, rate(loxilb_agent_request_latency_ms_bucket{%s,pid="%d"}[%s]))`,
            instanceLabel, agent.PID, req.TimeRange),
        fmt.Sprintf(`histogram_quantile(0.99, rate(loxilb_agent_request_latency_ms_bucket{%s,pid="%d"}[%s]))`,
            instanceLabel, agent.PID, req.TimeRange),
        fmt.Sprintf(`rate(loxilb_agent_cuda_kernel_duration_seconds_sum{%s,pid="%d"}[%s]) / rate(loxilb_agent_process_wall_clock_seconds{%s}[%s])`,
            instanceLabel, agent.PID, req.TimeRange, instanceLabel, req.TimeRange),
    }
}
```

---

#### Tool 1.2: `query_timeseries`

**Purpose**: Query historical timeseries data with PromQL-like syntax translated from natural language.

**Input Schema**:
```json
{
  "name": "query_timeseries",
  "description": "Query historical timeseries data for analysis",
  "inputSchema": {
    "type": "object",
    "properties": {
      "query": {
        "type": "string",
        "description": "Natural language query or PromQL expression"
      },
      "start_time": {
        "type": "string",
        "description": "Start time (ISO 8601 or relative like '-1h')"
      },
      "end_time": {
        "type": "string",
        "description": "End time (ISO 8601 or 'now')",
        "default": "now"
      },
      "step": {
        "type": "string",
        "description": "Query resolution (e.g., '15s', '1m')",
        "default": "15s"
      }
    },
    "required": ["query", "start_time"]
  }
}
```

**Example Queries**:
- Natural Language: "Show me P99 latency for vllm-server over the last hour"
- Translated PromQL: `histogram_quantile(0.99, rate(loxilb_agent_request_latency_ms_bucket{pid="12345"}[5m]))`

---

### Category 2: Analysis Tools

#### Tool 2.1: `analyze_latency_breakdown`

**Purpose**: Perform detailed latency breakdown analysis across all layers.

**Input Schema**:
```json
{
  "name": "analyze_latency_breakdown",
  "description": "Analyze request latency breakdown across network, framework, and GPU layers",
  "inputSchema": {
    "type": "object",
    "properties": {
      "pid": {
        "type": "integer",
        "description": "Process ID to analyze"
      },
      "time_range": {
        "type": "string",
        "description": "Analysis time window",
        "default": "15m"
      },
      "percentile": {
        "type": "number",
        "description": "Latency percentile to analyze (50, 95, 99)",
        "default": 99
      }
    },
    "required": ["pid"]
  }
}
```

**Output Example**:
```json
{
  "pid": 12345,
  "analysis_window": "15m",
  "total_latency_ms": 502.3,
  "breakdown": {
    "network_ingress": {
      "latency_ms": 1.2,
      "percentage": 0.24,
      "status": "healthy"
    },
    "framework_queue": {
      "latency_ms": 5.5,
      "percentage": 1.09,
      "status": "healthy"
    },
    "batch_formation": {
      "latency_ms": 42.0,
      "percentage": 8.36,
      "status": "warning",
      "recommendation": "Reduce batch timeout to improve utilization"
    },
    "prefill_phase": {
      "latency_ms": 45.0,
      "percentage": 8.96,
      "status": "healthy"
    },
    "decode_phase": {
      "latency_ms": 380.0,
      "percentage": 75.63,
      "status": "healthy"
    },
    "cuda_kernel": {
      "latency_ms": 405.0,
      "percentage": 80.61,
      "status": "healthy"
    },
    "network_egress": {
      "latency_ms": 1.8,
      "percentage": 0.36,
      "status": "healthy"
    }
  },
  "bottleneck": {
    "phase": "batch_formation",
    "impact_ms": 42.0,
    "root_cause": "Low batch size due to insufficient concurrent requests",
    "remediation": [
      "Increase concurrent request load",
      "Reduce batch formation timeout from 100ms to 50ms",
      "Monitor batch_size metric after change"
    ]
  }
}
```

---

#### Tool 2.2: `detect_memory_leaks`

**Purpose**: Detect CUDA memory leaks with allocation tracking.

**Input Schema**:
```json
{
  "name": "detect_memory_leaks",
  "description": "Detect CUDA memory leaks and identify unfreed allocations",
  "inputSchema": {
    "type": "object",
    "properties": {
      "pid": {
        "type": "integer",
        "description": "Process ID to analyze"
      },
      "time_range": {
        "type": "string",
        "description": "Time window for leak detection",
        "default": "1h"
      },
      "threshold_mb": {
        "type": "number",
        "description": "Leak threshold in MB to trigger alert",
        "default": 100
      }
    },
    "required": ["pid"]
  }
}
```

**Output Example**:
```json
{
  "pid": 12345,
  "leak_detected": true,
  "severity": "high",
  "net_leak_mb": 256,
  "leak_rate_mb_per_hour": 20,
  "analysis": {
    "total_allocations": 12543,
    "total_frees": 12531,
    "unfreed_allocations": 12,
    "imbalance_ratio": 1.015
  },
  "leaked_allocations": [
    {
      "address": "0x7f8a40000000",
      "size_mb": 16,
      "age_minutes": 135,
      "request_id": "0xabcd1234",
      "stack_trace": "cudaMalloc <- vllm_alloc_cache <- prefill_request"
    },
    {
      "address": "0x7f8a50000000",
      "size_mb": 32,
      "age_minutes": 105,
      "request_id": "0xef123456",
      "stack_trace": "cudaMalloc <- vllm_alloc_cache <- decode_step"
    }
  ],
  "correlation": {
    "suspected_root_cause": "Preempted requests not cleaning up KV cache",
    "evidence": {
      "request_completion_rate": 0.94,
      "preempted_rate": 0.02,
      "errored_rate": 0.04
    },
    "confidence": 0.85
  },
  "remediation": [
    "Add cleanup in request preemption handler",
    "Implement periodic KV cache garbage collection",
    "Monitor preempted_requests metric after fix"
  ]
}
```

---

#### Tool 2.3: `analyze_gpu_utilization`

**Purpose**: Analyze GPU utilization and identify idle periods.

**Input Schema**:
```json
{
  "name": "analyze_gpu_utilization",
  "description": "Analyze GPU utilization patterns and identify inefficiencies",
  "inputSchema": {
    "type": "object",
    "properties": {
      "pid": {
        "type": "integer",
        "description": "Process ID to analyze"
      },
      "device_id": {
        "type": "integer",
        "description": "GPU device ID",
        "default": 0
      },
      "time_range": {
        "type": "string",
        "description": "Analysis time window",
        "default": "15m"
      }
    },
    "required": ["pid"]
  }
}
```

**Output Example**:
```json
{
  "pid": 12345,
  "device_id": 0,
  "device_name": "NVIDIA A100-SXM4-80GB",
  "utilization": {
    "average_percent": 82.5,
    "peak_percent": 98.2,
    "idle_time_percent": 17.5,
    "status": "good"
  },
  "kernel_statistics": {
    "total_launches": 73800,
    "avg_kernel_duration_ms": 18.5,
    "kernel_efficiency": 0.875
  },
  "idle_analysis": {
    "total_idle_time_ms": 10500,
    "idle_periods": [
      {
        "start_time": "2026-02-09T14:15:23Z",
        "duration_ms": 125,
        "cause": "Batch formation wait",
        "impact": "high"
      },
      {
        "start_time": "2026-02-09T14:16:45Z",
        "duration_ms": 98,
        "cause": "Scheduler overhead",
        "impact": "medium"
      },
      {
        "start_time": "2026-02-09T14:18:12Z",
        "duration_ms": 87,
        "cause": "KV cache allocation",
        "impact": "medium"
      }
    ]
  },
  "optimization_opportunities": [
    {
      "area": "Batch Size",
      "current": 4.2,
      "recommended": 6.0,
      "expected_improvement_percent": 15,
      "rationale": "Current batch size is 52.5% of max capacity (8)"
    },
    {
      "area": "CUDA Streams",
      "current": 7,
      "recommended": 12,
      "expected_improvement_percent": 8,
      "rationale": "More streams can overlap compute and memory operations"
    }
  ]
}
```

---

### Category 3: Diagnosis Tools

#### Tool 3.1: `diagnose_issue`

**Purpose**: Perform root cause analysis for a specific issue or symptom.

**Input Schema**:
```json
{
  "name": "diagnose_issue",
  "description": "Diagnose the root cause of performance or reliability issues",
  "inputSchema": {
    "type": "object",
    "properties": {
      "pid": {
        "type": "integer",
        "description": "Process ID to diagnose"
      },
      "symptom": {
        "type": "string",
        "description": "Observed symptom",
        "enum": [
          "high_latency",
          "memory_leak",
          "low_throughput",
          "gpu_underutilization",
          "connection_errors",
          "request_failures"
        ]
      },
      "time_range": {
        "type": "string",
        "description": "Time window when issue occurred",
        "default": "15m"
      }
    },
    "required": ["pid", "symptom"]
  }
}
```

**Output Example** (for `symptom: "high_latency"`):
```json
{
  "pid": 12345,
  "symptom": "high_latency",
  "diagnosis": {
    "root_cause": "Batch formation timeout too high causing queuing delays",
    "confidence": 0.92,
    "evidence": [
      {
        "type": "metric",
        "name": "batch_formation_duration_ms",
        "value": 42.0,
        "threshold": 20.0,
        "severity": "high"
      },
      {
        "type": "metric",
        "name": "batch_size",
        "value": 4.2,
        "expected": 8.0,
        "severity": "medium"
      },
      {
        "type": "correlation",
        "description": "Batch formation time increased 3.5x when request rate dropped below 100 req/s",
        "correlation_coefficient": 0.88
      }
    ],
    "contributing_factors": [
      {
        "factor": "Low concurrent request load",
        "impact_percent": 60,
        "explanation": "Insufficient requests to fill batches quickly"
      },
      {
        "factor": "Fixed batch timeout",
        "impact_percent": 40,
        "explanation": "Waiting for full batch instead of adaptive timeout"
      }
    ],
    "timeline": [
      {
        "time": "2026-02-09T14:10:00Z",
        "event": "Request rate dropped to 85 req/s",
        "impact": "Batch formation started taking longer"
      },
      {
        "time": "2026-02-09T14:12:30Z",
        "event": "P99 latency spiked to 502ms",
        "impact": "User-visible latency degradation"
      },
      {
        "time": "2026-02-09T14:15:00Z",
        "event": "Alert triggered: HighP99Latency",
        "impact": "Notification sent"
      }
    ]
  },
  "remediation": {
    "immediate_actions": [
      {
        "action": "Reduce batch formation timeout",
        "command": "curl -X PATCH http://localhost:11111/api/v1/config -d '{\"batch_timeout_ms\": 50}'",
        "expected_improvement": "P99 latency should drop to ~250ms"
      }
    ],
    "long_term_fixes": [
      {
        "action": "Implement adaptive batch timeout",
        "description": "Dynamically adjust timeout based on request rate",
        "effort": "medium",
        "priority": "high"
      },
      {
        "action": "Add request rate-based autoscaling",
        "description": "Scale replicas when request rate < 100 req/s",
        "effort": "high",
        "priority": "medium"
      }
    ]
  }
}
```

---

#### Tool 3.2: `correlate_events`

**Purpose**: Correlate events across CUDA, vLLM, and system layers.

**Input Schema**:
```json
{
  "name": "correlate_events",
  "description": "Correlate events across probe layers to build complete request timeline",
  "inputSchema": {
    "type": "object",
    "properties": {
      "pid": {
        "type": "integer",
        "description": "Process ID"
      },
      "request_id": {
        "type": "string",
        "description": "Request ID (hex format like '0xabcd1234')",
        "pattern": "^0x[0-9a-f]{8,32}$"
      },
      "time_window_ms": {
        "type": "number",
        "description": "Correlation time window in milliseconds",
        "default": 100
      }
    },
    "required": ["pid", "request_id"]
  }
}
```

**Output Example**:
```json
{
  "request_id": "0xabcd1234",
  "pid": 12345,
  "correlation_status": "complete",
  "timeline": [
    {
      "timestamp_ns": 1234567890000000,
      "layer": "common_probe",
      "event_type": "tcp_recv",
      "details": {
        "bytes": 1024,
        "rtt_ms": 0.018,
        "src_ip": "172.31.43.237",
        "src_port": 52341
      }
    },
    {
      "timestamp_ns": 1234567891200000,
      "layer": "vllm_probe",
      "event_type": "request_arrive",
      "details": {
        "prompt_tokens": 50,
        "model": "llama-2-70b"
      }
    },
    {
      "timestamp_ns": 1234567896700000,
      "layer": "vllm_probe",
      "event_type": "batch_formed",
      "details": {
        "batch_size": 4,
        "wait_time_ms": 5.5
      }
    },
    {
      "timestamp_ns": 1234567899200000,
      "layer": "cuda_probe",
      "event_type": "cuda_malloc",
      "details": {
        "size_bytes": 16777216,
        "address": "0x7f8a40000000"
      }
    },
    {
      "timestamp_ns": 1234567901700000,
      "layer": "cuda_probe",
      "event_type": "cuda_memcpy_h2d",
      "details": {
        "size_bytes": 204800,
        "duration_ms": 2.5
      }
    },
    {
      "timestamp_ns": 1234567941700000,
      "layer": "vllm_probe",
      "event_type": "prefill_complete",
      "details": {
        "duration_ms": 45.0,
        "kv_cache_size_mb": 8.5
      }
    },
    {
      "timestamp_ns": 1234568321700000,
      "layer": "vllm_probe",
      "event_type": "decode_complete",
      "details": {
        "duration_ms": 380.0,
        "tokens_generated": 21,
        "tps": 55.26
      }
    },
    {
      "timestamp_ns": 1234568323500000,
      "layer": "common_probe",
      "event_type": "tcp_send",
      "details": {
        "bytes": 2048,
        "latency_ms": 1.8
      }
    }
  ],
  "e2e_latency_ms": 502.3,
  "completeness": {
    "common_probe_events": 2,
    "vllm_probe_events": 4,
    "cuda_probe_events": 2,
    "missing_events": []
  }
}
```

---

### Category 4: Troubleshooting Tools

#### Tool 4.1: `get_troubleshooting_guide`

**Purpose**: Get step-by-step troubleshooting guidance for common issues.

**Input Schema**:
```json
{
  "name": "get_troubleshooting_guide",
  "description": "Get detailed troubleshooting steps for a specific issue type",
  "inputSchema": {
    "type": "object",
    "properties": {
      "issue_type": {
        "type": "string",
        "description": "Type of issue",
        "enum": [
          "high_p99_latency",
          "memory_leak",
          "gpu_underutilization",
          "network_bottleneck",
          "request_failures",
          "tail_latency"
        ]
      },
      "pid": {
        "type": "integer",
        "description": "Process ID (optional, provides contextualized steps)"
      }
    },
    "required": ["issue_type"]
  }
}
```

**Output Example**:
```json
{
  "issue_type": "high_p99_latency",
  "title": "High P99 Latency Troubleshooting Guide",
  "estimated_time_minutes": 15,
  "steps": [
    {
      "step": 1,
      "title": "Verify the issue",
      "commands": [
        "curl -s http://localhost:11111/api/v1/analyze/latency?pid=12345 | jq '.breakdown'"
      ],
      "expected_output": "Latency breakdown showing which phase is the bottleneck",
      "interpretation": "Look for phases consuming >20% of total latency"
    },
    {
      "step": 2,
      "title": "Check batch formation",
      "commands": [
        "curl -s http://localhost:9090/api/v1/query?query=avg(loxilb_agent_vllm_batch_formation_duration_ms{pid=\"12345\"}[5m])"
      ],
      "threshold": 20.0,
      "interpretation": "If >20ms, batch timeout is too high"
    },
    {
      "step": 3,
      "title": "Analyze GPU utilization",
      "commands": [
        "curl -s http://localhost:11111/api/v1/analyze/gpu?pid=12345 | jq '.idle_analysis'"
      ],
      "interpretation": "Identify idle periods causing latency spikes"
    },
    {
      "step": 4,
      "title": "Check network health",
      "commands": [
        "curl -s http://localhost:9090/api/v1/query?query=avg(loxilb_agent_network_rtt_avg_ms{pid=\"12345\"}[5m])"
      ],
      "threshold": 1.0,
      "interpretation": "If >1ms, investigate network issues"
    },
    {
      "step": 5,
      "title": "Apply remediation",
      "actions": [
        {
          "condition": "Batch formation >20ms",
          "action": "Reduce batch timeout",
          "command": "curl -X PATCH http://localhost:11111/api/v1/config -d '{\"batch_timeout_ms\": 50}'"
        },
        {
          "condition": "GPU utilization <70%",
          "action": "Increase batch size",
          "command": "curl -X PATCH http://localhost:11111/api/v1/config -d '{\"max_batch_size\": 12}'"
        }
      ]
    },
    {
      "step": 6,
      "title": "Verify improvement",
      "commands": [
        "watch -n 5 'curl -s http://localhost:9090/api/v1/query?query=histogram_quantile(0.99,rate(loxilb_agent_request_latency_ms_bucket{pid=\"12345\"}[5m]))'"
      ],
      "expected_improvement": "P99 latency should drop by 30-50% within 2 minutes"
    }
  ],
  "additional_resources": [
    "docs/DEBUGGING_WORKFLOW.md",
    "docs/END_TO_END_AI_WORKLOAD_ANALYSIS.md"
  ]
}
```

---

#### Tool 4.2: `recommend_optimizations`

**Purpose**: AI-powered optimization recommendations based on current metrics.

**Input Schema**:
```json
{
  "name": "recommend_optimizations",
  "description": "Get AI-powered optimization recommendations for workload",
  "inputSchema": {
    "type": "object",
    "properties": {
      "pid": {
        "type": "integer",
        "description": "Process ID to optimize"
      },
      "optimization_goals": {
        "type": "array",
        "items": {
          "type": "string",
          "enum": ["latency", "throughput", "cost", "gpu_utilization"]
        },
        "description": "Optimization objectives (can be multiple)",
        "default": ["latency", "throughput"]
      },
      "time_range": {
        "type": "string",
        "description": "Historical data window for analysis",
        "default": "1h"
      }
    },
    "required": ["pid"]
  }
}
```

**Output Example**:
```json
{
  "pid": 12345,
  "optimization_goals": ["latency", "throughput"],
  "current_performance": {
    "p99_latency_ms": 502.3,
    "throughput_rps": 125.3,
    "gpu_utilization_percent": 82.5,
    "cost_per_1k_requests": 0.15
  },
  "recommendations": [
    {
      "rank": 1,
      "category": "Batch Configuration",
      "title": "Implement Adaptive Batch Timeout",
      "description": "Current fixed 100ms timeout causes delays during low traffic",
      "current_config": {
        "batch_timeout_ms": 100,
        "max_batch_size": 8
      },
      "recommended_config": {
        "batch_timeout_ms": "adaptive (20-80ms based on queue depth)",
        "max_batch_size": 8
      },
      "expected_impact": {
        "p99_latency_improvement_percent": 35,
        "throughput_improvement_percent": 12,
        "confidence": 0.89
      },
      "implementation": {
        "effort": "medium",
        "estimated_hours": 4,
        "code_changes_required": [
          "pkg/aimon/vllm/batch_scheduler.go"
        ]
      },
      "rollback_plan": "Revert to fixed timeout if P99 latency increases >10%"
    },
    {
      "rank": 2,
      "category": "GPU Resource Management",
      "title": "Increase CUDA Streams",
      "description": "Additional streams can overlap compute and memory operations",
      "current_config": {
        "cuda_streams": 7
      },
      "recommended_config": {
        "cuda_streams": 12
      },
      "expected_impact": {
        "gpu_utilization_improvement_percent": 8,
        "latency_improvement_percent": 5,
        "confidence": 0.75
      },
      "implementation": {
        "effort": "low",
        "estimated_hours": 1,
        "config_change": "export CUDA_DEVICE_MAX_CONNECTIONS=12"
      }
    },
    {
      "rank": 3,
      "category": "Memory Management",
      "title": "Enable KV Cache Garbage Collection",
      "description": "Periodic cleanup of unused KV cache to prevent memory leaks",
      "rationale": "Detected 256MB net memory growth over 1 hour",
      "recommended_config": {
        "kv_cache_gc_interval_seconds": 300,
        "kv_cache_max_age_seconds": 600
      },
      "expected_impact": {
        "memory_leak_reduction_percent": 90,
        "latency_impact_percent": 1,
        "confidence": 0.92
      },
      "implementation": {
        "effort": "medium",
        "estimated_hours": 6,
        "code_changes_required": [
          "pkg/aimon/vllm/kv_cache_manager.go"
        ]
      }
    }
  ],
  "implementation_priority": [
    "Implement recommendations in ranked order",
    "Monitor for 15 minutes after each change",
    "Rollback if any degradation observed"
  ]
}
```

---

### Category 5: Alert Management Tools

#### Tool 5.1: `get_active_alerts`

**Purpose**: Retrieve currently firing alerts with context.

**Input Schema**:
```json
{
  "name": "get_active_alerts",
  "description": "Get all active alerts for a process or globally",
  "inputSchema": {
    "type": "object",
    "properties": {
      "pid": {
        "type": "integer",
        "description": "Process ID (omit for all alerts)"
      },
      "severity": {
        "type": "string",
        "enum": ["critical", "warning", "info"],
        "description": "Filter by severity"
      }
    }
  }
}
```

**Output Example**:
```json
{
  "alerts": [
    {
      "alert_id": "alert-001",
      "name": "HighP99Latency",
      "severity": "warning",
      "state": "firing",
      "since": "2026-02-09T14:15:00Z",
      "duration_minutes": 15,
      "pid": 12345,
      "labels": {
        "process": "vllm-server",
        "severity": "warning"
      },
      "annotations": {
        "description": "P99 latency is 502.3ms, exceeding threshold of 300ms",
        "summary": "High request latency detected"
      },
      "current_value": 502.3,
      "threshold": 300,
      "context": {
        "likely_cause": "Batch formation delays",
        "affected_requests_percent": 1.5,
        "recommended_action": "Reduce batch timeout or increase concurrent load"
      }
    },
    {
      "alert_id": "alert-002",
      "name": "GPUUnderUtilized",
      "severity": "info",
      "state": "firing",
      "since": "2026-02-09T14:20:00Z",
      "duration_minutes": 10,
      "pid": 12345,
      "labels": {
        "device_id": "0",
        "severity": "info"
      },
      "annotations": {
        "description": "GPU utilization is 82.5%, below optimal threshold of 85%",
        "summary": "GPU not fully utilized"
      },
      "current_value": 82.5,
      "threshold": 85,
      "context": {
        "likely_cause": "Low batch size",
        "optimization_opportunity": "Increase max_batch_size to 12"
      }
    }
  ],
  "summary": {
    "total_alerts": 2,
    "critical": 0,
    "warning": 1,
    "info": 1
  }
}
```

---

#### Tool 5.2: `get_alert_history`

**Purpose**: Query historical alert data for trend analysis.

**Input Schema**:
```json
{
  "name": "get_alert_history",
  "description": "Get alert history for trend and pattern analysis",
  "inputSchema": {
    "type": "object",
    "properties": {
      "pid": {
        "type": "integer",
        "description": "Process ID"
      },
      "alert_name": {
        "type": "string",
        "description": "Specific alert name (omit for all alerts)"
      },
      "time_range": {
        "type": "string",
        "description": "Historical time window",
        "default": "24h"
      }
    },
    "required": ["pid"]
  }
}
```

---

### Category 6: Configuration Tools

#### Tool 6.1: `get_probe_config`

**Purpose**: Retrieve current probe configuration.

**Input Schema**:
```json
{
  "name": "get_probe_config",
  "description": "Get current configuration for probes",
  "inputSchema": {
    "type": "object",
    "properties": {
      "probe_type": {
        "type": "string",
        "enum": ["common", "vllm", "cuda", "all"],
        "description": "Probe type to query",
        "default": "all"
      },
      "pid": {
        "type": "integer",
        "description": "Process ID"
      }
    },
    "required": ["pid"]
  }
}
```

**Output Example**:
```json
{
  "pid": 12345,
  "configurations": {
    "common_probe": {
      "enabled": true,
      "ring_buffer_size": 32768,
      "polling_interval_ms": 100,
      "monitored_functions": [
        "tcp_sendmsg",
        "tcp_recvmsg",
        "finish_task_switch"
      ]
    },
    "vllm_probe": {
      "enabled": true,
      "library_path": "/opt/vllm/lib/libvllm_markers.so",
      "batch_timeout_ms": 100,
      "max_batch_size": 8,
      "kv_cache_gc_enabled": false
    },
    "cuda_probe": {
      "enabled": true,
      "device_id": 0,
      "monitored_apis": [
        "cudaMalloc",
        "cudaFree",
        "cudaMemcpy",
        "cudaLaunchKernel"
      ],
      "stream_tracking": true
    }
  }
}
```

---

#### Tool 6.2: `update_probe_config`

**Purpose**: Update probe configuration dynamically.

**Input Schema**:
```json
{
  "name": "update_probe_config",
  "description": "Update probe configuration at runtime",
  "inputSchema": {
    "type": "object",
    "properties": {
      "pid": {
        "type": "integer",
        "description": "Process ID"
      },
      "probe_type": {
        "type": "string",
        "enum": ["common", "vllm", "cuda"],
        "description": "Probe type to configure"
      },
      "config_updates": {
        "type": "object",
        "description": "Configuration key-value pairs to update"
      },
      "validate_before_apply": {
        "type": "boolean",
        "description": "Validate configuration before applying",
        "default": true
      }
    },
    "required": ["pid", "probe_type", "config_updates"]
  }
}
```

---

### Category 7: Health Check Tools

#### Tool 7.1: `health_check`

**Purpose**: Comprehensive health check across all monitoring layers.

**Input Schema**:
```json
{
  "name": "health_check",
  "description": "Perform comprehensive health check of AI workload and monitoring system",
  "inputSchema": {
    "type": "object",
    "properties": {
      "pid": {
        "type": "integer",
        "description": "Process ID to check"
      },
      "checks": {
        "type": "array",
        "items": {
          "type": "string",
          "enum": [
            "probes",
            "metrics",
            "performance",
            "resources",
            "alerts",
            "all"
          ]
        },
        "default": ["all"]
      }
    },
    "required": ["pid"]
  }
}
```

**Output Example**:
```json
{
  "pid": 12345,
  "process_name": "vllm-server",
  "overall_health": "warning",
  "health_score": 78,
  "checks": {
    "probes": {
      "status": "healthy",
      "score": 100,
      "details": {
        "common_probe": "operational",
        "vllm_probe": "operational",
        "cuda_probe": "operational",
        "event_drop_rate": 0.0
      }
    },
    "metrics": {
      "status": "healthy",
      "score": 95,
      "details": {
        "prometheus_scrapes": "successful",
        "last_scrape_age_seconds": 12,
        "metric_completeness_percent": 98.5
      }
    },
    "performance": {
      "status": "warning",
      "score": 70,
      "details": {
        "p50_latency_ms": 48.2,
        "p99_latency_ms": 502.3,
        "p99_exceeds_slo": true,
        "slo_target_ms": 300,
        "throughput_rps": 125.3
      }
    },
    "resources": {
      "status": "healthy",
      "score": 85,
      "details": {
        "gpu_utilization_percent": 82.5,
        "memory_usage_percent": 75.8,
        "memory_leak_detected": false
      }
    },
    "alerts": {
      "status": "warning",
      "score": 60,
      "details": {
        "active_alerts": 2,
        "critical_alerts": 0,
        "warning_alerts": 1,
        "info_alerts": 1
      }
    }
  },
  "recommendations": [
    "Address HighP99Latency alert by reducing batch timeout",
    "Monitor GPU utilization after configuration changes"
  ]
}
```

---

### Category 8: Export & Reporting Tools

#### Tool 8.1: `generate_performance_report`

**Purpose**: Generate comprehensive performance report for a time period.

**Input Schema**:
```json
{
  "name": "generate_performance_report",
  "description": "Generate detailed performance report with visualizations",
  "inputSchema": {
    "type": "object",
    "properties": {
      "pid": {
        "type": "integer",
        "description": "Process ID"
      },
      "start_time": {
        "type": "string",
        "description": "Report start time (ISO 8601 or relative)"
      },
      "end_time": {
        "type": "string",
        "description": "Report end time",
        "default": "now"
      },
      "format": {
        "type": "string",
        "enum": ["json", "markdown", "html", "pdf"],
        "default": "markdown"
      },
      "sections": {
        "type": "array",
        "items": {
          "type": "string",
          "enum": [
            "executive_summary",
            "latency_analysis",
            "gpu_utilization",
            "memory_analysis",
            "network_health",
            "incidents",
            "recommendations"
          ]
        },
        "default": ["executive_summary", "latency_analysis", "gpu_utilization"]
      }
    },
    "required": ["pid", "start_time"]
  }
}
```

**Output Example** (markdown format):
```markdown
# Performance Report: vllm-server (PID 12345)
**Report Period**: 2026-02-09 13:00:00 - 2026-02-09 15:00:00 (2 hours)

## Executive Summary
- **Overall Health**: Warning (Score: 78/100)
- **Total Requests**: 902,160
- **Avg Throughput**: 125.3 req/s
- **P99 Latency**: 502.3ms (SLO: 300ms) ⚠️
- **GPU Utilization**: 82.5% (Target: >85%) ⚠️
- **Active Incidents**: 1 (HighP99Latency)

## Latency Analysis
### Percentile Distribution
- P50: 48.2ms
- P95: 125.5ms
- P99: 502.3ms ⚠️ (68% above SLO)

### Latency Breakdown
- Network: 3.0ms (0.6%)
- Framework: 387.0ms (77.0%)
  - Queue Wait: 5.5ms
  - Batch Formation: 42.0ms ⚠️
  - Prefill: 45.0ms
  - Decode: 380.0ms
- CUDA: 407.5ms (81.1%)
- Total E2E: 502.3ms

### Bottleneck Analysis
**Primary Bottleneck**: Batch Formation (42.0ms, 8.4% of latency)
- Root Cause: Fixed timeout waiting for full batch
- Impact: Affects 1.5% of requests
- Recommendation: Implement adaptive batch timeout

## GPU Utilization
- Average: 82.5%
- Peak: 98.2%
- Idle Time: 17.5%
- Kernel Launches: 73,800/hour
- Avg Kernel Duration: 18.5ms

### Idle Period Analysis
Top 3 causes of GPU idle time:
1. Batch formation wait: 125ms average
2. Scheduler overhead: 98ms average
3. KV cache allocation: 87ms average

## Recommendations
1. **High Priority**: Reduce batch timeout from 100ms to 50ms
   - Expected improvement: 35% reduction in P99 latency
   - Implementation effort: Low (config change)

2. **Medium Priority**: Increase CUDA streams from 7 to 12
   - Expected improvement: 8% increase in GPU utilization
   - Implementation effort: Low (environment variable)

3. **Medium Priority**: Enable KV cache garbage collection
   - Expected improvement: Prevent memory leaks
   - Implementation effort: Medium (code change)
```

---

## MCP Server Implementation

### Server Architecture

**File Structure**:
```
pkg/mcp/
├── server.go                 # Main MCP server (JSON-RPC handler)
├── registry.go               # Tool registry and schema management
├── context/
│   ├── builder.go           # Context aggregation from multiple sources
│   └── correlator.go        # Event correlation engine
├── tools/
│   ├── metrics.go           # Category 1: Metrics tools
│   ├── analysis.go          # Category 2: Analysis tools
│   ├── diagnosis.go         # Category 3: Diagnosis tools
│   ├── troubleshooting.go   # Category 4: Troubleshooting tools
│   ├── alerts.go            # Category 5: Alert management
│   ├── config.go            # Category 6: Configuration tools
│   ├── health.go            # Category 7: Health checks
│   └── reporting.go         # Category 8: Export & reporting
├── intelligence/
│   ├── anomaly_detector.go  # ML-based anomaly detection
│   ├── recommender.go       # Optimization recommendation engine
│   └── nlp_query.go         # Natural language query parser
└── clients/
    ├── prometheus.go        # Prometheus API client
    ├── agent_api.go         # loxilb-agent REST API client
    └── alertmanager.go      # Alertmanager API client
```

### Core Server Implementation

**File**: `pkg/mcp/server.go`

```go
package mcp

import (
    "context"
    "encoding/json"
    "net/http"
    "github.com/netlox-dev/loxilb-agent/pkg/mcp/tools"
)

type MCPServer struct {
    registry         *ToolRegistry
    prometheusClient *PrometheusClient
    agentAPIClient   *AgentAPIClient
    alertManager     *AlertManagerClient
    contextBuilder   *ContextBuilder
    correlator       *EventCorrelator
}

func NewMCPServer(config *Config) (*MCPServer, error) {
    return &MCPServer{
        registry:         NewToolRegistry(),
        prometheusClient: NewPrometheusClient(config.PrometheusURL),
        agentAPIClient:   NewAgentAPIClient(config.AgentAPIURL),
        alertManager:     NewAlertManagerClient(config.AlertManagerURL),
        contextBuilder:   NewContextBuilder(),
        correlator:       NewEventCorrelator(),
    }, nil
}

// HandleJSONRPC handles incoming MCP JSON-RPC requests
func (s *MCPServer) HandleJSONRPC(w http.ResponseWriter, r *http.Request) {
    var request JSONRPCRequest
    if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
        writeError(w, -32700, "Parse error", nil)
        return
    }

    // Route to appropriate tool handler
    result, err := s.executeTool(r.Context(), request.Method, request.Params)
    if err != nil {
        writeError(w, -32603, err.Error(), request.ID)
        return
    }

    response := JSONRPCResponse{
        JSONRPC: "2.0",
        ID:      request.ID,
        Result:  result,
    }
    json.NewEncoder(w).Encode(response)
}

func (s *MCPServer) executeTool(ctx context.Context, method string, params json.RawMessage) (interface{}, error) {
    switch method {
    case "tools/list":
        return s.registry.ListTools(), nil
    case "tools/call":
        var callReq ToolCallRequest
        if err := json.Unmarshal(params, &callReq); err != nil {
            return nil, err
        }
        return s.callTool(ctx, callReq)
    default:
        return nil, fmt.Errorf("unknown method: %s", method)
    }
}

func (s *MCPServer) callTool(ctx context.Context, req ToolCallRequest) (interface{}, error) {
    handler := s.registry.GetHandler(req.Name)
    if handler == nil {
        return nil, fmt.Errorf("unknown tool: %s", req.Name)
    }
    return handler(ctx, req.Arguments)
}
```

---

### Tool Registry

**File**: `pkg/mcp/registry.go`

```go
package mcp

type ToolRegistry struct {
    tools    map[string]*ToolDefinition
    handlers map[string]ToolHandler
}

type ToolDefinition struct {
    Name        string                 `json:"name"`
    Description string                 `json:"description"`
    InputSchema map[string]interface{} `json:"inputSchema"`
}

type ToolHandler func(ctx context.Context, args json.RawMessage) (interface{}, error)

func NewToolRegistry() *ToolRegistry {
    r := &ToolRegistry{
        tools:    make(map[string]*ToolDefinition),
        handlers: make(map[string]ToolHandler),
    }
    r.registerAllTools()
    return r
}

func (r *ToolRegistry) registerAllTools() {
    // Category 1: Metrics
    r.Register("get_current_metrics", GetCurrentMetricsDefinition(), handleGetCurrentMetrics)
    r.Register("query_timeseries", QueryTimeseriesDefinition(), handleQueryTimeseries)

    // Category 2: Analysis
    r.Register("analyze_latency_breakdown", AnalyzeLatencyBreakdownDefinition(), handleAnalyzeLatencyBreakdown)
    r.Register("detect_memory_leaks", DetectMemoryLeaksDefinition(), handleDetectMemoryLeaks)
    r.Register("analyze_gpu_utilization", AnalyzeGPUUtilizationDefinition(), handleAnalyzeGPUUtilization)

    // Category 3: Diagnosis
    r.Register("diagnose_issue", DiagnoseIssueDefinition(), handleDiagnoseIssue)
    r.Register("correlate_events", CorrelateEventsDefinition(), handleCorrelateEvents)

    // Category 4: Troubleshooting
    r.Register("get_troubleshooting_guide", GetTroubleshootingGuideDefinition(), handleGetTroubleshootingGuide)
    r.Register("recommend_optimizations", RecommendOptimizationsDefinition(), handleRecommendOptimizations)

    // Category 5: Alerts
    r.Register("get_active_alerts", GetActiveAlertsDefinition(), handleGetActiveAlerts)
    r.Register("get_alert_history", GetAlertHistoryDefinition(), handleGetAlertHistory)

    // Category 6: Configuration
    r.Register("get_probe_config", GetProbeConfigDefinition(), handleGetProbeConfig)
    r.Register("update_probe_config", UpdateProbeConfigDefinition(), handleUpdateProbeConfig)

    // Category 7: Health
    r.Register("health_check", HealthCheckDefinition(), handleHealthCheck)

    // Category 8: Reporting
    r.Register("generate_performance_report", GeneratePerformanceReportDefinition(), handleGeneratePerformanceReport)
    
    // Category 9: Agent Management (NEW)
    r.Register("list_agents", ListAgentsDefinition(), handleListAgents)
    r.Register("get_agent_status", GetAgentStatusDefinition(), handleGetAgentStatus)
    r.Register("compare_agents", CompareAgentsDefinition(), handleCompareAgents)
}
```

---

## Deployment

### Configuration File

**File**: `config/mcp-server.yaml`

```yaml
mcp_server:
  enabled: true
  bind_address: "0.0.0.0:8888"
  protocol: "http"  # or "stdio" for local MCP clients
  
  # Backend connections (centralized)
  prometheus_url: "http://localhost:9090"
  alertmanager_url: "http://localhost:9093"
  
  # Agent discovery configuration
  agent_discovery:
    # Primary method: "prometheus" or "static"
    method: "prometheus"
    
    # Prometheus service discovery (recommended)
    prometheus_sd:
      enabled: true
      prometheus_url: "http://localhost:9090"
      refresh_interval: "30s"
      job_name: "loxilb-agent"  # Filter Prometheus targets by job
      
    # Static configuration (fallback or standalone)
    static_configs:
      - targets:
          - node: "node-gpu-1"
            address: "http://172.31.43.237:11111"
            labels:
              datacenter: "us-west-2a"
              gpu_type: "a100"
              role: "inference"
          
          - node: "node-gpu-2"
            address: "http://172.31.43.238:11111"
            labels:
              datacenter: "us-west-2a"
              gpu_type: "a100"
              role: "inference"
          
          - node: "node-gpu-3"
            address: "http://172.31.43.239:11111"
            labels:
              datacenter: "us-west-2b"
              gpu_type: "h100"
              role: "training"
    
    # Agent health monitoring
    health_check:
      enabled: true
      interval: "15s"
      timeout: "5s"
      unhealthy_threshold: 3
      endpoint: "/health"
  
  # Intelligence features
  intelligence:
    anomaly_detection: true
    ml_model_path: "/opt/loxilb-agent/models/anomaly_detector.pt"
    recommendation_engine: true
    nlp_query_parser: true
    cross_node_comparison: true  # Compare metrics across nodes
  
  # Security
  authentication:
    enabled: true
    api_key_header: "X-MCP-API-Key"
    allowed_origins:
      - "http://localhost:3000"  # Grafana
      - "https://claude.ai"
  
  # Rate limiting
  rate_limit:
    requests_per_minute: 60
    burst: 10
  
  # Caching (for agent registry)
  cache:
    agent_registry_ttl: "5m"
    metrics_cache_ttl: "30s"
```

---

### Usage Examples

#### Example 1: Claude Desktop Integration

**File**: `~/.config/claude-desktop/config.json`

```json
{
  "mcpServers": {
    "loxilb-agent": {
      "command": "http",
      "args": {
        "url": "http://gpu.loxilb.io:8888/mcp",
        "headers": {
          "X-MCP-API-Key": "your-api-key-here"
        }
      }
    }
  }
}
```

**User Interaction** (Single Node):
```
User: Why is P99 latency high for node-gpu-2?

Claude: I'll analyze the latency for node-gpu-2.
[calls: get_current_metrics with node="node-gpu-2"]
[calls: analyze_latency_breakdown with node="node-gpu-2"]

The high P99 latency (245.2ms) on node-gpu-2 is primarily caused by 
batch formation delays (38ms, 15.5% of total latency). The system is 
waiting for the batch timeout because there aren't enough concurrent 
requests to fill batches quickly.

Root cause: Low request rate (85 req/s) combined with fixed batch timeout.

Recommendation: Reduce batch timeout from 100ms to 50ms.
[calls: recommend_optimizations with node="node-gpu-2", goals=["latency"]]

Would you like me to apply this configuration change?
```

**User Interaction** (Multi-Node Comparison):
```
User: Which GPU node has the best performance?

Claude: Let me compare all nodes in your cluster.
[calls: list_agents]
[calls: compare_agents with nodes=["*"], metrics=["latency", "throughput", "gpu_utilization"]]

Performance comparison across 3 nodes:

🥇 Best Overall: node-gpu-1
   - P99 Latency: 198.5ms (best)
   - GPU Utilization: 82.5% (best)
   - Throughput: 125.3 req/s

🥈 Second: node-gpu-3 (OFFLINE)
   - Status: Unhealthy - connection timeout
   - Last seen: 5 minutes ago

🥉 Needs Attention: node-gpu-2
   - P99 Latency: 245.2ms (23% higher than average)
   - GPU Utilization: 78.2%
   - Throughput: 132.1 req/s

Recommendations:
1. Investigate node-gpu-3 connectivity issues
2. Optimize batch configuration on node-gpu-2 to match node-gpu-1 performance

Would you like me to generate a detailed performance report?
```

**User Interaction** (Cross-Node Diagnosis):
```
User: Are there any memory leaks across all inference nodes?

Claude: I'll check for memory leaks on all inference nodes.
[calls: get_current_metrics with label_selector="role=inference", metrics=["memory"]]
[calls: detect_memory_leaks with label_selector="role=inference", time_range="1h"]

Memory leak analysis for 2 inference nodes:

✅ node-gpu-1: No leaks detected
   - Net memory: 0.4 GB (normal)
   - Allocation/Free ratio: 1.001 (healthy)

🔴 node-gpu-2: LEAK DETECTED
   - Net memory: 1.2 GB (exceeds 1GB threshold)
   - Growth rate: +35 MB/hour
   - Unfreed allocations: 18 allocations
   - Root cause: Preempted requests (3.5%) not cleaning up KV cache
   
Recommendation: Enable KV cache garbage collection on node-gpu-2:
```bash
curl -X PATCH http://172.31.43.238:11111/api/v1/config \
  -d '{"kv_cache_gc_enabled": true, "gc_interval_seconds": 300}'
```

Should I apply this fix to node-gpu-2?
```

---

#### Example 2: Python MCP Client

```python
import anthropic
from mcp import ClientSession, StdioServerParameters
from mcp.client.stdio import stdio_client

# Connect to MCP server
server_params = StdioServerParameters(
    command="http",
    args=["http://gpu.loxilb.io:8888/mcp"]
)

async with stdio_client(server_params) as (read, write):
    async with ClientSession(read, write) as session:
        # Initialize
        await session.initialize()
        
        # List available tools
        tools = await session.list_tools()
        print(f"Available tools: {len(tools.tools)}")
        
        # Call tool
        result = await session.call_tool(
            "get_current_metrics",
            arguments={"pid": 12345, "metrics": ["latency", "gpu_util"]}
        )
        print(result.content)
        
        # Use with Claude
        client = anthropic.Anthropic()
        response = client.messages.create(
            model="claude-3-5-sonnet-20241022",
            max_tokens=1024,
            tools=tools.tools,
            messages=[{
                "role": "user",
                "content": "Analyze GPU utilization for PID 12345 and suggest optimizations"
            }]
        )
```

---

## Intelligent Features

### Anomaly Detection

The MCP server includes ML-based anomaly detection:

```go
// pkg/mcp/intelligence/anomaly_detector.go
type AnomalyDetector struct {
    model *torch.Module
}

func (d *AnomalyDetector) DetectAnomalies(metrics *MetricsTimeseries) []*Anomaly {
    // Use LSTM model to detect anomalous patterns
    features := d.extractFeatures(metrics)
    predictions := d.model.Forward(features)
    
    anomalies := []Anomaly{}
    for i, score := range predictions {
        if score > d.threshold {
            anomalies = append(anomalies, &Anomaly{
                Timestamp:  metrics.Timestamps[i],
                Score:      score,
                Metric:     metrics.Name,
                Deviation:  calculateDeviation(metrics.Values[i], metrics),
            })
        }
    }
    return anomalies
}
```

---

## Testing

### MCP Tool Testing

**File**: `pkg/mcp/tools/metrics_test.go`

```go
func TestGetCurrentMetrics(t *testing.T) {
    // Mock Prometheus client
    mockProm := &MockPrometheusClient{
        Responses: map[string]interface{}{
            "histogram_quantile": 502.3,
        },
    }
    
    server := &MCPServer{
        prometheusClient: mockProm,
    }
    
    result, err := server.GetCurrentMetrics(context.Background(), GetCurrentMetricsRequest{
        PID:       12345,
        Metrics:   []string{"latency"},
        TimeRange: "5m",
    })
    
    assert.NoError(t, err)
    assert.Equal(t, 502.3, result.Metrics.Latency.P99)
}
```

---

## References

- [Model Context Protocol Specification](https://modelcontextprotocol.io)
- [END_TO_END_AI_WORKLOAD_ANALYSIS.md](./END_TO_END_AI_WORKLOAD_ANALYSIS.md) - Architecture reference
- [GRAFANA_DASHBOARD_DESIGN.md](./GRAFANA_DASHBOARD_DESIGN.md) - Dashboard integration
- [Anthropic MCP SDK](https://github.com/anthropics/anthropic-sdk-python)

---

**End of Document**

---

### Category 9: Agent Management Tools (NEW)

#### Tool 9.1: `list_agents`

**Purpose**: List all discovered loxilb-agents and their status.

**Input Schema**:
```json
{
  "name": "list_agents",
  "description": "List all discovered loxilb-agents across the infrastructure",
  "inputSchema": {
    "type": "object",
    "properties": {
      "health_status": {
        "type": "string",
        "enum": ["all", "healthy", "unhealthy"],
        "description": "Filter agents by health status",
        "default": "all"
      },
      "label_selector": {
        "type": "string",
        "description": "Filter by labels (e.g., 'role=inference')"
      }
    }
  }
}
```

**Output Example**:
```json
{
  "total_agents": 3,
  "healthy": 2,
  "unhealthy": 1,
  "agents": [
    {
      "node": "node-gpu-1",
      "address": "http://172.31.43.237:11111",
      "health": "healthy",
      "last_seen": "2026-02-09T14:30:00Z",
      "pid": 12345,
      "process_name": "vllm-server",
      "labels": {
        "datacenter": "us-west-2a",
        "gpu_type": "a100",
        "role": "inference"
      },
      "metrics_summary": {
        "p99_latency_ms": 198.5,
        "gpu_utilization_percent": 82.5,
        "requests_per_sec": 125.3
      }
    },
    {
      "node": "node-gpu-2",
      "address": "http://172.31.43.238:11111",
      "health": "healthy",
      "last_seen": "2026-02-09T14:30:00Z",
      "pid": 12346,
      "process_name": "vllm-server",
      "labels": {
        "datacenter": "us-west-2a",
        "gpu_type": "a100",
        "role": "inference"
      },
      "metrics_summary": {
        "p99_latency_ms": 245.2,
        "gpu_utilization_percent": 78.2,
        "requests_per_sec": 132.1
      }
    },
    {
      "node": "node-gpu-3",
      "address": "http://172.31.43.239:11111",
      "health": "unhealthy",
      "last_seen": "2026-02-09T14:25:00Z",
      "error": "Connection timeout after 5s",
      "labels": {
        "datacenter": "us-west-2b",
        "gpu_type": "h100",
        "role": "training"
      }
    }
  ]
}
```

#### Tool 9.2: `compare_agents`

**Purpose**: Compare performance metrics across multiple agents.

**Input Schema**:
```json
{
  "name": "compare_agents",
  "description": "Compare performance metrics across agents to identify outliers",
  "inputSchema": {
    "type": "object",
    "properties": {
      "nodes": {
        "type": "array",
        "items": {"type": "string"},
        "description": "Node names to compare (omit for all nodes)"
      },
      "metrics": {
        "type": "array",
        "items": {"type": "string"},
        "description": "Metrics to compare",
        "default": ["latency", "gpu_utilization", "throughput"]
      },
      "time_range": {
        "type": "string",
        "default": "15m"
      }
    }
  }
}
```

**Output Example**:
```json
{
  "comparison": {
    "nodes_compared": 3,
    "time_range": "15m",
    "timestamp": "2026-02-09T14:30:00Z"
  },
  "rankings": {
    "best_latency": "node-gpu-1",
    "best_throughput": "node-gpu-2",
    "best_gpu_utilization": "node-gpu-1"
  },
  "detailed_comparison": [
    {
      "metric": "p99_latency_ms",
      "best": {"node": "node-gpu-1", "value": 198.5},
      "worst": {"node": "node-gpu-2", "value": 245.2},
      "variance": 46.7,
      "coefficient_of_variation": 0.18,
      "outliers": ["node-gpu-2"]
    },
    {
      "metric": "gpu_utilization_percent",
      "best": {"node": "node-gpu-1", "value": 82.5},
      "worst": {"node": "node-gpu-2", "value": 78.2},
      "variance": 4.3,
      "coefficient_of_variation": 0.05,
      "outliers": []
    }
  ],
  "recommendations": [
    {
      "node": "node-gpu-2",
      "issue": "23% higher P99 latency than cluster average",
      "recommendation": "Investigate batch formation settings or network latency"
    }
  ]
}
```

---
