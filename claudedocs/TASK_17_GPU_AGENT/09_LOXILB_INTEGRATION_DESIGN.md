# LoxiLB Integration Design for GPU Health-Aware Load Balancing

## Overview

This document details how the GPU monitoring agent integrates with loxilb's load balancing subsystem to enable intelligent routing based on **endpoint-level GPU health status**. The integration enables loxilb to make real-time routing decisions considering GPU capacity, health, and active issues.

## Critical Architectural Principle: Endpoint-Level Monitoring

**LoxiLB routes to pod IPs (endpoints), not node IPs.** Therefore, the GPU agent must provide **per-endpoint** GPU health, not per-node metrics.

### Why Endpoint-Level Matters:
- A GPU node with 8 GPUs may run 8 different vLLM pods
- Kubernetes pins **specific GPUs to specific pods** (e.g., Pod A → GPU 0, Pod B → GPU 1)
- LoxiLB needs to know: "Is endpoint 10.244.1.5 healthy?" not "Is the node healthy?"
- Each endpoint/pod has different GPU assignments and health status

### Implementation Strategy:
**Hybrid DaemonSet + Kubelet Pod Resources API**
- One GPU agent per node (DaemonSet)
- Agent queries Kubelet Pod Resources API for pod→GPU mappings
- Agent maintains mapping: endpoint IP → pod → GPU devices → health
- LoxiLB queries agent for specific endpoint health

```
LoxiLB Query:  GET /gpu/endpoint/10.244.1.5/health
Agent Response: {
  "endpoint_ip": "10.244.1.5",
  "pod_name": "vllm-worker-0",
  "gpu_devices": [0],
  "health_score": 0.92,
  "gpu_memory_free_gb": 72.5,
  "quarantined": false
}
```

## Integration Architecture

### High-Level Flow

```mermaid
graph TB
    subgraph "K8s Cluster"
        subgraph "GPU Node 1"
            GA1[GPU Agent DaemonSet]
            P1[vLLM Pod]
            GPU1[GPU 0]
        end
        
        subgraph "GPU Node 2"
            GA2[GPU Agent DaemonSet]
            P2[vLLM Pod]
            GPU2[GPU 1]
        end
        
        subgraph "LoxiLB"
            LB[Load Balancer]
            EM[Endpoint Manager]
            HM[Health Monitor]
        end
    end
    
    Client --> LB
    LB --> EM
    EM --> HM
    
    HM <--> GA1
    HM <--> GA2
    
    GA1 --> GPU1
    GA2 --> GPU2
    
    LB --> P1
    LB --> P2
```

## Integration Points with LoxiLB

### 1. Endpoint Health Extension

Extend loxilb's existing endpoint structure with GPU health metadata:

```go
// pkg/loxinet/rules.go - Extension to endPointObj
type endPointObj struct {
    // Existing fields
    xIP       net.IP
    rIP       net.IP
    xPort     uint16
    rPort     uint16
    weight    uint8
    inActTry  int
    inActive  bool
    chkVal    bool
    sT        time.Time
    
    // NEW: GPU health fields
    gpuHealth *GPUEndpointHealth
}

//NEW: GPU health metadata (per endpoint/pod)
type GPUEndpointHealth struct {
    // Identity
    EndpointIP       string     // Pod IP (e.g., "10.244.1.5")
    PodName          string     // Pod name (e.g., "vllm-worker-0")
    PodNamespace     string     // Pod namespace
    PodUID           string     // Pod UID
    GPUDevices       []int      // Assigned GPU device IDs [0, 1, ...]
    
    // Health metrics (aggregated from assigned GPUs)
    LastUpdate       time.Time
    HealthScore      float32    // 0.0 to 1.0
    GPUMemoryFreeGB  float32    // Sum of free memory from all assigned GPUs
    GPUMemoryUsedGB  float32    // Sum of used memory
    GPUMemoryTotalGB float32    // Sum of total memory
    GPUUtilization   uint32     // Average utilization across GPUs (0-100%)
    ActiveRequests   int32      // Active requests on this pod
    
    // Error conditions
    ECCErrors        uint64     // Sum of ECC errors from all GPUs
    ThermalThrottle  uint32     // Max throttle percentage across GPUs
    Quarantined      bool
    QuarantineReason string
}
```

### 2. Health Check Integration

Integrate GPU health into loxilb's existing health check system:

```go
// pkg/loxinet/healthcheck.go - GPU health checker
type GPUHealthChecker struct {
    client  *GPUAgentClient
    cache   map[string]*GPUEndpointHealth
    mutex   sync.RWMutex
}

func (g *GPUHealthChecker) CheckEndpointHealth(ep *endPointObj) error {
    // Query GPU agent on the node
    nodeIP := extractNodeIP(ep.xIP)
    gpuHealth, err := g.client.GetEndpointHealth(nodeIP, ep.xIP)
    if err != nil {
        return err
    }
    
    // Update endpoint with GPU health
    ep.gpuHealth = gpuHealth
    
    // Apply routing policy based on health
    g.applyHealthPolicy(ep, gpuHealth)
    
    return nil
}

func (g *GPUHealthChecker) applyHealthPolicy(
    ep *endPointObj, 
    health *GPUEndpointHealth,
) {
    // Critical failures - immediate quarantine
    if health.ECCErrors > 0 || health.Quarantined {
        ep.inActive = true
        ep.weight = 0
        tk.LogIt(tk.LogError, "[GPU] Endpoint %s quarantined: %s\n", 
                 ep.xIP, health.QuarantineReason)
        return
    }
    
    // Adjust weight based on health score
    // Original weight * health score
    newWeight := uint8(float32(ep.weight) * health.HealthScore)
    
    // Thermal throttling adjustment
    if health.ThermalThrottle > 0 {
        throttleFactor := (100 - health.ThermalThrottle) / 100.0
        newWeight = uint8(float32(newWeight) * throttleFactor)
    }
    
    // Memory pressure adjustment
    if health.GPUMemoryFreeGB < 5.0 { // Less than 5GB free
        newWeight = newWeight / 2
    }
    
    ep.weight = newWeight
    if newWeight == 0 {
        ep.inActive = true
    }
}
```

### 3. GPU Agent Client

Create a client library for loxilb to communicate with GPU agents:

```go
// pkg/loxinet/gpu_agent_client.go
package loxinet

import (
    "context"
    "fmt"
    "sync"
    "time"
    
    "google.golang.org/grpc"
    pb "github.com/loxilb-io/loxilb/api/gpu"
)

type GPUAgentClient struct {
    connections map[string]*grpc.ClientConn
    clients     map[string]pb.GPUHealthServiceClient
    mutex       sync.RWMutex
}

func NewGPUAgentClient() *GPUAgentClient {
    return &GPUAgentClient{
        connections: make(map[string]*grpc.ClientConn),
        clients:     make(map[string]pb.GPUHealthServiceClient),
    }
}

// GetEndpointHealth queries the GPU agent for endpoint health
func (c *GPUAgentClient) GetEndpointHealth(
    nodeIP string, 
    endpointIP string,
) (*GPUEndpointHealth, error) {
    client, err := c.getOrCreateClient(nodeIP)
    if err != nil {
        return nil, err
    }
    
    ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
    defer cancel()
    
    resp, err := client.GetEndpointHealth(ctx, &pb.EndpointRequest{
        EndpointIp: endpointIP,
    })
    if err != nil {
        return nil, err
    }
    
    return &GPUEndpointHealth{
        LastUpdate:      time.Now(),
        HealthScore:     resp.HealthScore,
        GPUMemoryFreeGB: resp.AvailableMemoryGb,
        GPUUtilization:  resp.GpuUtilization,
        ActiveRequests:  resp.ActiveRequests,
        ECCErrors:       resp.EccErrors,
        ThermalThrottle: resp.ThermalThrottle,
        Quarantined:     resp.Quarantined,
        QuarantineReason: resp.QuarantineReason,
    }, nil
}

// StreamHealthUpdates subscribes to real-time health updates
func (c *GPUAgentClient) StreamHealthUpdates(
    nodeIP string,
    callback func(*GPUEndpointHealth),
) error {
    client, err := c.getOrCreateClient(nodeIP)
    if err != nil {
        return err
    }
    
    stream, err := client.StreamHealthUpdates(
        context.Background(), 
        &pb.Empty{},
    )
    if err != nil {
        return err
    }
    
    go func() {
        for {
            update, err := stream.Recv()
            if err != nil {
                tk.LogIt(tk.LogError, "[GPU] Stream error from %s: %v\n", 
                         nodeIP, err)
                return
            }
            
            health := convertToEndpointHealth(update)
            callback(health)
        }
    }()
    
    return nil
}
```

### 4. Load Balancer Selection Algorithm

Modify loxilb's endpoint selection to consider GPU health:

```go
// pkg/loxinet/lb_selection.go - GPU-aware selection
func (r *ruleEnt) selectEndPointGPUAware(sip, dip net.IP) *endPointObj {
    var bestEP *endPointObj
    var bestScore float32 = -1
    
    for _, ep := range r.act.action.endPoints {
        if ep.inActive {
            continue
        }
        
        // Calculate composite score
        score := r.calculateEndpointScore(ep)
        
        if score > bestScore {
            bestScore = score
            bestEP = ep
        }
    }
    
    // Fallback to round-robin if no GPU health data
    if bestEP == nil {
        return r.selectEndPointRoundRobin(sip, dip)
    }
    
    return bestEP
}

func (r *ruleEnt) calculateEndpointScore(ep *endPointObj) float32 {
    // Base score from weight
    score := float32(ep.weight) / 100.0
    
    // No GPU health data - use base score
    if ep.gpuHealth == nil {
        return score * 0.5 // Penalize unknown health
    }
    
    health := ep.gpuHealth
    
    // GPU health factor (40% weight)
    score *= (health.HealthScore * 0.4)
    
    // Available memory factor (30% weight)
    memScore := health.GPUMemoryFreeGB / 80.0 // Assume 80GB GPUs
    if memScore > 1.0 {
        memScore = 1.0
    }
    score *= (memScore * 0.3)
    
    // Utilization factor (20% weight) - prefer less busy
    utilScore := (100 - health.GPUUtilization) / 100.0
    score *= (utilScore * 0.2)
    
    // Active requests factor (10% weight)
    reqScore := 1.0 - (float32(health.ActiveRequests) / 100.0)
    if reqScore < 0 {
        reqScore = 0
    }
    score *= (reqScore * 0.1)
    
    // Critical penalties
    if health.ECCErrors > 0 {
        score = 0
    }
    if health.ThermalThrottle > 50 {
        score *= 0.1
    }
    
    return score
}
```

### 5. API Extensions

Add GPU health endpoints to loxilb's REST API:

```yaml
# api/swagger.yml - New endpoints
paths:
  /gpu/endpoints:
    get:
      summary: Get all endpoints with GPU health
      responses:
        200:
          description: Success
          schema:
            type: array
            items:
              $ref: '#/definitions/GPUEndpointStatus'
  
  /gpu/endpoint/{ip}/health:
    get:
      summary: Get GPU health for specific endpoint
      parameters:
        - name: ip
          in: path
          required: true
          type: string
      responses:
        200:
          description: Success
          schema:
            $ref: '#/definitions/GPUEndpointHealth'
  
  /gpu/endpoint/{ip}/quarantine:
    post:
      summary: Manually quarantine GPU endpoint
      parameters:
        - name: ip
          in: path
          required: true
          type: string
        - name: body
          in: body
          schema:
            type: object
            properties:
              reason:
                type: string
              duration:
                type: integer
                description: Quarantine duration in seconds

definitions:
  GPUEndpointHealth:
    type: object
    properties:
      endpoint_ip:
        type: string
      health_score:
        type: number
      gpu_memory_free_gb:
        type: number
      gpu_utilization:
        type: integer
      active_requests:
        type: integer
      ecc_errors:
        type: integer
      thermal_throttle:
        type: integer
      quarantined:
        type: boolean
      quarantine_reason:
        type: string
```

## Configuration

### LoxiLB Configuration

```yaml
# /etc/loxilb/loxilb.yml
gpu:
  enabled: true
  health_check_interval: 1s
  agent_port: 9091
  selection_algorithm: "gpu_aware"  # or "round_robin", "weighted"
  
  # Health thresholds
  quarantine_on_ecc_errors: true
  min_health_score: 0.3
  thermal_throttle_threshold: 50
  
  # Memory thresholds
  min_free_memory_gb: 2.0
  memory_weight_factor: 0.3
  
  # Fallback behavior
  fallback_on_agent_failure: true
  cache_duration: 5s
```

### GPU Agent Configuration

```yaml
# GPU Agent DaemonSet configmap
apiVersion: v1
kind: ConfigMap
metadata:
  name: gpu-agent-config
data:
  config.yaml: |
    grpc:
      port: 9091
      max_connections: 100
    
    export:
      endpoints:
        - prometheus: :9090
        - loxilb_grpc: :9091
    
    correlation:
      enable_pod_mapping: true
      k8s_api_endpoint: "kubernetes.default.svc"
    
    health_scoring:
      algorithm: "weighted"
      ecc_weight: 1.0      # Critical - any error fails
      thermal_weight: 0.8
      memory_weight: 0.6
      utilization_weight: 0.4
```

## Deployment Integration

### 1. Service Discovery

GPU agents register with loxilb using K8s service discovery:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: gpu-agent
  namespace: kube-system
  labels:
    app: gpu-agent
spec:
  selector:
    app: gpu-agent
  ports:
    - name: grpc
      port: 9091
      protocol: TCP
  clusterIP: None  # Headless service
```

### 2. RBAC Permissions

GPU agent needs permissions to correlate pods with IPs:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: gpu-agent
rules:
  - apiGroups: [""]
    resources: ["pods", "nodes"]
    verbs: ["get", "list", "watch"]
  - apiGroups: [""]
    resources: ["endpoints"]
    verbs: ["get", "list"]
```

## Monitoring and Observability

### Prometheus Metrics

New metrics exported by loxilb:

```prometheus
# GPU health metrics
loxilb_endpoint_gpu_health_score{endpoint="10.0.0.1"} 0.85
loxilb_endpoint_gpu_memory_free_gb{endpoint="10.0.0.1"} 45.2
loxilb_endpoint_gpu_throttle_pct{endpoint="10.0.0.1"} 0
loxilb_endpoint_gpu_ecc_errors{endpoint="10.0.0.1"} 0

# Routing decisions
loxilb_gpu_routing_decisions_total{reason="healthy"} 1234
loxilb_gpu_routing_decisions_total{reason="throttled"} 56
loxilb_gpu_routing_decisions_total{reason="quarantined"} 2

# Performance impact
loxilb_gpu_health_check_duration_seconds 0.001
loxilb_gpu_agent_connection_errors_total{node="node1"} 0
```

### Grafana Dashboard

Key panels for GPU-aware load balancing:

1. **Endpoint Health Matrix**: Heatmap of all endpoints' GPU health
2. **Routing Distribution**: Traffic distribution based on GPU health
3. **Quarantine Events**: Timeline of endpoint quarantines
4. **Memory Availability**: Per-endpoint GPU memory trends
5. **Thermal Status**: Temperature and throttling across cluster

## Testing the Integration

### Integration Test Suite

```go
func TestGPUAwareLoadBalancing(t *testing.T) {
    // Setup mock GPU agents
    agent1 := NewMockGPUAgent(health: 0.9, memory: 70.0)
    agent2 := NewMockGPUAgent(health: 0.5, memory: 30.0)
    
    // Configure loxilb with GPU awareness
    lb := NewLoxiLB(config: GPUAwareConfig)
    lb.AddEndpoint("10.0.0.1", agent1)
    lb.AddEndpoint("10.0.0.2", agent2)
    
    // Send 100 requests
    results := make(map[string]int)
    for i := 0; i < 100; i++ {
        ep := lb.SelectEndpoint()
        results[ep.IP]++
    }
    
    // Verify routing preference
    // Should route more to healthy endpoint
    assert.Greater(t, results["10.0.0.1"], 70)
    assert.Less(t, results["10.0.0.2"], 30)
}

func TestGPUQuarantine(t *testing.T) {
    agent := NewMockGPUAgent(health: 0.9, eccErrors: 0)
    lb := NewLoxiLB(config: GPUAwareConfig)
    lb.AddEndpoint("10.0.0.1", agent)
    
    // Trigger ECC errors
    agent.InjectECCErrors(5)
    time.Sleep(2 * time.Second)
    
    // Verify endpoint quarantined
    ep := lb.GetEndpoint("10.0.0.1")
    assert.True(t, ep.Quarantined)
    assert.Equal(t, ep.Weight, 0)
}
```

## Summary

This integration design enables loxilb to make intelligent routing decisions based on real-time GPU health data. The key benefits:

1. **Proactive failure avoidance**: Route away from degraded GPUs before failure
2. **Optimal resource utilization**: Route to GPUs with available capacity
3. **Data integrity**: Quarantine GPUs with ECC errors
4. **Performance optimization**: Consider thermal throttling in routing
5. **Seamless integration**: Works with existing loxilb health check system