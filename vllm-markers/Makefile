# vLLM Markers Library Makefile
# Copyright (c) 2024-2026 LoxiLB Authors
# SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)

CC ?= gcc
CFLAGS ?= -Wall -Wextra -O2 -fPIC
LDFLAGS ?= -shared

TARGET = libvllm_markers.so
SOURCES = vllm_markers.c
HEADERS = vllm_markers.h
OBJECTS = $(SOURCES:.c=.o)

PREFIX ?= /usr/local
LIBDIR ?= $(PREFIX)/lib
INCLUDEDIR ?= $(PREFIX)/include

.PHONY: all clean install uninstall test

all: $(TARGET)

$(TARGET): $(OBJECTS)
	$(CC) $(LDFLAGS) -o $@ $^

%.o: %.c $(HEADERS)
	$(CC) $(CFLAGS) -c -o $@ $<

clean:
	rm -f $(TARGET) $(OBJECTS)

install: $(TARGET)
	install -d $(DESTDIR)$(LIBDIR)
	install -m 755 $(TARGET) $(DESTDIR)$(LIBDIR)/
	install -d $(DESTDIR)$(INCLUDEDIR)
	install -m 644 $(HEADERS) $(DESTDIR)$(INCLUDEDIR)/
	ldconfig || true

uninstall:
	rm -f $(DESTDIR)$(LIBDIR)/$(TARGET)
	rm -f $(DESTDIR)$(INCLUDEDIR)/vllm_markers.h
	ldconfig || true

# Simple test to verify library loads and functions exist
test: $(TARGET)
	@echo "Testing library symbols..."
	nm -D $(TARGET) | grep vllm_mark_hello && echo "OK: vllm_mark_hello found"
	nm -D $(TARGET) | grep vllm_markers_init && echo "OK: vllm_markers_init found"
	nm -D $(TARGET) | grep vllm_mark_prefill_start && echo "OK: vllm_mark_prefill_start found"
	nm -D $(TARGET) | grep vllm_mark_decode_start && echo "OK: vllm_mark_decode_start found"
	@echo "All symbol tests passed!"

# Verify no unwanted dependencies
check-deps: $(TARGET)
	@echo "Checking library dependencies..."
	ldd $(TARGET) | grep -v "linux-vdso\|ld-linux\|libc.so" || echo "OK: No extra dependencies"
