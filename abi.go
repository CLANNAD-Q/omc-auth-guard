//go:build cshared

package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef struct { void *ptr; size_t len; } cpa_buffer;
typedef int (*host_call)(void *, const char *, const uint8_t *, size_t, cpa_buffer *);
typedef void (*buffer_free)(void *, size_t);
typedef struct {
    uint32_t abi_version;
    void *ctx;
    host_call call;
    buffer_free free_buffer;
} cpa_host;
typedef struct {
    uint32_t abi_version;
    int (*call)(char *, uint8_t *, size_t, cpa_buffer *);
    buffer_free free_buffer;
    void (*shutdown)(void);
} cpa_plugin;

extern int guardCall(char *, uint8_t *, size_t, cpa_buffer *);
extern void guardFree(void *, size_t);
extern void guardShutdown(void);

static int register_plugin(cpa_host *host, cpa_plugin *plugin) {
    if (!host || !plugin || host->abi_version != 1 || !host->call || !host->free_buffer) return 1;
    plugin->abi_version = 1;
    plugin->call = guardCall;
    plugin->free_buffer = guardFree;
    plugin->shutdown = guardShutdown;
    return 0;
}
*/
import "C"

import (
	"sync/atomic"
	"unsafe"
)

const maxRPC = 8 << 20

var native atomic.Pointer[service]

//export cliproxy_plugin_init
func cliproxy_plugin_init(host *C.cpa_host, plugin *C.cpa_plugin) C.int {
	if status := C.register_plugin(host, plugin); status != 0 {
		return status
	}
	native.Store(newService())
	return 0
}

//export guardCall
func guardCall(method *C.char, body *C.uint8_t, size C.size_t, out *C.cpa_buffer) C.int {
	s := native.Load()
	if s == nil || method == nil || out == nil || size > maxRPC || (body == nil && size > 0) {
		return 1
	}
	raw := s.dispatch(C.GoString(method), C.GoBytes(unsafe.Pointer(body), C.int(size)))
	out.ptr, out.len = C.CBytes(raw), C.size_t(len(raw))
	return 0
}

//export guardFree
func guardFree(buffer unsafe.Pointer, _ C.size_t) { C.free(buffer) }

//export guardShutdown
func guardShutdown() { native.Store(nil) }
