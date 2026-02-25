# SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
# GPU eBPF subsystem Makefile

# Detect OS
OS := $(shell uname -s)

# Build both GPU monitoring (kernel*) and common probe (programs)
KERN = $(wildcard kernel*)
PROGRAMS = programs

# On macOS, skip kernel module (requires LLC, only needed on Linux)
ifeq ($(OS),Darwin)
	ALL_TARGETS = $(PROGRAMS)
	KERN_CLEAN = $(PROGRAMS)_clean
else
	ALL_TARGETS = $(KERN) $(PROGRAMS)
	KERN_CLEAN = $(addsuffix _clean,$(KERN)) $(PROGRAMS)_clean
endif
KERN_INST = $(addsuffix _install,$(KERN))

kerninstalldir = $(shell pwd)/gpu-ebpf-kern
export kerninstalldir

# libbpf submodule setup
LIBBPF_DIR = libbpf
LIBBPF_SUBMODULE = $(LIBBPF_DIR)/.git

# bpftime setup for GPU kernel instrumentation
BPFTIME_DIR = ../3rdparty/bpftime
BPFTIME_INSTALL = $(BPFTIME_DIR)/install
BPFTIME_USER_DIR = $(HOME)/.bpftime
BPFTIME_LIB = $(BPFTIME_INSTALL)/lib/libbpftime-runtime.so
BPFTIME_USER_LIB = $(BPFTIME_USER_DIR)/libbpftime-agent.so

# Determine actual bpftime location
BPFTIME_ACTUAL_DIR = $(shell [ -f $(BPFTIME_USER_LIB) ] && echo "$(BPFTIME_USER_DIR)" || echo "$(BPFTIME_INSTALL)")
BPFTIME_ACTUAL_INCLUDE = $(shell [ -f $(BPFTIME_USER_LIB) ] && echo "$(BPFTIME_USER_DIR)/include" || echo "$(BPFTIME_INSTALL)/include")
BPFTIME_ACTUAL_LIB = $(shell [ -f $(BPFTIME_USER_LIB) ] && echo "$(BPFTIME_USER_DIR)" || echo "$(BPFTIME_INSTALL)/lib")

# Enable GPU device monitoring (requires bpftime)
ENABLE_GPU_DEVICE ?= 0

.PHONY: clean $(ALL_TARGETS) $(KERN_CLEAN) $(KERN_INST) check-submodule check-bpftime check-sizes

all: check-submodule $(ALL_TARGETS)
clean: $(KERN_CLEAN)
install: $(KERN_INST)

# Check and initialize libbpf submodule if needed
check-submodule:
	@if [ ! -f $(LIBBPF_SUBMODULE) ]; then \
		echo "Initializing libbpf submodule..."; \
		git submodule update --init --recursive $(LIBBPF_DIR); \
	fi

# Check bpftime installation for GPU device monitoring
check-bpftime:
	@if [ "$(OS)" = "Darwin" ]; then \
		echo "ℹ️  Building on macOS - skipping GPU kernel module (build on Ubuntu 22.04 for deployment)"; \
	elif [ "$(ENABLE_GPU_DEVICE)" = "1" ]; then \
		if [ -f $(BPFTIME_USER_LIB) ]; then \
			echo "bpftime found at $(BPFTIME_USER_DIR)"; \
			echo "GPU device monitoring: ENABLED"; \
		elif [ -f $(BPFTIME_LIB) ]; then \
			echo "bpftime found at $(BPFTIME_INSTALL)"; \
			echo "GPU device monitoring: ENABLED"; \
		else \
			echo "ERROR: bpftime not found. Run: ./scripts/setup_bpftime.sh"; \
			exit 1; \
		fi; \
	else \
		echo "GPU device monitoring: DISABLED (set ENABLE_GPU_DEVICE=1 to enable)"; \
	fi

$(KERN): check-submodule check-bpftime
	$(MAKE) -C $@ ENABLE_GPU_DEVICE=$(ENABLE_GPU_DEVICE) \
		BPFTIME_INCLUDE=$(BPFTIME_ACTUAL_INCLUDE) \
		BPFTIME_LIB=$(BPFTIME_ACTUAL_LIB)

# Build common probe programs (Tier 1)
$(PROGRAMS): check-submodule
	$(MAKE) -C $@

$(KERN_CLEAN):
	$(MAKE) -C $(subst _clean,,$@) clean

$(KERN_INST):
	@sudo rm -fr $(kerninstalldir)
	@mkdir -p $(kerninstalldir)
	@echo dp-release path : $(kerninstalldir)
	$(MAKE) -C $(subst _install,,$@) install

# Verify BPF struct sizes match Go constants
check-sizes:
	gcc -I headers/ utils/check_sizes.c -o /tmp/check_sizes && /tmp/check_sizes

# Clean including libbpf
distclean: clean
	@if [ -d $(LIBBPF_DIR) ]; then \
		echo "Cleaning libbpf..."; \
		git submodule deinit -f $(LIBBPF_DIR) || true; \
	fi