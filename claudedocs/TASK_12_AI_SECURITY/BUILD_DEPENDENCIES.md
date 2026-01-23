# Build Dependencies for Phase 2.2

## Required Library: json-c

Phase 2.2 custom pattern recognition requires the **json-c** library for parsing configuration files.

### Installation

#### Ubuntu/Debian
```bash
sudo apt-get update
sudo apt-get install -y libjson-c-dev
```

#### RHEL/CentOS/Rocky Linux
```bash
sudo yum install -y json-c-devel
```

#### Alpine Linux
```bash
sudo apk add json-c-dev
```

#### macOS (Homebrew)
```bash
brew install json-c
```

### Build System Integration

The Makefile should include the json-c library:

**For C compilation**:
```makefile
CFLAGS += $(shell pkg-config --cflags json-c)
LDFLAGS += $(shell pkg-config --libs json-c)
```

Or directly:
```makefile
CFLAGS += -I/usr/include/json-c
LDFLAGS += -ljson-c
```

### Verification

Check if json-c is installed:
```bash
# Check library
pkg-config --modversion json-c

# Check header
ls -la /usr/include/json-c/json.h

# Check shared library
ldconfig -p | grep json-c
```

**Expected output**:
```
0.16-1
-rw-r--r-- 1 root root 12345 ... /usr/include/json-c/json.h
libjson-c.so.5 (libc6,x86-64) => /usr/lib/x86_64-linux-gnu/libjson-c.so.5
```

### Docker Build

If building in Docker, add to Dockerfile:
```dockerfile
FROM ubuntu:22.04

# Install dependencies
RUN apt-get update && apt-get install -y \
    build-essential \
    libjson-c-dev \
    && rm -rf /var/lib/apt/lists/*

# Continue with build...
```

### Compilation Test

Test compilation of presidio_config.c:
```bash
cd loxilb-ebpf/common
gcc -c presidio_config.c -I. $(pkg-config --cflags json-c) -o presidio_config.o
```

**Expected**: No errors (IDE warnings about missing headers can be ignored).

### IDE Configuration (VSCode)

If you see red squiggles in VSCode, add to `.vscode/c_cpp_properties.json`:
```json
{
  "configurations": [
    {
      "name": "Linux",
      "includePath": [
        "${workspaceFolder}/**",
        "/usr/include/json-c"
      ],
      "defines": [],
      "compilerPath": "/usr/bin/gcc",
      "cStandard": "c11"
    }
  ]
}
```

### Fallback (If json-c Not Available)

If json-c cannot be installed, you can temporarily disable JSON parsing:

1. **Comment out the include**:
   ```c
   // #include <json-c/json.h>  // Temporarily disabled
   ```

2. **Replace parsing code** with stub:
   ```c
   log_info("[Presidio-Registry] JSON parsing disabled (json-c not available)");
   log_info("[Presidio-Registry] Manual registration required via C API");
   free(json_content);
   return 0;
   ```

**Note**: This will revert to the TODO state. Custom patterns must be registered programmatically.

## Summary

- **Required**: libjson-c-dev (Ubuntu) or json-c-devel (RHEL)
- **Compile flag**: `-ljson-c`
- **Header**: `#include <json-c/json.h>`
- **Version**: >= 0.13 (tested with 0.16)

The implementation is production-ready once json-c is installed on the build system.
