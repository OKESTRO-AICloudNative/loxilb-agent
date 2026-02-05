# Makefile for AI Framework Markers
# Copyright (c) 2024-2026 LoxiLB Authors
#
# Builds all framework marker libraries

.PHONY: all clean install uninstall vllm

# Default: build all frameworks
all: vllm

# vLLM markers
vllm:
	$(MAKE) -C vllm

# Clean all
clean:
	$(MAKE) -C vllm clean
	rm -f common/*.o

# Install all
install:
	$(MAKE) -C vllm install

# Uninstall all
uninstall:
	$(MAKE) -C vllm uninstall

# Future frameworks (templates)
# tfserving:
# 	$(MAKE) -C tensorflow-serving
#
# torchserve:
# 	$(MAKE) -C torchserve
#
# triton:
# 	$(MAKE) -C triton
