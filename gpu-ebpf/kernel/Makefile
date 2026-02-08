# SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
#
# GPU Monitor eBPF Makefile
# Builds eBPF programs and userspace library for GPU monitoring
#

# Compiler toolchain
# Try versioned tools first (clang-17, llc-17), then fall back to generic names
CLANG := $(shell command -v clang-17 2>/dev/null || command -v clang-14 2>/dev/null || command -v clang || echo clang)
LLC := $(shell command -v llc-17 2>/dev/null || command -v llc-14 2>/dev/null || command -v llc || echo llc)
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
LIB_SRC = gpu_libdp.c

# DEPRECATED: Old direct-integration approach (now removed)
# - gpu_device_loader.c: Moved to standalone gpu_device_monitor
# - bpftime_cuda_wrapper.cpp: Not needed (no direct linking)
# See: dev-docs/BPFTIME_ARCHITECTURE.md for new architecture

# Object files
BPF_OBJ = $(BPF_SRC:.c=.o)
LIB_OBJ = $(LIB_SRC:.c=.o)
LIB_CXX_OBJ = # No C++ sources currently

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

# Default target - only build userspace library
all: llvm-check $(OBJECT_LIBBPF) $(USER_TARGETS_LIB)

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

# Compile userspace library
$(LIB_OBJ): %.o: %.c gpu_libdp.h $(OBJECT_LIBBPF)
	@echo "Compiling userspace library: $<"
	$(CC) $(CFLAGS) -c -o $@ $<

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
	cp gpu_libdp.h /opt/loxilb/gpu/

# Clean build artifacts
clean:
	rm -f $(LIB_OBJ) $(USER_TARGETS_LIB)
	rm -f *.ll *~

# Deep clean including libbpf
distclean: clean
	@if [ -d $(LIBBPF_DIR) ]; then \
		$(MAKE) -C $(LIBBPF_DIR) clean; \
		rm -rf $(LIBBPF_DIR)/build; \
	fi

.PHONY: all llvm-check install clean distclean
