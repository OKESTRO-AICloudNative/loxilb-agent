# SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
#
# GPU Device Monitor Makefile
# Builds standalone bpftime server for GPU device monitoring
#
# Usage:
#   make                    # Build gpu_device_monitor
#   make clean              # Clean build artifacts
#

# Compiler toolchain
CLANG ?= $(shell command -v clang-17 2>/dev/null || command -v clang-14 2>/dev/null || command -v clang)
CC ?= gcc
BPFTOOL ?= bpftool

# Architecture detection
ARCH := $(shell uname -m | sed 's/x86_64/x86/')

# Directory paths
LIBBPF_DIR ?= ../../3rdparty/bpftime/build/runtime/syscall-server/include
LIBBPF_LIB ?= ../../3rdparty/bpftime/build/runtime/syscall-server
PROGRAMS_DIR = ../programs
OUTPUT_DIR = .output

# Source files
BPF_SRC = $(PROGRAMS_DIR)/gpu_device_trace.bpf.c
BPF_OBJ = $(OUTPUT_DIR)/gpu_device_trace.bpf.o
BPF_SKEL = $(OUTPUT_DIR)/gpu_device_trace.skel.h
MONITOR_SRC = gpu_device_monitor.c
MONITOR_BIN = gpu_device_monitor

# Include paths
INCLUDES = -I$(LIBBPF_DIR) -I$(OUTPUT_DIR) -I../../gpu-ebpf/headers

# Compiler flags
CFLAGS = $(INCLUDES) -Wall -g -O2
LDFLAGS = -L$(LIBBPF_LIB)
LIBS = -lbpf -lelf -lz

# BPF compiler flags
BPF_CFLAGS = -Xlinker --export-dynamic \
	-target bpf \
	-D__BPF_TRACING__ \
	-D__TARGET_ARCH_$(ARCH) \
	$(INCLUDES) \
	-Wall \
	-Wno-unused-value \
	-Wno-pointer-sign \
	-Wno-compare-distinct-pointer-types \
	-O2 -g

# Default target
all: $(OUTPUT_DIR) vmlinux.h $(MONITOR_BIN)

# Create output directory
$(OUTPUT_DIR):
	@mkdir -p $(OUTPUT_DIR)

# Generate or copy vmlinux.h
vmlinux.h: | $(OUTPUT_DIR)
	@echo "Setting up vmlinux.h..."
	@if [ -f ../../3rdparty/bpftime/third_party/vmlinux/x86/vmlinux.h ]; then \
		echo "  Using bpftime bundled vmlinux.h"; \
		cp ../../3rdparty/bpftime/third_party/vmlinux/x86/vmlinux.h $(OUTPUT_DIR)/vmlinux.h; \
	elif [ -f /sys/kernel/btf/vmlinux ]; then \
		echo "  Generating from BTF..."; \
		$(BPFTOOL) btf dump file /sys/kernel/btf/vmlinux format c > $(OUTPUT_DIR)/vmlinux.h; \
	elif [ -f ../kernel/vmlinux.h ]; then \
		echo "  Using kernel directory vmlinux.h"; \
		cp ../kernel/vmlinux.h $(OUTPUT_DIR)/vmlinux.h; \
	else \
		echo "ERROR: vmlinux.h not found. Try one of:"; \
		echo "  1. Generate from BTF: bpftool btf dump file /sys/kernel/btf/vmlinux format c > .output/vmlinux.h"; \
		echo "  2. Run 'make' in ../kernel first to generate vmlinux.h"; \
		echo "  3. Manually download vmlinux.h for your architecture"; \
		exit 1; \
	fi
	@echo "  ✅ vmlinux.h ready at $(OUTPUT_DIR)/vmlinux.h"

# Compile eBPF program (two-step process like bpftime example)
$(OUTPUT_DIR)/gpu_device_trace.tmp.bpf.o: $(BPF_SRC) vmlinux.h | $(OUTPUT_DIR)
	@echo "Compiling eBPF program: $<"
	$(CLANG) $(BPF_CFLAGS) -c $< -o $@

# Post-process BPF object (critical for bpftime compatibility)
$(BPF_OBJ): $(OUTPUT_DIR)/gpu_device_trace.tmp.bpf.o
	@echo "Post-processing BPF object with bpftool..."
	$(BPFTOOL) gen object $@ $<

# Generate skeleton header
$(BPF_SKEL): $(BPF_OBJ)
	@echo "Generating BPF skeleton: $@"
	$(BPFTOOL) gen skeleton $< > $@

# Build monitor binary
$(MONITOR_BIN): $(BPF_SKEL) $(MONITOR_SRC)
	@echo "Building GPU device monitor..."
	$(CC) $(CFLAGS) $(MONITOR_SRC) -o $@ $(LDFLAGS) $(LIBS)
	@echo "✅ Built: $@"

# Clean
clean:
	@echo "Cleaning build artifacts..."
	rm -rf $(OUTPUT_DIR) $(MONITOR_BIN)
	@echo "✅ Clean complete"

# Install (optional)
install: $(MONITOR_BIN)
	@echo "Installing GPU device monitor..."
	install -D -m 755 $(MONITOR_BIN) /usr/local/bin/$(MONITOR_BIN)
	@echo "✅ Installed to /usr/local/bin/$(MONITOR_BIN)"

.PHONY: all clean install
