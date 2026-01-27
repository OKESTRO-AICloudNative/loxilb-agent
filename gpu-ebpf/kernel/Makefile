# SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
#
# GPU Monitor eBPF Makefile
# Builds eBPF programs and userspace library for GPU monitoring
#

# Compiler toolchain
CLANG := $(shell if [ -f /usr/bin/clang-14 ]; then echo clang-14; else echo clang; fi)
LLC := llc
CC ?= gcc
BPFTOOL ?= bpftool
AR ?= ar

# Architecture detection
UNAME := $(shell uname -m)
ARCH := $(shell uname -m | sed 's/x86_64/x86/')
ifeq ($(UNAME), aarch64)
ARCH=arm64
endif

# Directory paths
COMMON_DIR = ../common
LIBBPF_DIR ?= ../libbpf/src

# Output library name
USER_TARGETS_LIB := libgpudp.a

# Source files
BPF_SRC = gpu_mon.c
LIB_SRC = gpu_libdp.c

# DEPRECATED: Old direct-integration approach (now removed)
# - gpu_device_loader.c: Moved to standalone gpu_device_monitor
# - bpftime_cuda_wrapper.cpp: Not needed (no direct linking)
# See: dev-docs/BPFTIME_ARCHITECTURE.md for new architecture

# Object files
BPF_OBJ = $(BPF_SRC:.c=.o)
LIB_OBJ = $(LIB_SRC:.c=.o)
LIB_CXX_OBJ = # No C++ sources currently

# Skeleton header (generated from BPF object)
BPF_SKEL = gpu_mon.skel.h

# libbpf library
OBJECT_LIBBPF = $(LIBBPF_DIR)/libbpf.a

# Include paths
INCLUDES = -I$(LIBBPF_DIR)/build/usr/include -I$(LIBBPF_DIR) -I../headers
BPF_INCLUDES = $(INCLUDES) -I/usr/include/$(shell uname -m)-linux-gnu

# Clang system includes for BPF target
CLANG_BPF_SYS_INCLUDES = $(shell $(CLANG) -v -E - </dev/null 2>&1 \
	| sed -n '/<...> search starts here:/,/End of search list./{ s| \(/.*\)|-idirafter \1|p }')

# Compiler flags
CFLAGS = $(INCLUDES) -Wall -g -O2
LDFLAGS = -L$(LIBBPF_DIR)
LIBS = -lelf -lz

# Note: ENABLE_GPU_DEVICE flag removed
# GPU device monitoring now uses standalone gpu_device_monitor program

BPF_CFLAGS = -target bpf \
	-D__BPF_TRACING__ \
	-D__TARGET_ARCH_$(ARCH) \
	$(BPF_INCLUDES) \
	$(CLANG_BPF_SYS_INCLUDES) \
	$(BPF_CFLAGS_EXTRA) \
	-Wall \
	-Wno-unused-value \
	-Wno-pointer-sign \
	-Wno-compare-distinct-pointer-types \
	-O2 -g

# Default target (simplified - no ENABLE_GPU_DEVICE conditional)
all: llvm-check $(OBJECT_LIBBPF) vmlinux.h $(BPF_OBJ) $(BPF_SKEL) $(USER_TARGETS_LIB)

# Check for required tools
llvm-check:
	@for TOOL in $(CLANG) $(LLC) $(BPFTOOL); do \
		if [ ! $$(command -v $${TOOL} 2>/dev/null) ]; then \
			echo "*** ERROR: Cannot find tool $${TOOL}" ;\
			exit 1; \
		fi; \
	done

# Build libbpf if not present
$(OBJECT_LIBBPF):
	@if [ ! -d $(LIBBPF_DIR) ]; then \
		echo "Error: Need libbpf submodule at $(LIBBPF_DIR)"; \
		echo "Run: git submodule update --init"; \
		exit 1; \
	fi
	@echo "Building libbpf..."
	cd $(LIBBPF_DIR) && $(MAKE) all
	cd $(LIBBPF_DIR) && mkdir -p build && DESTDIR=build $(MAKE) install_headers
	cd $(LIBBPF_DIR) && DESTDIR=build $(MAKE) install

# Generate vmlinux.h from BTF
vmlinux.h:
	@echo "Generating vmlinux.h from BTF..."
	@if [ -f /sys/kernel/btf/vmlinux ]; then \
		$(BPFTOOL) btf dump file /sys/kernel/btf/vmlinux format c > $@; \
	else \
		echo "Warning: /sys/kernel/btf/vmlinux not found, creating empty vmlinux.h"; \
		touch $@; \
	fi

# Compile eBPF program
$(BPF_OBJ): $(BPF_SRC) gpu_kern_cdefs.h vmlinux.h
	@echo "Compiling eBPF program: $<"
	$(CLANG) $(BPF_CFLAGS) -c -o $@ $<

# Compile GPU device eBPF program (if enabled)
$(BPF_DEVICE_OBJ): $(BPF_DEVICE_SRC) gpu_kern_cdefs.h vmlinux.h
	@echo "Compiling GPU device eBPF program: $<"
	$(CLANG) $(BPF_CFLAGS) -c -o $@ $<

# Generate BPF skeleton from object file
$(BPF_SKEL): $(BPF_OBJ)
	@echo "Generating BPF skeleton: $@"
	$(BPFTOOL) gen skeleton $< > $@

# Compile userspace library (depends on skeleton for struct definitions)
$(LIB_OBJ): %.o: %.c gpu_libdp.h $(BPF_SKEL) $(OBJECT_LIBBPF)
	@echo "Compiling userspace library: $<"
	$(CC) $(CFLAGS) -c -o $@ $<

# Compile C++ sources
$(LIB_CXX_OBJ): %.o: %.cpp gpu_libdp.h $(BPF_SKEL) $(OBJECT_LIBBPF)
	@echo "Compiling C++ userspace library: $<"
	$(CXX) $(CXXFLAGS) -c -o $@ $<

# Create static library with libbpf functions included
$(USER_TARGETS_LIB): $(LIB_OBJ) $(OBJECT_LIBBPF)
	@echo "Creating static library: $@"
	@echo "Checking libbpf.a exists: $(OBJECT_LIBBPF)"
	@ls -la $(OBJECT_LIBBPF) || (echo "ERROR: libbpf.a not found at $(OBJECT_LIBBPF)" && exit 1)
	@echo "Extracting libbpf objects and combining with our objects..."
	# Clean any previous temp directory
	rm -rf temp_extract
	mkdir -p temp_extract
	# Extract libbpf objects
	cd temp_extract && $(AR) x ../$(OBJECT_LIBBPF) 2>/dev/null || (echo "ERROR: Failed to extract libbpf.a" && exit 1)
	# Verify extraction worked
	@echo "Extracted objects:" && ls -la temp_extract/ | head -10
	# Create combined static library
	$(AR) rcs $@ $(LIB_OBJ) temp_extract/*.o
	ranlib $@
	# Cleanup
	rm -rf temp_extract
	@echo "Successfully created $@ with embedded libbpf"
	@echo "Verifying static library contains bpf_object__load:"
	@nm $@ 2>/dev/null | grep bpf_object__load | head -3 || echo "WARNING: bpf_object__load not found in static library"

# Install targets
install: $(USER_TARGETS_LIB) $(BPF_OBJ)
	@mkdir -p /opt/loxilb/gpu
	cp $(USER_TARGETS_LIB) /opt/loxilb/gpu/
	cp $(BPF_OBJ) /opt/loxilb/gpu/
	cp gpu_kern_cdefs.h /opt/loxilb/gpu/
	cp gpu_libdp.h /opt/loxilb/gpu/

# Clean build artifacts
clean:
	rm -f $(BPF_OBJ) $(BPF_DEVICE_OBJ) $(LIB_OBJ) $(LIB_CXX_OBJ) $(USER_TARGETS_LIB) $(BPF_SKEL)
	rm -f vmlinux.h
	rm -f *.ll *~

# Deep clean including libbpf
distclean: clean
	@if [ -d $(LIBBPF_DIR) ]; then \
		$(MAKE) -C $(LIBBPF_DIR) clean; \
		rm -rf $(LIBBPF_DIR)/build; \
	fi

.PHONY: all llvm-check install clean distclean
