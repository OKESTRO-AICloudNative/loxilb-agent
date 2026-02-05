# Makefile for vLLM Marker Library
# Copyright (c) 2024-2026 LoxiLB Authors
#
# Builds libvllm_markers.so for eBPF uprobe attachment

include ../common/Makefile.common

# Library name
LIB_NAME = vllm_markers
LIB_SO = lib$(LIB_NAME).so
LIB_VERSION = 1.1.0

# Source files
SRCS = vllm_markers.c
OBJS = $(SRCS:.c=.o)

# Additional flags
CFLAGS += -DVLLM_MARKERS_VERSION=\"$(LIB_VERSION)\"

.PHONY: all clean install uninstall test

all: $(LIB_SO)

$(LIB_SO): $(OBJS) $(COMMON_OBJS)
	$(CC) $(LDFLAGS) -o $@ $^

%.o: %.c
	$(CC) $(CFLAGS) -c -o $@ $<

clean: clean-common
	rm -f $(OBJS) $(LIB_SO)

install: $(LIB_SO) install-headers
	install -d $(DESTDIR)$(LIBDIR)
	install -m 755 $(LIB_SO) $(DESTDIR)$(LIBDIR)/
	install -d $(DESTDIR)$(INCLUDEDIR)/vllm
	install -m 644 vllm_markers.h $(DESTDIR)$(INCLUDEDIR)/vllm/
	ldconfig 2>/dev/null || true

uninstall:
	rm -f $(DESTDIR)$(LIBDIR)/$(LIB_SO)
	rm -f $(DESTDIR)$(INCLUDEDIR)/vllm/vllm_markers.h
	rmdir $(DESTDIR)$(INCLUDEDIR)/vllm 2>/dev/null || true
	ldconfig 2>/dev/null || true

test: $(LIB_SO)
	@echo "Testing library loading..."
	LD_LIBRARY_PATH=. python3 test_hello.py

# Development helpers
.PHONY: symbols check-symbols

symbols: $(LIB_SO)
	nm -D $(LIB_SO) | grep vllm_mark

check-symbols: $(LIB_SO)
	@echo "Checking for required symbols..."
	@nm -D $(LIB_SO) | grep -q vllm_mark_hello && echo "  ✓ vllm_mark_hello" || echo "  ✗ vllm_mark_hello missing"
	@nm -D $(LIB_SO) | grep -q vllm_mark_schedule_start && echo "  ✓ vllm_mark_schedule_start" || echo "  ✗ vllm_mark_schedule_start missing"
	@nm -D $(LIB_SO) | grep -q vllm_mark_prefill_start && echo "  ✓ vllm_mark_prefill_start" || echo "  ✗ vllm_mark_prefill_start missing"
	@nm -D $(LIB_SO) | grep -q vllm_mark_decode_start && echo "  ✓ vllm_mark_decode_start" || echo "  ✗ vllm_mark_decode_start missing"
