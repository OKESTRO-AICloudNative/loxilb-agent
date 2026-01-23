# loxilb eBPF Architecture Deep Dive

This document explains how loxilb's eBPF data plane and Go control plane work together, which we will replicate for GPU monitoring.

## 1. Build System Flow

### 1.1 Makefile Structure
```
Root Makefile (loxilb-enterprise/Makefile)
    ↓
    Calls: cd loxilb-ebpf && make
    ↓
loxilb-ebpf/Makefile
    ↓
    Includes: common/common.mk
    ↓
common/common.mk (Core compilation rules)
```

### 1.2 eBPF Compilation Process

**Step 1: Compile eBPF C to BPF bytecode**
```makefile
# From common/common.mk
$(XDP_OBJ): %.o: %.c
	$(CLANG) \
		-target bpf \
		-D__TARGET_ARCH_x86 \
		-Wall \
		-Wno-unused-value \
		-Wno-pointer-sign \
		-Wno-compare-distinct-pointer-types \
		-O2 -emit-llvm -c -g -o ${@:.o=.ll} $<
	$(LLC) -march=bpf -filetype=obj -o $@ ${@:.o=.ll}
```

**Step 2: Generate BPF skeleton (for CO-RE)**
```makefile
%.skel.h: $(MON_OBJ)
	$(BPFTOOL) gen skeleton $< > $@
```

**Step 3: Build Go-C bridge library**
```makefile
$(USER_TARGETS_LIB): libloxilbdp.a
	$(AR) rcu $@ $(USER_OBJ) $(COMMON_OBJS)
```

**Step 4: Link with Go**
```go
// From pkg/loxinet/dpebpf_linux.go
/*
#cgo LDFLAGS: -L./../../loxilb-ebpf/kernel \
              -l:./../../loxilb-ebpf/kernel/libloxilbdp.a \
              -l:./../../loxilb-ebpf/libbpf/src/libbpf.a \
              -lelf -lz
*/
import "C"
```

### 1.3 Key Files
```
loxilb-ebpf/
├── kernel/
│   ├── llb_kern_cdefs.h      # eBPF map definitions (struct bpf_map_def)
│   ├── llb_xdp_main.c         # XDP program entry point
│   ├── llb_ebpf_main.c        # TC program entry point
│   ├── loxilb_libdp.c         # C library for Go-eBPF interaction
│   └── loxilb_libdp.h         # Header for libdp API
│
├── common/
│   ├── common.mk              # Core Makefile rules
│   ├── llb_dp_mdi.h           # Metadata structures (kernel-user shared)
│   └── parsing_helpers.h      # Packet parsing helpers
│
└── libbpf/                    # libbpf library (git submodule)
```

## 2. eBPF Map Architecture

### 2.1 Map Definition (Kernel Side)

**Legacy syntax (kernel/llb_kern_cdefs.h)**:
```c
struct bpf_map_def SEC("maps") ct_map = {
  .type = BPF_MAP_TYPE_HASH,
  .key_size = sizeof(struct dp_ct_key),
  .value_size = sizeof(struct dp_ct_tact),
  .max_entries = LLB_CT_MAP_ENTRIES  // 1,000,000
};
```

**Modern BTF syntax (kernel/llb_kern_mon.c)**:
```c
struct {
    __uint(type, BPF_MAP_TYPE_PERF_EVENT_ARRAY);
    __uint(key_size, sizeof(int));
    __uint(value_size, sizeof(__u32));
    __uint(max_entries, MAX_REAL_CPUS);
} events SEC(".maps");
```

### 2.2 Map Types Used in loxilb

| Map Type | Use Case | Performance |
|----------|----------|-------------|
| `BPF_MAP_TYPE_HASH` | Connection tracking, NAT entries | O(1) lookup, locks |
| `BPF_MAP_TYPE_PERCPU_HASH` | Per-CPU statistics | Lock-free, O(1) |
| `BPF_MAP_TYPE_ARRAY` | Fixed-size tables (nexthops, mirrors) | O(1), no locks |
| `BPF_MAP_TYPE_PERCPU_ARRAY` | Per-CPU counters | Lock-free counters |
| `BPF_MAP_TYPE_LPM_TRIE` | Routing tables (longest prefix match) | O(log n) |
| `BPF_MAP_TYPE_PERF_EVENT_ARRAY` | Send events to userspace | Ring buffer |
| `BPF_MAP_TYPE_DEVMAP` | XDP redirect to interfaces | Fast redirect |
| `BPF_MAP_TYPE_SOCKHASH` | Socket redirection (sockmap) | Fast L7 proxy |

### 2.3 Key loxilb Maps

```c
// Interface map: Track interface properties
struct bpf_map_def SEC("maps") intf_map = {
  .type = BPF_MAP_TYPE_HASH,
  .key_size = sizeof(struct intf_key),
  .value_size = sizeof(struct dp_intf_tact),
  .max_entries = LLB_INTF_MAP_ENTRIES
};

// Connection tracking: Track active connections
struct bpf_map_def SEC("maps") ct_map = {
  .type = BPF_MAP_TYPE_HASH,
  .key_size = sizeof(struct dp_ct_key),
  .value_size = sizeof(struct dp_ct_tact),
  .max_entries = LLB_CT_MAP_ENTRIES
};

// Statistics: Per-interface packet/byte counters (lock-free!)
struct bpf_map_def SEC("maps") intf_stats_map = {
  .type = BPF_MAP_TYPE_PERCPU_ARRAY,
  .key_size = sizeof(__u32),
  .value_size = sizeof(struct dp_pb_stats),
  .max_entries = LLB_INTERFACES,
};

// Event notification: Send packets to Go
struct bpf_map_def SEC("maps") pkt_ring = {
  .type = BPF_MAP_TYPE_PERF_EVENT_ARRAY,
  .key_size = sizeof(int),
  .value_size = sizeof(__u32),
  .max_entries = MAX_REAL_CPUS,
};
```

## 3. Go-eBPF Interaction Pattern

### 3.1 CGO Bindings

**C Side (loxilb-ebpf/kernel/loxilb_libdp.c)**:
```c
// Expose C functions to Go
int loxilb_main(struct ebpfcfg *cfg);
int llb_add_map_elem(int mapid, void *key, void *dat);
int llb_del_map_elem(int mapid, void *key);
int llb_map2fd(int mapid);
```

**Go Side (pkg/loxinet/dpebpf_linux.go)**:
```go
/*
#include "../../loxilb-ebpf/kernel/loxilb_libdp.h"

#cgo LDFLAGS: -L./../../loxilb-ebpf/kernel -l:libloxilbdp.a
*/
import "C"

// Call C functions via CGO
func DpEbpfInit(...) {
    var cfg C.struct_ebpfcfg
    cfg.nodenum = C.int(nodeNum)
    
    // Call C initialization
    C.loxilb_main(&cfg)
}
```

### 3.2 Map Access Pattern

**Go Type Definitions** (mirror C structs):
```go
type (
    intfMapKey C.struct_intf_key
    intfMapDat C.struct_dp_intf_tact
    natKey     C.struct_dp_nat_key
    proxyActs  C.struct_dp_proxy_tacts
)
```

**Adding Entry to Map**:
```go
func (e *DpEbpfH) DpNat4Add(nr *Nat4TupleArg) {
    // Create C structures
    var natKey natKey
    var natActs proxyActs
    
    // Populate from Go
    natKey.daddr = C.uint(nr.DIP.Uint32())
    natKey.dport = C.ushort(htons(uint16(nr.DPort)))
    
    // Call C function to add to eBPF map
    ret := C.llb_add_map_elem(C.LL_DP_NAT_MAP, 
                               unsafe.Pointer(&natKey),
                               unsafe.Pointer(&natActs))
}
```

**Reading from Map**:
```go
func (e *DpEbpfH) DpCtGetAll() {
    var key C.struct_dp_ct_key
    var nextKey C.struct_dp_ct_key
    var dat C.struct_dp_ct_tact
    
    // Iterate over all map entries
    for {
        ret := C.bpf_map_get_next_key(mapFD, 
                                       unsafe.Pointer(&key),
                                       unsafe.Pointer(&nextKey))
        if ret != 0 {
            break
        }
        
        C.bpf_map_lookup_elem(mapFD,
                               unsafe.Pointer(&nextKey),
                               unsafe.Pointer(&dat))
        
        // Process entry...
        key = nextKey
    }
}
```

### 3.3 Per-CPU Map Aggregation

```go
func (e *DpEbpfH) DpGetIntfStats(port string) {
    var key C.uint = C.uint(portNum)
    
    // Allocate buffer for all CPUs
    numCPUs := runtime.NumCPU()
    values := make([]C.struct_dp_pb_stats, numCPUs)
    
    // Read per-CPU values
    ret := C.bpf_map_lookup_elem(statMapFD,
                                  unsafe.Pointer(&key),
                                  unsafe.Pointer(&values[0]))
    
    // Aggregate across CPUs
    var totalBytes, totalPackets uint64
    for i := 0; i < numCPUs; i++ {
        totalBytes += uint64(values[i].bytes)
        totalPackets += uint64(values[i].packets)
    }
}
```

## 4. Initialization Flow

### 4.1 Program Loading (C Side)

**loxilb_libdp.c**:
```c
int loxilb_main(struct ebpfcfg *cfg) {
    // 1. Open BPF object
    obj = bpf_object__open_file(ll_dp_fname, NULL);
    
    // 2. Load BPF programs into kernel
    bpf_object__load(obj);
    
    // 3. Get map file descriptors
    struct bpf_map *map = bpf_object__find_map_by_name(obj, "ct_map");
    int map_fd = bpf_map__fd(map);
    
    // 4. Store map FD for later access
    xh->maps[LL_DP_CT_MAP].map_fd = map_fd;
    
    // 5. Attach programs to hooks
    llb_dp_link_attach(ifname, section, LL_BPF_MOUNT_TC, 0);
    
    return 0;
}
```

### 4.2 Initialization (Go Side)

**main.go → pkg/loxinet/loxinet.go → pkg/loxinet/dpebpf_linux.go**:

```go
// main.go
func main() {
    ln.Main()
}

// pkg/loxinet/loxinet.go
func Main() {
    // Initialize eBPF subsystem
    mh.dp.DpEbpfInit(...)
}

// pkg/loxinet/dpebpf_linux.go
func DpEbpfInit(...) *DpEbpfH {
    // Call C initialization
    C.loxilb_main(&cfg)
    
    // Get map FDs for direct access
    ne := new(DpEbpfH)
    ne.routingModeMapFD = int(C.llb_map2fd(C.LL_DP_ROUTING_MODE_MAP))
    
    // Start ticker for periodic tasks
    ne.ticker = time.NewTicker(5 * time.Second)
    go dpEbpfTicker()
    
    return ne
}
```

## 5. Event Notification Pattern

### 5.1 Perf Event Array (for packet samples)

**eBPF Side**:
```c
struct bpf_map_def SEC("maps") pkt_ring = {
  .type = BPF_MAP_TYPE_PERF_EVENT_ARRAY,
  .max_entries = MAX_REAL_CPUS,
};

SEC("xdp")
int xdp_main(struct xdp_md *ctx) {
    // Send packet to userspace
    struct ll_dp_pmdi pmd = {...};
    bpf_perf_event_output(ctx, &pkt_ring, BPF_F_CURRENT_CPU,
                          &pmd, sizeof(pmd));
}
```

**C Side (consumer)**:
```c
static void handle_event(void *ctx, int cpu, void *data, unsigned int data_sz) {
    struct ll_dp_pmdi *pmd = data;
    
    // Call Go callback
    goMapNotiHandler(pmd);
}

void start_perf_reader() {
    pb = perf_buffer__new(bpf_map__fd(pkt_ring), 16384,
                          handle_event, lost_event, NULL, NULL);
    perf_buffer__poll(pb, 100);
}
```

**Go Side (callback)**:
```go
//export goMapNotiHandler
func goMapNotiHandler(noti *C.struct_ll_dp_pmdi) {
    // Process notification in Go
    tk.LogIt(tk.LogDebug, "Received packet notification")
}
```

## 6. Key Patterns for GPU Monitoring

### 6.1 What to Replicate

✅ **Keep These Patterns**:
1. **Map definitions in header files** (`gpu_kern_cdefs.h`)
2. **CGO bindings** for Go-C interaction
3. **Per-CPU maps** for lock-free statistics
4. **C library wrapper** (`gpu_libdp.c`)
5. **Build system** (Makefile, common.mk)
6. **BPF skeleton generation** for CO-RE

### 6.2 What to Change

❌ **Remove Network Logic**:
- XDP packet processing
- TC hooks for traffic control
- Connection tracking
- NAT translation
- Routing lookups

✅ **Add GPU Logic**:
- **kprobes** on NVIDIA driver functions
- **tracepoints** for CUDA kernel launches
- **Per-process GPU metrics** maps
- **Ring buffer** for GPU events
- **NVML integration** in Go

### 6.3 Performance-Optimized Map Design

```c
// Per-CPU hash for lock-free per-process GPU stats
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_HASH);
    __type(key, struct gpu_proc_key);      // pid + tid
    __type(value, struct gpu_proc_stats);  // gpu_mem, gpu_util
    __uint(max_entries, 10000);
} gpu_proc_stats_map SEC(".maps");

// Ring buffer for high-frequency events (kernel 5.8+)
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 1 << 24);  // 16MB
} gpu_events_ringbuf SEC(".maps");

// Array for per-GPU device stats (no locks, fixed size)
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __type(key, __u32);               // GPU index
    __type(value, struct gpu_dev_stats);
    __uint(max_entries, 16);          // Max 16 GPUs
} gpu_device_stats_map SEC(".maps");
```

## 7. Summary: Copy-Paste Checklist

For GPU monitoring agent, replicate:

1. ✅ Build system (`Makefile`, `common/common.mk`)
2. ✅ Directory structure (`gpu-ebpf/kernel/`, `gpu-ebpf/common/`)
3. ✅ CGO pattern (`#cgo LDFLAGS`, `import "C"`)
4. ✅ C library wrapper (`gpu_libdp.c`, `gpu_libdp.h`)
5. ✅ Map access functions (`llb_add_map_elem`, `llb_map2fd`)
6. ✅ Initialization flow (`main.go → Main() → DpGpuMonInit()`)
7. ✅ Per-CPU map aggregation pattern
8. ✅ Ring buffer consumer pattern

Remove:
- ❌ All network-specific maps
- ❌ XDP/TC program logic
- ❌ Packet parsing code
- ❌ Connection tracking/NAT code

Add:
- ✅ GPU-specific kprobes/tracepoints
- ✅ NVML integration in Go
- ✅ GPU metrics Swagger spec
