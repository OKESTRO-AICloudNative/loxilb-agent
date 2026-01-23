# Common Makefile parts for GPU eBPF building with libbpf
# --------------------------------------------------
# SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
#
# Simplified from loxilb-enterprise common.mk for GPU monitoring agent
#

LLC = llc
CLANG := $(shell if [ -f /usr/bin/clang-14 ]; then echo clang-14; else echo clang; fi)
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
COMMON_DIR ?= ../common/
LIBBPF_DIR ?= ../libbpf/src/

# libbpf library
OBJECT_LIBBPF = $(LIBBPF_DIR)/libbpf.a

# Get Clang's default includes for BPF target
CLANG_BPF_SYS_INCLUDES = $(shell $(CLANG) -v -E - </dev/null 2>&1 \
	| sed -n '/<...> search starts here:/,/End of search list./{ s| \(/.*\)|-idirafter \1|p }')

# Compiler flags
CFLAGS ?= -I$(LIBBPF_DIR)/build/usr/include/ -g -Wall -O2
CFLAGS += -I../headers/ -I$(LIBBPF_DIR)/
LDFLAGS ?= -L$(LIBBPF_DIR)

BPF_CFLAGS ?= -I$(LIBBPF_DIR)/build/usr/include/ -I../headers/ -I/usr/include/$(shell uname -m)-linux-gnu
BPF_CFLAGS += -target bpf \
	-D__BPF_TRACING__ \
	-D__TARGET_ARCH_$(ARCH) \
	$(CLANG_BPF_SYS_INCLUDES) \
	-Wall \
	-Wno-unused-value \
	-Wno-pointer-sign \
	-Wno-compare-distinct-pointer-types \
	-O2 -g

# Libraries
LIBS = $(OBJECT_LIBBPF) -lelf -lz

# For build dependency on this file, if it gets updated
COMMON_MK = $(COMMON_DIR)/common.mk

# Tool check
.PHONY: llvm-check clean

llvm-check: $(CLANG) $(LLC)
	@for TOOL in $^ ; do \
		if [ ! $$(command -v $${TOOL} 2>/dev/null) ]; then \
			echo "*** ERROR: Cannot find tool $${TOOL}" ;\
			exit 1; \
		else true; fi; \
	done

# Build libbpf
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

# Generate BPF skeleton
%.skel.h: %.o
	@echo "Generating BPF skeleton: $@"
	$(BPFTOOL) gen skeleton $< > $@

# Clean targets
clean:
	rm -rf $(LIBBPF_DIR)/build
	$(MAKE) -C $(LIBBPF_DIR) clean
	rm -f vmlinux.h
	rm -f *.skel.h
	rm -f *.ll
	rm -f *~
