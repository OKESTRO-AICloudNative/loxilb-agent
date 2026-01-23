# GPU Failure Scenarios and Detection Strategies

## Overview

This document details various GPU failure scenarios where applications may continue running but with degraded performance or accuracy. These "silent failures" are particularly dangerous for LLM inference workloads.

**Key Addition**: Pod-level failure detection and endpoint quarantine strategies.

## Critical Failure Scenarios

### 0. Pod-GPU Mapping Failures (NEW - Critical for Endpoint Monitoring)

**Symptoms:**
- Agent cannot discover pod-to-GPU mappings
- Kubelet Pod Resources API unavailable
- K8s API authentication failures
- Stale endpoint mappings after pod restarts

**Detection Strategy:**
```go
// pkg/gpumon/pod_correlator.go
func (pc *PodCorrelator) DiscoverMappings() error {
    // Timeout for Pod Resources API queries
    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()
    
    podGPUs, err := pc.podResourcesClient.ListPodGPUs(ctx)
    if err != nil {
        pc.discoveryErrors++
        tk.LogIt(tk.LogError, "[PodCorrelator] Discovery failed (%d errors): %v\n",
                 pc.discoveryErrors, err)
        
        // Exponential backoff
        if pc.discoveryErrors > 3 {
            return fmt.Errorf("persistent discovery failure")
        }
        return err
    }
    
    // Reset error counter on success
    pc.discoveryErrors = 0
    
    // Detect stale mappings
    for podIP, mapping := range pc.mappings {
        if time.Since(mapping.LastUpdate) > 60*time.Second {
            tk.LogIt(tk.LogWarning, \"[PodCorrelator] Stale mapping for %s, removing\\n\", podIP)
            delete(pc.mappings, podIP)
        }
    }
    
    return nil
}
```

**LoxiLB Action:**
```go
// When agent cannot provide endpoint health
func (h *GPUHealthChecker) CheckEndpointHealth(ep *endPointObj) error {
    health, err := h.client.GetEndpointHealth(ep.xIP.String())
    if err != nil {
        // Endpoint not found in agent mappings
        if errors.Is(err, ErrEndpointNotFound) {
            // Mark as unknown - use lower weight
            ep.gpuHealth = &GPUEndpointHealth{
                HealthScore: 0.3,  // Penalize unknown endpoints
                Quarantined: false,
            }
            tk.LogIt(tk.LogWarning, \"[GPU] Endpoint %s not found in agent\\n\", ep.xIP)
            return nil
        }
        
        // Agent communication error - fallback to default routing
        ep.gpuHealth = nil
        return err
    }
    
    ep.gpuHealth = health
    return nil
}
```

**Failure Recovery:**
```yaml
# DaemonSet health check to detect API failures
livenessProbe:
  exec:
    command:
    - /bin/sh
    - -c
    - |
      # Check Pod Resources API connectivity
      if [ $(curl -s http://localhost:9090/v1/gpu/endpoints | jq 'length') -gt 0 ]; then
        exit 0
      else
        echo "No pod mappings discovered"
        exit 1
      fi
  initialDelaySeconds: 30
  periodSeconds: 30
  failureThreshold: 3
```

**Monitoring Metrics:**
```prometheus
# Pod mapping health
gpu_pod_mapping_total{node=\"node1\"} 8
gpu_pod_mapping_errors_total{node=\"node1\"} 0
gpu_pod_mapping_age_seconds{endpoint=\"10.244.1.5\"} 45
gpu_pod_mapping_stale_total{node=\"node1\"} 0

# Alert on mapping failures
alert: PodGPUMappingFailure
expr: rate(gpu_pod_mapping_errors_total[5m]) > 0.1
for: 5m
annotations:
  description: Node {{$labels.node}} failing to discover pod-GPU mappings
```

### 1. Thermal Throttling (Most Common)

**Symptoms:**
- GPU temperature > 83°C (varies by model)
- Clock speeds drop from 1755MHz → 800MHz
- Performance degradation of 50-70%
- Pod still "healthy" from K8s perspective

**Detection Strategy:**
```c
// eBPF: Monitor clock speed changes
SEC("tracepoint/nvidia/gpu_clock_change")
int trace_gpu_clock(struct trace_event_raw_gpu_clock *ctx) {
    if (ctx->new_clock < ctx->max_clock * 0.6) {
        // Severe throttling detected
        report_throttling_event(ctx->gpu_id, ctx->new_clock);
    }
}
```

**LoxiLB Action:**
```go
if gpuHealth.ThermalThrottling > 30 {
    // Reduce endpoint weight proportionally
    newWeight := currentWeight * (100 - gpuHealth.ThermalThrottling) / 100
    loxilb.UpdateEndpointWeight(endpointIP, newWeight)
}
```

### 2. ECC Memory Errors (Data Corruption Risk)

**Symptoms:**
- Single-bit errors auto-corrected but slow
- Double-bit errors cause wrong outputs
- LLM generates nonsense but pod running
- Critical for financial/medical applications

**Detection Strategy:**
```go
// Poll NVML for ECC errors
eccErrors, _ := nvml.DeviceGetMemoryErrorCounter(
    device,
    nvml.MEMORY_ERROR_TYPE_CORRECTED,
    nvml.AGGREGATE_ECC,
)

if eccErrors > 0 {
    // Any ECC error is critical for LLM accuracy
    health.Score = 0.0
    health.Action = ACTION_QUARANTINE
}
```

**Example Output Corruption:**
```
Normal:  "The capital of France is Paris"
With ECC: "The cap)tal of Fra!ce is P@ris"
```

### 3. PCIe Bandwidth Degradation

**Symptoms:**
- PCIe link downgraded from x16 to x8 or x4
- H2D/D2H transfers 4x slower
- Massive latency for large prompts
- nvidia-smi shows normal GPU stats

**Detection Strategy:**
```c
// Monitor cudaMemcpy duration
SEC("uprobe/libcuda.so:cudaMemcpy")
int trace_memcpy_start(struct pt_regs *ctx) {
    u64 start_time = bpf_ktime_get_ns();
    size_t size = PT_REGS_PARM3(ctx);
    
    // Store start time keyed by thread
    bpf_map_update_elem(&memcpy_start_map, &tid, &start_time);
}

SEC("uretprobe/libcuda.so:cudaMemcpy")
int trace_memcpy_end(struct pt_regs *ctx) {
    u64 duration = bpf_ktime_get_ns() - start_time;
    u64 bandwidth = size * 1000000000 / duration; // bytes/sec
    
    if (bandwidth < EXPECTED_PCIE_BW * 0.5) {
        report_pcie_degradation(gpu_id, bandwidth);
    }
}
```

### 4. GPU Memory Fragmentation

**Symptoms:**
- 40GB free but can't allocate 10GB
- OOM errors despite available memory
- KV cache allocation failures
- Pods restart frequently

**Detection Strategy:**
```go
type MemoryFragment struct {
    Address uint64
    Size    uint64
    Free    bool
}

func CalculateFragmentation(fragments []MemoryFragment) float32 {
    largestFree := uint64(0)
    totalFree := uint64(0)
    
    for _, f := range fragments {
        if f.Free {
            totalFree += f.Size
            if f.Size > largestFree {
                largestFree = f.Size
            }
        }
    }
    
    // Fragmentation score: 0 (good) to 1 (bad)
    fragmentation := 1.0 - float32(largestFree)/float32(totalFree)
    
    if fragmentation > 0.6 {
        // Highly fragmented - can't serve large requests
        return ACTION_DRAIN_AND_RESTART
    }
}
```

### 5. Silent CUDA Context Corruption

**Symptoms:**
- CUDA operations return success but wrong results
- Random model outputs
- Happens after GPU reset or driver reload
- Very hard to detect

**Detection Strategy:**
```go
// Canary computation to verify GPU correctness
func ValidateGPUComputation(device int) bool {
    // Known input/output pair
    input := []float32{1.0, 2.0, 3.0, 4.0}
    expected := []float32{2.0, 4.0, 6.0, 8.0}
    
    // Run simple multiplication kernel
    output := RunCanaryKernel(device, input)
    
    // Verify results
    for i, v := range output {
        if math.Abs(v - expected[i]) > 0.0001 {
            // GPU computation incorrect!
            return false
        }
    }
    return true
}

// Run canary check periodically
if !ValidateGPUComputation(gpuID) {
    // Immediate quarantine - GPU producing wrong results
    loxilb.QuarantineEndpoint(endpointIP, "GPU_CORRUPTION")
}
```

### 6. VRAM Power State Issues

**Symptoms:**
- GPU memory in low power state
- First inference after idle is 10x slower
- Subsequent requests normal
- Affects user experience

**Detection Strategy:**
```c
// Track inference latency patterns
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __type(key, u32);
    __type(value, struct latency_stats);
    __uint(max_entries, 16);
} gpu_latency_map SEC(".maps");

// Detect cold start pattern
if (current_latency > avg_latency * 5 && 
    time_since_last_request > 30000000000) { // 30 seconds
    // Likely memory power state issue
    stats->cold_start_count++;
}
```

### 7. Multi-Instance GPU (MIG) Interference

**Symptoms:**
- MIG slices interfering with each other
- One instance affects another's performance
- nvidia-smi shows instance isolation but not true

**Detection Strategy:**
```go
// Monitor per-MIG instance metrics
type MIGMetrics struct {
    InstanceID   int
    SMUtilization uint32
    MemBandwidth uint64
    Interference float32 // Calculated metric
}

func DetectMIGInterference(instances []MIGMetrics) {
    for i, inst1 := range instances {
        for j, inst2 := range instances {
            if i != j {
                // Check if performance inversely correlated
                if inst1.SMUtilization > 80 && inst2.Latency > baseline * 2 {
                    inst2.Interference = HIGH
                }
            }
        }
    }
}
```

## Endpoint-Specific Failure Scenarios (NEW)

### 8. Single Pod/Endpoint GPU Failure in Multi-Pod Node

**Scenario:**
- Node has 8 GPUs running 8 vLLM pods
- GPU 3 develops ECC errors
- Only Pod C (using GPU 3) should be quarantined
- Other 7 pods should continue serving

**Challenge:**
Without endpoint-level monitoring:
- ❌ Node-level monitoring would mark entire node unhealthy
- ❌ All 8 pods would be removed from load balancing
- ❌ 7 healthy pods unnecessarily taken out of rotation

With endpoint-level monitoring:
- ✅ Only endpoint 10.244.1.7 (Pod C, GPU 3) quarantined
- ✅ Other 7 endpoints continue receiving traffic
- ✅ Granular failure isolation

**Detection:**
```go
// Endpoint tracker detects GPU 3 failure
func (et *EndpointTracker) UpdateHealth() error {
    for _, mapping := range et.podCorrelator.GetAllMappings() {
        health := &GPUEndpointHealth{EndpointIP: mapping.PodIP}
        
        // Check each GPU assigned to this pod
        for _, gpuID := range mapping.GPUDevices {
            metrics := et.nvmlDriver.GetDeviceMetrics(gpuID)
            
            if metrics.ECCErrors > 0 {
                // Only this endpoint is affected
                health.Quarantined = true
                health.QuarantineReason = fmt.Sprintf(
                    \"GPU %d ECC errors: %d\", gpuID, metrics.ECCErrors)
                tk.LogIt(tk.LogError, 
                    \"[Endpoint] Quarantining %s (%s) due to GPU %d ECC errors\\n\",
                    mapping.PodIP, mapping.PodName, gpuID)
            }
        }
        
        et.healthCache[mapping.PodIP] = health
    }
}
```

**LoxiLB Response:**
```go
// Only remove failed endpoint, keep others
func (lb *LoadBalancer) UpdateEndpoints() {
    for _, endpoint := range lb.endpoints {
        health, err := lb.gpuClient.GetEndpointHealth(endpoint.IP)
        if err == nil && health.Quarantined {
            // Remove only this specific endpoint
            lb.RemoveEndpoint(endpoint.IP)
            tk.LogIt(tk.LogInfo, \"[LB] Removed endpoint %s: %s\\n\",
                     endpoint.IP, health.QuarantineReason)
        }
    }
}
```

### 9. Pod Restart Mid-Request (Endpoint IP Reuse)

**Scenario:**
- Pod A (10.244.1.5) with GPU 0 serving requests
- Pod A crashes and restarts
- New Pod B gets same IP (10.244.1.5) but assigned GPU 1
- Agent must detect IP reuse and update mapping

**Detection:**
```go
func (pc *PodCorrelator) detectIPReuse(newMapping *PodGPUMapping) bool {
    oldMapping, exists := pc.mappings[newMapping.PodIP]
    if !exists {
        return false
    }
    
    // Same IP but different UID = IP reused
    if oldMapping.PodUID != newMapping.PodUID {
        tk.LogIt(tk.LogWarning, 
            \"[PodCorrelator] IP reuse detected: %s old=%s new=%s\\n\",
            newMapping.PodIP, oldMapping.PodName, newMapping.PodName)
        
        // Invalidate old health data
        delete(pc.healthCache, newMapping.PodIP)
        return true
    }
    return false
}
```

### 10. K8s Service Routing to Wrong Agent (Multi-Node)

**Scenario:**
- LoxiLB queries endpoint 10.244.1.5 health
- K8s service routes query to wrong node's agent
- Agent responds "endpoint not found"
- LoxiLB thinks endpoint is unhealthy

**Solution: Endpoint-to-Node Affinity**
```yaml
apiVersion: v1
kind: Service
metadata:
  name: gpu-agent
  annotations:
    # Route queries to node hosting the endpoint
    service.kubernetes.io/topology-aware-hints: \"Auto\"
spec:
  selector:
    app: gpu-agent
  ports:
  - port: 9091
    name: grpc
  # OR use headless service + client-side node selection
```

**Alternative: Agent Query Forwarding**
```go
// If agent doesn't have endpoint, forward to correct node
func (a *GPUAgent) GetEndpointHealth(endpointIP string) (*GPUEndpointHealth, error) {
    // Check if endpoint is on this node
    mapping, exists := a.podCorrelator.GetMapping(endpointIP)
    if exists {
        return a.endpointTracker.GetEndpointHealth(endpointIP)
    }
    
    // Query other agents to find correct node
    for _, peerAgent := range a.peerAgents {
        health, err := peerAgent.GetEndpointHealth(endpointIP)
        if err == nil {
            return health, nil
        }
    }
    
    return nil, ErrEndpointNotFound
}
```

## Compound Failure Scenarios

### Cascade Failure Pattern

```
1. High temperature → Thermal throttling
2. Throttling → Slower inference
3. Slower inference → Request queue builds
4. Queue pressure → Higher memory usage
5. Memory pressure → Fragmentation
6. Fragmentation → OOM errors
7. OOM → Pod restarts
8. Restart → Cold start latency
```

**Detection and Mitigation:**
```go
func DetectCascadeFailure(metrics *GPUMetrics) *CascadeRisk {
    risk := &CascadeRisk{}
    
    // Temperature rising
    if metrics.TempTrend > 0.5 { // °C/min
        risk.Stage = 1
        risk.TimeToFailure = (83 - metrics.Temp) / metrics.TempTrend
    }
    
    // Queue growing
    if metrics.QueueGrowthRate > 2.0 { // reqs/sec
        risk.Stage = 2
        risk.Action = ACTION_REDUCE_TRAFFIC
    }
    
    // Memory climbing
    if metrics.MemoryUsage > 85 && metrics.MemoryTrend > 0 {
        risk.Stage = 3
        risk.Action = ACTION_STOP_NEW_REQUESTS
    }
    
    return risk
}
```

## LoxiLB Integration Actions

### Gradual Degradation Response

```go
type DegradationResponse struct {
    Level    int
    Action   LoadBalancingAction
    Message  string
}

var degradationLevels = []DegradationResponse{
    {1, ACTION_NORMAL, "Healthy"},
    {2, ACTION_REDUCE_10, "Minor issues detected"},
    {3, ACTION_REDUCE_50, "Significant degradation"},
    {4, ACTION_DRAIN, "Severe issues - draining"},
    {5, ACTION_QUARANTINE, "Failed - removed from pool"},
}

func (l *LoxiLBClient) ApplyDegradationPolicy(
    endpoint string, 
    health *GPUHealth,
) error {
    level := calculateDegradationLevel(health)
    response := degradationLevels[level-1]
    
    switch response.Action {
    case ACTION_REDUCE_10:
        return l.SetEndpointWeight(endpoint, 90)
    case ACTION_REDUCE_50:
        return l.SetEndpointWeight(endpoint, 50)
    case ACTION_DRAIN:
        return l.DrainEndpoint(endpoint, 5*time.Minute)
    case ACTION_QUARANTINE:
        return l.RemoveEndpoint(endpoint)
    }
    return nil
}
```

## Monitoring Dashboard Alerts

### Prometheus Alert Rules

```yaml
groups:
  - name: gpu_health
    rules:
      - alert: GPUThermalThrottling
        expr: gpu_thermal_throttle_pct > 20
        for: 2m
        annotations:
          summary: "GPU {{ $labels.gpu_id }} is throttling"
          
      - alert: GPUECCErrors
        expr: gpu_ecc_errors > 0
        annotations:
          summary: "GPU memory corruption risk"
          severity: critical
          
      - alert: GPUFragmentation
        expr: gpu_memory_fragmentation > 0.6
        for: 5m
        annotations:
          summary: "GPU memory highly fragmented"
          
      - alert: GPUCascadeRisk
        expr: gpu_cascade_risk_score > 0.7
        annotations:
          summary: "GPU heading toward cascade failure"
```

## Testing Failure Scenarios

### 1. Thermal Throttle Test
```bash
# Force GPU to throttle
nvidia-smi -pl 100  # Set power limit to 100W
# Run stress test
gpu-burn -t 60

# Verify detection
curl http://gpu-agent:9090/metrics | grep thermal_throttle
```

### 2. Memory Fragmentation Test
```python
# Fragment GPU memory
import torch
tensors = []
for i in range(1000):
    size = random.randint(1, 100) * 1024 * 1024
    tensors.append(torch.cuda.FloatTensor(size))
    if i % 2 == 0:
        tensors[i//2] = None  # Create holes
```

### 3. ECC Error Injection (if supported)
```bash
# Enable ECC error injection (requires special driver)
nvidia-smi -ecc-config --inject-single-bit-errors
```

## Summary

These failure scenarios demonstrate why simple health checks (pod running, GPU responding) are insufficient for LLM workloads. The GPU agent must detect subtle degradations and coordinate with loxilb to gradually shift traffic before complete failure occurs.