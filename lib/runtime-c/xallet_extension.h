#ifndef XALLET_EXTENSION_H
#define XALLET_EXTENSION_H

/*
 * Stable native ABI for a trusted Xallet platform extension.
 *
 * This header defines registration and ownership only. It does not grant a
 * library database, identity, secret, listener, or ambient OS access. xalletd
 * admits an artifact and supplies bounded host calls for each contribution.
 */

#include <stddef.h>
#include <stdint.h>

#if defined(_WIN32)
#  define XALLET_EXTENSION_API __declspec(dllexport)
#else
#  define XALLET_EXTENSION_API __attribute__((visibility("default")))
#endif

#ifdef __cplusplus
extern "C" {
#endif

#define XALLET_EXTENSION_ABI_MAJOR 1u
#define XALLET_EXTENSION_ABI_MINOR 0u
#define XALLET_EXTENSION_DESCRIPTOR_SCHEMA "xallet.extension.v1"

typedef struct xallet_extension_buffer {
    const uint8_t *data;
    size_t length;
} xallet_extension_buffer_t;

/* Every exported structure begins with size for forward compatibility. */
typedef struct xallet_extension_host {
    uint32_t size;
    uint32_t abi_major;
    uint32_t abi_minor;
    void *context; /* opaque host-owned context; never retained by the library */
} xallet_extension_host_t;

typedef struct xallet_extension_instance xallet_extension_instance_t;

/*
 * Required entry point. It returns a UTF-8 JSON descriptor matching
 * xallet.extension.v1. The returned bytes remain library-owned until the
 * matching release call; the host validates them before initialization.
 */
XALLET_EXTENSION_API uint32_t
xallet_extension_descriptor(xallet_extension_buffer_t *out_descriptor);

XALLET_EXTENSION_API void
xallet_extension_descriptor_release(xallet_extension_buffer_t *descriptor);

/*
 * Optional lifecycle entry points. A host loads only an admitted, exact ABI
 * match and must never infer a contribution from exported symbols.
 */
XALLET_EXTENSION_API uint32_t
xallet_extension_create(const xallet_extension_host_t *host,
                        const xallet_extension_buffer_t *configuration,
                        xallet_extension_instance_t **out_instance);

XALLET_EXTENSION_API uint32_t
xallet_extension_health(xallet_extension_instance_t *instance);

XALLET_EXTENSION_API uint32_t
xallet_extension_drain(xallet_extension_instance_t *instance);

XALLET_EXTENSION_API void
xallet_extension_destroy(xallet_extension_instance_t *instance);

#ifdef __cplusplus
}
#endif

#endif /* XALLET_EXTENSION_H */
