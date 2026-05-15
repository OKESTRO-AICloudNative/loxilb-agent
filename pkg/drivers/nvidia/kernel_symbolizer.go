//go:build linux

/*
 * Copyright (c) 2024-2026 loxilb-io
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at:
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

// Phase 7 PLUG-05 Plan B (D-04 / D-13 / RESEARCH §Landmine 12) — relocated
// from pkg/gpumon/kernel_symbolizer.go. package rename gpumon -> nvidia.
// kernel_symbolizer.go + kernel_topk_lru.go are NVIDIA-specific Phase 2.1
// METRICS-01 helpers; they move alongside the CUDA uprobe surface they serve.
package nvidia

import (
	"bufio"
	"container/list"
	"debug/elf"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/ianlancetaylor/demangle"
)

// kernelSymbolizer tracks per-PID func_ptr -> demangled kernel name.
// Designed as "async populate, cheap Resolve" — Plan 04's GetKernelMetrics calls
// Resolve on the scrape tick; misses return a placeholder and enqueue an async
// population. Cache is keyed (pid, funcPtr) per RESEARCH §Pitfall 4 to
// prevent ASLR-induced aliasing across processes.
//
// Per-PID entries are bounded to maxPerPID (default 4*topK = 512 with K=128,
// §Pitfall 7) using an LRU intrusive list; on PID exit, Forget(pid) drops
// the entire subtable (§Pitfall 5).
type kernelSymbolizer struct {
	mu        sync.RWMutex
	cache     map[uint32]*pidSymCache // pid -> per-pid cache
	maxPerPID int                     // soft bound per PID; default 512 (4 * default K=128)
}

// pidSymCache holds the per-PID func_ptr -> demangled name entries plus
// the intrusive LRU list used to enforce maxPerPID.
type pidSymCache struct {
	entries map[uint64]*list.Element // funcPtr -> LRU element carrying (funcPtr, name)
	lru     *list.List               // front = most recent; back = oldest
}

// symCacheEntry is the value type carried by each list.Element in pidSymCache.lru.
type symCacheEntry struct {
	funcPtr uint64
	name    string
}

// newKernelSymbolizer constructs a kernelSymbolizer with the given per-PID
// soft bound. A non-positive value is replaced with the default 512.
func newKernelSymbolizer(maxPerPID int) *kernelSymbolizer {
	if maxPerPID <= 0 {
		maxPerPID = 512
	}
	return &kernelSymbolizer{
		cache:     make(map[uint32]*pidSymCache),
		maxPerPID: maxPerPID,
	}
}

// Resolve returns the demangled kernel name for (pid, funcPtr) if cached.
// Callers receive (name, true) on hit; on miss they should use the placeholder
// "kernel_0x<hex>" and call Populate asynchronously.
func (s *kernelSymbolizer) Resolve(pid uint32, funcPtr uint64) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.cache[pid]
	if !ok {
		return "", false
	}
	el, ok := p.entries[funcPtr]
	if !ok {
		return "", false
	}
	return el.Value.(symCacheEntry).name, true
}

// errJITMapping is returned by findModuleForAddr when the address falls inside
// an anonymous executable mapping — i.e., a JIT-compiled / runtime-generated
// kernel (PyTorch Inductor, vLLM CUDA graph capture, torch.compile). These
// mappings have no ELF backing and thus no resolvable symbol; the symbolizer
// switches to a "<jit:0x...>" cache entry rather than churning the placeholder
// "kernel_0x..." forever. F-04 fix (Phase 8 testbed).
var errJITMapping = errors.New("anonymous executable mapping (JIT-compiled kernel)")

// Populate synchronously resolves (pid, funcPtr) via /proc/<pid>/maps + debug/elf
// + demangle. Stores result on success; silently returns on most errors (caller
// will retry next scrape with placeholder label).
//
// Designed to be called from a separate goroutine on cache miss; the function
// body does NOT hold s.mu while doing IO. Short critical section only for the
// final cache write.
//
// F-04 fix: when the address resolves to an anonymous executable mapping (no
// ELF backing), the symbolizer caches "<jit:0x<hex>>" instead of leaving the
// caller stuck on the kernel_0x<hex> placeholder. This makes JIT-compiled
// kernels distinguishable from "not-yet-resolved" kernels in Prometheus
// labels — vLLM/torch.compile produce many of these.
func (s *kernelSymbolizer) Populate(pid uint32, funcPtr uint64) {
	modulePath, fileOffset, err := findModuleForAddr(pid, funcPtr)
	if err != nil {
		if errors.Is(err, errJITMapping) {
			// JIT mapping → cache "<jit:0x<hex>>" so subsequent Resolve() hits
			// give the metric a stable, semantically-clear label.
			s.cacheName(pid, funcPtr, fmt.Sprintf("<jit:0x%x>", funcPtr))
			return
		}
		slog.Debug("symbolizer: findModuleForAddr failed",
			"pid", pid,
			"func_ptr", fmt.Sprintf("0x%x", funcPtr),
			"err", err)
		return
	}
	mangled, err := lookupSymbol(modulePath, fileOffset)
	if err != nil || mangled == "" {
		slog.Debug("symbolizer: lookupSymbol miss",
			"pid", pid,
			"module", modulePath,
			"offset", fileOffset,
			"err", err)
		return
	}
	demangled := demangle.Filter(mangled) // Pure Go; returns input on parse failure.
	s.cacheName(pid, funcPtr, demangled)
}

// cacheName stores name as the resolved symbol for (pid, funcPtr), respecting
// the per-pid LRU bound. Extracted from Populate so both the symbol-resolved
// path and the JIT-fallback path share identical cache semantics. Holds s.mu
// only for the cache write.
func (s *kernelSymbolizer) cacheName(pid uint32, funcPtr uint64, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.cache[pid]
	if !ok {
		p = &pidSymCache{
			entries: make(map[uint64]*list.Element),
			lru:     list.New(),
		}
		s.cache[pid] = p
	}
	// Idempotent: if already present, bump recency and return.
	if el, ok := p.entries[funcPtr]; ok {
		p.lru.MoveToFront(el)
		return
	}
	// Insert new; evict oldest if over bound.
	el := p.lru.PushFront(symCacheEntry{funcPtr: funcPtr, name: name})
	p.entries[funcPtr] = el
	for p.lru.Len() > s.maxPerPID {
		back := p.lru.Back()
		if back == nil {
			break
		}
		ent := back.Value.(symCacheEntry)
		delete(p.entries, ent.funcPtr)
		p.lru.Remove(back)
	}
}

// Forget drops all cache entries for pid. Called from cuda_uprobe.go's
// CUDAEventProcessExit handler (wired in Plan 04) to mitigate §Pitfall 5
// (PID reuse after process exit).
func (s *kernelSymbolizer) Forget(pid uint32) {
	s.mu.Lock()
	delete(s.cache, pid)
	s.mu.Unlock()
}

// placeholderName returns the label to use when Resolve misses. Stable across
// retries so Prometheus doesn't see label churn during the first few scrapes
// of a new PID.
func placeholderName(funcPtr uint64) string {
	return fmt.Sprintf("kernel_0x%x", funcPtr)
}

// findModuleForAddr parses /proc/<pid>/maps to find the module containing
// funcPtr and returns (modulePath, fileOffset). Adapted from cuda_uprobe.go:964
// with logic extended to compute ELF file offset from the map entry.
//
// /proc/<pid>/maps line format:
//
//	startaddr-endaddr perms offset dev inode pathname
//
// ELF file offset = funcPtr - startaddr + offset_field
func findModuleForAddr(pid uint32, funcPtr uint64) (string, uint64, error) {
	path := fmt.Sprintf("/proc/%d/maps", pid)
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		fields := strings.Fields(line)
		// /proc/<pid>/maps has at least 5 whitespace-separated columns
		// (start-end perms offset dev inode), and an OPTIONAL 6th pathname
		// column. Anonymous mappings have no 6th column OR a pseudo-path like
		// "[anon:...]" / "[heap]". We need to evaluate ANY 5+ column line for
		// the address match, then determine ELF vs JIT after.
		if len(fields) < 5 {
			continue
		}
		// fields[1] (perms) must contain 'x' — only executable segments
		if !strings.Contains(fields[1], "x") {
			continue
		}
		// fields[0] = "startaddr-endaddr" in hex
		dash := strings.IndexByte(fields[0], '-')
		if dash < 0 {
			continue
		}
		startStr, endStr := fields[0][:dash], fields[0][dash+1:]
		start, err1 := strconv.ParseUint(startStr, 16, 64)
		end, err2 := strconv.ParseUint(endStr, 16, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		if funcPtr < start || funcPtr >= end {
			continue
		}
		// Address hit. F-04 fix (Phase 8 testbed): if the mapping has no
		// pathname (5 columns) or a pseudo-pathname starting with "[", it's
		// anonymous — JIT-compiled code (PyTorch Inductor, vLLM CUDA graph
		// capture). No ELF backing exists to resolve via lookupSymbol; signal
		// the caller to cache "<jit:0x<hex>>" instead.
		if len(fields) < 6 || strings.HasPrefix(fields[5], "[") {
			return "", 0, errJITMapping
		}
		// fields[2] = map file-offset in hex
		mapOff, err := strconv.ParseUint(fields[2], 16, 64)
		if err != nil {
			continue
		}
		fileOffset := funcPtr - start + mapOff
		return fields[5], fileOffset, nil
	}
	if err := sc.Err(); err != nil {
		return "", 0, err
	}
	return "", 0, fmt.Errorf("no executable mapping contains 0x%x for pid %d", funcPtr, pid)
}

// lookupSymbol opens an ELF module and returns the mangled name of the symbol
// covering fileOffset. Searches dynamic symbols first (.dynsym, always present)
// then falls back to static symbols (.symtab, may be stripped).
func lookupSymbol(modulePath string, fileOffset uint64) (string, error) {
	f, err := elf.Open(modulePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	match := func(syms []elf.Symbol) (string, bool) {
		for _, s := range syms {
			if s.Size == 0 {
				continue
			}
			if fileOffset >= s.Value && fileOffset < s.Value+s.Size {
				return s.Name, true
			}
		}
		return "", false
	}

	if dyn, err := f.DynamicSymbols(); err == nil {
		if name, ok := match(dyn); ok {
			return name, nil
		}
	}
	if stat, err := f.Symbols(); err == nil {
		if name, ok := match(stat); ok {
			return name, nil
		}
	}
	return "", nil
}
