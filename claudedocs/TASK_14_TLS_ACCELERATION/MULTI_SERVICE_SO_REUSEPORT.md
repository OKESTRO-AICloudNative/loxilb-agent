# Multi-Service SO_REUSEPORT Implementation

This document describes the new per-service SO_REUSEPORT implementation that supports multiple concurrent load balancer services without thread assignment conflicts.

## Problem Statement

The original SO_REUSEPORT implementation used a global `proxy_threads` array that caused thread assignment conflicts when multiple load balancer rules were configured. Each new service would overwrite the previous service's thread assignments, leaving only the last configured service with active worker threads.

**Issue**: When multiple LB rules were configured (e.g., port 2020 and 2021), only the last rule (port 2021) would have working threads, causing connection hangs for other services.

## Solution Architecture

### Per-Service Thread Pools

The new implementation replaces the global thread array with per-service thread pools:

```c
// New per-service context structure
typedef struct proxy_service_ctx {
  uint64_t service_key;        // Hash key (IP + Port combined)
  uint32_t service_ip;         // Service IP address
  uint16_t service_port;       // Service port
  int num_threads;             // Number of threads for this service
  proxy_thread_ctx_t *threads; // Dedicated thread pool
  int active;                  // Service state
  UT_hash_handle hh;          // Hash table handle
} proxy_service_ctx_t;
```

### Key Changes

1. **Service Context Management**: Hash table of services keyed by IP+Port
2. **Per-Service Threads**: Each service gets its own dedicated thread pool
3. **Thread Isolation**: Worker threads are tied to specific services
4. **Resource Management**: Proper cleanup and lifecycle management

## Implementation Details

### Service Management Functions

- `proxy_service_find(ip, port)`: Find existing service context
- `proxy_service_create(ip, port, num_threads)`: Create new service with thread pool
- `proxy_service_start_threads(service, fd_ctx)`: Start worker threads for service
- `proxy_service_cleanup(service)`: Clean up single service
- `proxy_services_cleanup_all()`: Clean up all services (shutdown)

### Thread Assignment

Each service gets `g_proxy_config.num_threads` dedicated worker threads:
- Threads are created when the first LB rule for a service is added
- Each thread gets its own SO_REUSEPORT socket
- Threads are CPU-affinitized if enabled
- Threads run independently and don't interfere with other services

### Backward Compatibility

- Legacy global `proxy_threads` array is kept for compatibility
- Single-service deployments continue to work as before
- No configuration changes required
- Performance characteristics maintained

## Testing Plan

### Test Scenarios

1. **Single Service Test** (Regression)
   - Configure single LB rule
   - Verify all threads are active
   - Performance should match original implementation

2. **Multiple Services Test** (New Functionality)
   - Configure 2+ LB rules with different ports
   - Verify all services have active threads
   - Test concurrent connections to all services

3. **Service Lifecycle Test**
   - Add services dynamically
   - Remove services
   - Verify proper cleanup

4. **Load Test**
   - High concurrent connections to multiple services
   - Verify thread pool isolation
   - Monitor resource usage

### Verification Commands

```bash
# Check thread assignment (should show threads for both ports)
docker logs llb1 | grep "Accepting connections"

# Test connectivity to multiple services
curl --max-time 10 --insecure -s https://10.10.10.254:2020
curl --max-time 10 --insecure -s https://10.10.10.254:2021

# Verify load balancing
loxicmd get lb -o wide
```

### Expected Results

**Before Fix**: Only threads for port 2021 show "Accepting connections"
**After Fix**: Threads for both port 2020 and 2021 show "Accepting connections"

## Configuration

No configuration changes are required. The implementation automatically:
- Detects when multiple services are configured
- Creates per-service thread pools on-demand
- Manages thread lifecycle automatically

## Performance Impact

- **Single Service**: No performance impact (same thread pool size)
- **Multiple Services**: Better resource utilization, eliminated connection hangs
- **Memory**: Slight increase due to per-service metadata (< 1KB per service)
- **CPU**: Same thread count per service, better isolation

## Future Enhancements

1. **Dynamic Thread Scaling**: Adjust thread count per service based on load
2. **Service Priority**: Different thread counts for different service priorities
3. **Resource Limits**: Per-service resource quotas
4. **Metrics**: Per-service connection and performance metrics

## Migration Notes

This is a drop-in replacement that requires no configuration changes. Existing single-service deployments continue to work exactly as before, while multi-service deployments gain the ability to handle concurrent services properly.

The implementation maintains full backward compatibility and can be safely deployed to existing production systems.