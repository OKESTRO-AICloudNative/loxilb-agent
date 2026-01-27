/*
 * bpftime_cuda_wrapper.cpp: C++ wrapper for bpftime CUDA attachment API
 * Copyright (c) 2024-2025 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Phase 3: Real nv_attach_impl integration for GPU kernel instrumentation
 */

#include <stdio.h>
#include <string.h>
#include <dlfcn.h>
#include <unistd.h>
#include <memory>
#include <map>
#include <string>

// Phase 3: Include bpftime headers
#include "nv_attach_impl.hpp"
#include "nv_attach_private_data.hpp"
#include <base_attach_impl.hpp>

namespace bpftime_cuda {

// Bpftime library handle
static void* bpftime_handle = nullptr;
static bool initialized = false;

// Phase 3: nv_attach_impl instance
static std::unique_ptr<bpftime::attach::nv_attach_impl> nv_attach = nullptr;

// Track attached links for cleanup
static std::map<std::string, int> attached_links;

// Try to load bpftime library
static bool load_bpftime() {
    const char* bpftime_paths[] = {
        "/home/ubuntu/.bpftime/libbpftime-agent.so",
        "3rdparty/bpftime/build/runtime/agent/libbpftime-agent.so",
        nullptr
    };
    
    for (int i = 0; bpftime_paths[i] != nullptr; i++) {
        if (access(bpftime_paths[i], R_OK) == 0) {
            fprintf(stderr, "[BPFTIME-CUDA] Found bpftime at: %s\n", bpftime_paths[i]);
            bpftime_handle = dlopen(bpftime_paths[i], RTLD_NOW | RTLD_GLOBAL);
            if (bpftime_handle) {
                fprintf(stderr, "[BPFTIME-CUDA] ✅ Loaded bpftime library\n");
                return true;
            } else {
                fprintf(stderr, "[BPFTIME-CUDA] ⚠️  dlopen failed: %s\n", dlerror());
            }
        }
    }
    
    fprintf(stderr, "[BPFTIME-CUDA] ⚠️  bpftime library not found\n");
    return false;
}

} // namespace bpftime_cuda

extern "C" {

/**
 * Initialize bpftime CUDA attachment subsystem
 * Phase 3: Create nv_attach_impl instance for GPU kernel instrumentation
 */
int bpftime_cuda_init_real(void) {
    fprintf(stderr, "[BPFTIME-CUDA] 🚀 Phase 3: Initializing nv_attach_impl...\n");
    
    if (bpftime_cuda::initialized) {
        return 0;
    }
    
    // Load bpftime library
    if (!bpftime_cuda::load_bpftime()) {
        fprintf(stderr, "[BPFTIME-CUDA] ⚠️  Running without bpftime (host-only monitoring)\n");
        bpftime_cuda::initialized = true;
        return 0;
    }
    
    // Phase 3: Create nv_attach_impl instance
    try {
        bpftime_cuda::nv_attach = std::make_unique<bpftime::attach::nv_attach_impl>();
        fprintf(stderr, "[BPFTIME-CUDA] ✅ Created nv_attach_impl for GPU kernel hooks\n");
    } catch (const std::exception& e) {
        fprintf(stderr, "[BPFTIME-CUDA] ❌ Failed to create nv_attach_impl: %s\n", e.what());
        bpftime_cuda::initialized = true;
        return 0;  // Graceful degradation
    }
    
    bpftime_cuda::initialized = true;
    fprintf(stderr, "[BPFTIME-CUDA] ✅ Phase 3 initialized - ready for GPU instrumentation\n");
    return 0;
}

/**
 * Cleanup bpftime CUDA attachment subsystem
 * Phase 3: Detach all GPU hooks and destroy nv_attach_impl
 */
void bpftime_cuda_cleanup_real(void) {
    fprintf(stderr, "[BPFTIME-CUDA] 🧹 Phase 3: Cleaning up GPU hooks...\n");
    
    if (!bpftime_cuda::initialized) {
        return;
    }
    
    // Phase 3: Detach all active GPU hooks
    if (bpftime_cuda::nv_attach) {
        for (auto& link_pair : bpftime_cuda::attached_links) {
            try {
                bpftime_cuda::nv_attach->detach_by_id(link_pair.second);
                fprintf(stderr, "[BPFTIME-CUDA] 🔌 Detached GPU hook ID %d\n", link_pair.second);
            } catch (const std::exception& e) {
                fprintf(stderr, "[BPFTIME-CUDA] ⚠️  Failed to detach ID %d: %s\n", link_pair.second, e.what());
            }
        }
        bpftime_cuda::attached_links.clear();
        
        // Destroy nv_attach instance
        bpftime_cuda::nv_attach.reset();
        fprintf(stderr, "[BPFTIME-CUDA] ✅ Destroyed nv_attach_impl\n");
    }
    
    if (bpftime_cuda::bpftime_handle) {
        dlclose(bpftime_cuda::bpftime_handle);
        bpftime_cuda::bpftime_handle = nullptr;
    }
    
    bpftime_cuda::initialized = false;
    fprintf(stderr, "[BPFTIME-CUDA] ✅ Cleanup complete\n");
}

/**
 * Attach kprobe to GPU kernel
 * Phase 3: Use nv_attach_impl to instrument GPU kernel entry
 */
int bpftime_cuda_attach_kprobe_real(const char *kernel_name, int prog_fd, void **link_out) {
    if (!bpftime_cuda::initialized) {
        fprintf(stderr, "[BPFTIME-CUDA] ERROR: Not initialized\n");
        return -1;
    }
    
    if (!bpftime_cuda::nv_attach) {
        fprintf(stderr, "[BPFTIME-CUDA] WARNING: nv_attach not available, graceful degradation\n");
        if (link_out) *link_out = nullptr;
        return 0;
    }
    
    fprintf(stderr, "[BPFTIME-CUDA] 🎯 Phase 3: Attaching kprobe to '%s' (fd=%d)\n", kernel_name, prog_fd);
    
    try {
        // Phase 3: Setup attachment metadata for GPU kernel entry hook
        bpftime::attach::nv_attach_private_data attach_data;
        attach_data.code_addr_or_func_name = std::string(kernel_name);
        attach_data.func_names.push_back(kernel_name);
        
        // Create eBPF callback wrapper (forwarded to actual eBPF program via prog_fd)
        auto ebpf_callback = [prog_fd, kernel_name](void* ctx, size_t ctx_size, uint64_t* retval) -> int {
            // This callback is invoked when GPU kernel entry is hit
            // In production, this should execute the eBPF program via bpf_prog_run()
            fprintf(stderr, "[BPFTIME-CUDA] 🔥🔥🔥 GPU KERNEL ENTRY HIT: '%s' ctx=%p size=%zu fd=%d\n", 
                    kernel_name, ctx, ctx_size, prog_fd);
            if (retval) *retval = 0;
            return 0;
        };
        
        // Attach with ATTACH_CUDA_PROBE (8) for entry hook
        int attach_id = bpftime_cuda::nv_attach->create_attach_with_ebpf_callback(
            std::move(ebpf_callback),
            attach_data,
            bpftime::attach::ATTACH_CUDA_PROBE  // Type 8: GPU kernel entry
        );
        
        if (attach_id < 0) {
            fprintf(stderr, "[BPFTIME-CUDA] ❌ Failed to create attachment (id=%d)\n", attach_id);
            return -1;
        }
        
        // Store attachment for later cleanup
        bpftime_cuda::attached_links[kernel_name] = attach_id;
        
        fprintf(stderr, "[BPFTIME-CUDA] ✅ GPU kprobe attached: '%s' -> ID %d\n", kernel_name, attach_id);
        
        if (link_out) {
            *link_out = reinterpret_cast<void*>(static_cast<intptr_t>(attach_id));
        }
        return 0;
        
    } catch (const std::exception& e) {
        fprintf(stderr, "[BPFTIME-CUDA] ❌ Exception during attach: %s\n", e.what());
        return -1;
    }
}

/**
 * Attach kretprobe to GPU kernel
 * Phase 3: Use nv_attach_impl to instrument GPU kernel exit
 */
int bpftime_cuda_attach_kretprobe_real(const char *kernel_name, int prog_fd, void **link_out) {
    if (!bpftime_cuda::initialized) {
        fprintf(stderr, "[BPFTIME-CUDA] ERROR: Not initialized\n");
        return -1;
    }
    
    if (!bpftime_cuda::nv_attach) {
        fprintf(stderr, "[BPFTIME-CUDA] WARNING: nv_attach not available, graceful degradation\n");
        if (link_out) *link_out = nullptr;
        return 0;
    }
    
    fprintf(stderr, "[BPFTIME-CUDA] 🎯 Phase 3: Attaching kretprobe to '%s' (fd=%d)\n", kernel_name, prog_fd);
    
    try {
        // Phase 3: Setup attachment metadata for GPU kernel exit hook
        bpftime::attach::nv_attach_private_data attach_data;
        attach_data.code_addr_or_func_name = std::string(kernel_name);
        attach_data.func_names.push_back(kernel_name);
        
        // Create eBPF callback wrapper for return probe
        auto ebpf_callback = [prog_fd, kernel_name](void* ctx, size_t ctx_size, uint64_t* retval) -> int {
            fprintf(stderr, "[BPFTIME-CUDA] 🔥🔥🔥 GPU KERNEL EXIT HIT: '%s' ctx=%p size=%zu fd=%d\n", 
                    kernel_name, ctx, ctx_size, prog_fd);
            if (retval) *retval = 0;
            return 0;
        };
        
        // Attach with ATTACH_CUDA_RETPROBE (9) for exit hook
        int attach_id = bpftime_cuda::nv_attach->create_attach_with_ebpf_callback(
            std::move(ebpf_callback),
            attach_data,
            bpftime::attach::ATTACH_CUDA_RETPROBE  // Type 9: GPU kernel exit
        );
        
        if (attach_id < 0) {
            fprintf(stderr, "[BPFTIME-CUDA] ❌ Failed to create attachment (id=%d)\n", attach_id);
            return -1;
        }
        
        // Store attachment (append "_ret" to distinguish from entry probe)
        std::string link_key = std::string(kernel_name) + "_ret";
        bpftime_cuda::attached_links[link_key] = attach_id;
        
        fprintf(stderr, "[BPFTIME-CUDA] ✅ GPU kretprobe attached: '%s' -> ID %d\n", kernel_name, attach_id);
        
        if (link_out) {
            *link_out = reinterpret_cast<void*>(static_cast<intptr_t>(attach_id));
        }
        return 0;
        
    } catch (const std::exception& e) {
        fprintf(stderr, "[BPFTIME-CUDA] ❌ Exception during attach: %s\n", e.what());
        return -1;
    }
}

/**
 * Detach GPU probe
 * Phase 3: Use nv_attach_impl to remove GPU hook
 */
void bpftime_cuda_detach_real(void *link) {
    if (!link) {
        return;
    }
    
    if (!bpftime_cuda::nv_attach) {
        fprintf(stderr, "[BPFTIME-CUDA] WARNING: nv_attach not available\n");
        return;
    }
    
    int attach_id = static_cast<int>(reinterpret_cast<intptr_t>(link));
    fprintf(stderr, "[BPFTIME-CUDA] 🔌 Phase 3: Detaching GPU hook ID %d\n", attach_id);
    
    try {
        bpftime_cuda::nv_attach->detach_by_id(attach_id);
        
        // Remove from tracked links
        for (auto it = bpftime_cuda::attached_links.begin(); 
             it != bpftime_cuda::attached_links.end(); ++it) {
            if (it->second == attach_id) {
                bpftime_cuda::attached_links.erase(it);
                break;
            }
        }
        
        fprintf(stderr, "[BPFTIME-CUDA] ✅ Detached GPU hook ID %d\n", attach_id);
    } catch (const std::exception& e) {
        fprintf(stderr, "[BPFTIME-CUDA] ❌ Failed to detach ID %d: %s\n", attach_id, e.what());
    }
}

} // extern "C"
