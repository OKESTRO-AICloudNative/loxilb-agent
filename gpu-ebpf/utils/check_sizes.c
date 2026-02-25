/*
 * check_sizes.c: Verify BPF struct sizes and payload offsets
 * Copyright (c) 2024-2026 LoxiLB Authors
 *
 * SPDX-License-Identifier: (GPL-2.0 OR BSD-2-Clause)
 *
 * Usage:  gcc -I headers/ utils/check_sizes.c -o /tmp/check_sizes && /tmp/check_sizes
 *
 * Prints sizeof(ai_event_header) and offsetof(ai_framework_event, payload)
 * so the Go constant aiEventHeaderSize can be cross-checked at build time.
 */

#include <stdio.h>
#include <stddef.h>
#include "ai_framework_common.bpf.h"

int main(void)
{
    printf("sizeof(struct ai_event_header)             = %zu\n",
           sizeof(struct ai_event_header));
    printf("offsetof(ai_framework_event, raw)          = %zu\n",
           offsetof(struct ai_framework_event, raw));
    printf("offsetof(ai_framework_event, request_arrive) = %zu\n",
           offsetof(struct ai_framework_event, request_arrive));
    printf("sizeof(struct ai_framework_event)           = %zu\n",
           sizeof(struct ai_framework_event));
    return 0;
}
