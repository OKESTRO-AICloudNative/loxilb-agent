# SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
#
# GPU Device-Side eBPF Programs Makefile
# Compiles kernel-space eBPF programs for GPU/network/vLLM instrumentation
#

# Compiler toolchain
CLANG := $(shell if [ -f /usr/bin/clang-14 ]; then echo clang-14; else echo clang; fi)
LLVM_STRIP ?= llvm-strip
BPFTOOL ?= bpftool

# Architecture detection
UNAME := $(shell uname -m)
ARCH := $(shell uname -m | sed 's/x86_64/x86/')
ifeq ($(UNAME), aarch64)
ARCH=arm64
endif

# Directory paths
LIBBPF_DIR ?= ../libbpf/src
KERNEL_DIR ?= ../kernel
LOXILB_EBPF_DIR ?= ../../3rdparty/loxilb-enterprise/loxilb-ebpf/kernel

# Source and target files
BPF_SOURCES := $(wildcard *.bpf.c)
BPF_OBJECTS := $(BPF_SOURCES:.bpf.c=.o)

# Include paths
INCLUDES = -I$(LIBBPF_DIR)/build/usr/include \
           -I$(LIBBPF_DIR) \
           -I../headers \
           -I$(KERNEL_DIR) \
           -I$(LOXILB_EBPF_DIR) \
           -I/usr/include/$(shell uname -m)-linux-gnu

# Clang system includes for BPF target
CLANG_BPF_SYS_INCLUDES = $(shell $(CLANG) -v -E - </dev/null 2>&1 \
	| sed -n '/<...> search starts here:/,/End of search list./{ s| \(/.*\)|-idirafter \1|p }')

# BPF compiler flags
BPF_CFLAGS = -target bpf \
	-D__BPF_TRACING__ \
	-D__TARGET_ARCH_$(ARCH) \
	$(INCLUDES) \
	$(CLANG_BPF_SYS_INCLUDES) \
	-Wall \
	-Wno-unused-value \
	-Wno-pointer-sign \
	-Wno-compare-distinct-pointer-types \
	-Wno-gnu-variable-sized-type-not-at-end \
	-Wno-address-of-packed-member \
	-Wno-tautological-compare \
	-Wno-unknown-warning-option \
	-O2 -g

# Default target
all: llvm-check vmlinux.h $(BPF_OBJECTS)

# Check for required tools
llvm-check:
	@for TOOL in $(CLANG) $(LLVM_STRIP); do \
		if [ ! $$(command -v $${TOOL} 2>/dev/null) ]; then \
			echo "*** ERROR: Cannot find tool $${TOOL}" ;\
			echo "Install with: sudo apt-get install clang llvm" ;\
			exit 1; \
		fi; \
	done

# Generate vmlinux.h from BTF (shared with kernel directory)
vmlinux.h:
	@if [ -f $(KERNEL_DIR)/vmlinux.h ]; then \
		echo "Using existing vmlinux.h from $(KERNEL_DIR)"; \
		cp $(KERNEL_DIR)/vmlinux.h .; \
	elif [ -f /sys/kernel/btf/vmlinux ]; then \
		echo "Generating vmlinux.h from BTF..."; \
		$(BPFTOOL) btf dump file /sys/kernel/btf/vmlinux format c > $@; \
	else \
		echo "Warning: /sys/kernel/btf/vmlinux not found"; \
		echo "Creating minimal vmlinux.h (some features may not work)"; \
		{ \
		echo "/* Minimal vmlinux.h for GPU device tracing */"; \
		echo "#ifndef __VMLINUX_H__"; \
		echo "#define __VMLINUX_H__"; \
		echo "typedef unsigned char __u8;"; \
		echo "typedef unsigned short __u16;"; \
		echo "typedef unsigned int __u32;"; \
		echo "typedef unsigned long long __u64;"; \
		echo "typedef signed char __s8;"; \
		echo "typedef short __s16;"; \
		echo "typedef int __s32;"; \
		echo "typedef long long __s64;"; \
		echo "typedef __u8  u8;"; \
		echo "typedef __u16 u16;"; \
		echo "typedef __u32 u32;"; \
		echo "typedef __u64 u64;"; \
		echo "typedef __s8  s8;"; \
		echo "typedef __s16 s16;"; \
		echo "typedef __s32 s32;"; \
		echo "typedef __s64 s64;"; \
		echo "typedef int pid_t;"; \
		echo "typedef unsigned int uid_t;"; \
		echo "typedef unsigned int gid_t;"; \
		echo "#endif /* __VMLINUX_H__ */"; \
		} > $@; \
	fi

# Compile eBPF programs
%.o: %.bpf.c vmlinux.h
	@echo "Compiling GPU device eBPF program: $<"
	$(CLANG) $(BPF_CFLAGS) -c $< -o $@
	@if [ -x "$(LLVM_STRIP)" ]; then \
		echo "Stripping debug info from: $@"; \
		$(LLVM_STRIP) -g $@; \
	fi

# Verify BPF object
verify: $(BPF_OBJECTS)
	@echo "Verifying eBPF objects..."
	@for obj in $(BPF_OBJECTS); do \
		echo "Checking $$obj:"; \
		file $$obj; \
		readelf -h $$obj 2>/dev/null || echo "  (readelf not available)"; \
	done

# Install to system location
install: $(BPF_OBJECTS)
	@echo "Installing GPU device eBPF programs..."
	@mkdir -p /opt/loxilb/gpu/programs
	cp $(BPF_OBJECTS) /opt/loxilb/gpu/programs/
	@echo "Installed to: /opt/loxilb/gpu/programs/"

# Clean build artifacts
clean:
	rm -f $(BPF_OBJECTS)
	rm -f vmlinux.h
	rm -f *.ll *~

# Help target
help:
	@echo "GPU Device eBPF Programs Makefile"
	@echo ""
	@echo "Targets:"
	@echo "  all       - Build all eBPF programs (default)"
	@echo "  verify    - Verify compiled eBPF objects"
	@echo "  install   - Install to /opt/loxilb/gpu/programs/"
	@echo "  clean     - Remove build artifacts"
	@echo "  help      - Show this help message"
	@echo ""
	@echo "Source files:"
	@echo "  $(BPF_SOURCES)"
	@echo ""
	@echo "Output files:"
	@echo "  $(BPF_OBJECTS)"

.PHONY: all llvm-check verify install clean help
