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

.PHONY: clean $(ALL_TARGETS) $(KERN_CLEAN) $(KERN_INST) check-submodule check-sizes

all: check-submodule $(ALL_TARGETS)
clean: $(KERN_CLEAN)
install: $(KERN_INST)

# Check and initialize libbpf submodule if needed
check-submodule:
	@if [ ! -f $(LIBBPF_SUBMODULE) ]; then \
		echo "Initializing libbpf submodule..."; \
		git submodule update --init --recursive $(LIBBPF_DIR); \
	fi

$(KERN): check-submodule
	$(MAKE) -C $@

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