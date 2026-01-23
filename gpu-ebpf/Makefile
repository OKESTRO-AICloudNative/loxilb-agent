# SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)

# GPU eBPF subsystem Makefile

KERN = $(wildcard kernel*)
KERN_CLEAN = $(addsuffix _clean,$(KERN))
KERN_INST = $(addsuffix _install,$(KERN))

kerninstalldir = $(shell pwd)/gpu-ebpf-kern
export kerninstalldir

# libbpf submodule setup
LIBBPF_DIR = libbpf
LIBBPF_SUBMODULE = $(LIBBPF_DIR)/.git

.PHONY: clean $(KERN) $(KERN_CLEAN) $(KERN_INST) check-submodule

all: check-submodule $(KERN)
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

$(KERN_CLEAN):
	$(MAKE) -C $(subst _clean,,$@) clean

$(KERN_INST):
	@sudo rm -fr $(kerninstalldir)
	@mkdir -p $(kerninstalldir)
	@echo dp-release path : $(kerninstalldir)
	$(MAKE) -C $(subst _install,,$@) install

# Clean including libbpf
distclean: clean
	@if [ -d $(LIBBPF_DIR) ]; then \
		echo "Cleaning libbpf..."; \
		git submodule deinit -f $(LIBBPF_DIR) || true; \
	fi