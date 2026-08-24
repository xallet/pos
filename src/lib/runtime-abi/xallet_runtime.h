#ifndef XALLET_RUNTIME_H
#define XALLET_RUNTIME_H

/*
 * Stable C ABI for the low-level Xallet runtime.
 *
 * The ABI deliberately transports versioned UTF-8 JSON documents rather than
 * mirroring the TypeScript/Go manifest structs. This keeps the boundary usable
 * from cgo, Rust, and future native clients while allowing the control-plane
 * schemas to evolve independently.
 */

#include <stddef.h>
#include <stdint.h>

#if defined(_WIN32)
#  define XALLET_RUNTIME_API __declspec(dllexport)
#else
#  define XALLET_RUNTIME_API __attribute__((visibility("default")))
#endif

#ifdef __cplusplus
extern "C" {
#endif

#define XALLET_RUNTIME_ABI_MAJOR 1u
#define XALLET_RUNTIME_ABI_MINOR 1u
#define XALLET_REGISTRY_SCHEMA "xallet.registry.bundle.v1"
#define XALLET_RUNTIME_INVENTORY_SCHEMA "xallet.runtime.inventory.v1"
#define XALLET_RUNTIME_PACKAGE_SCHEMA "xallet.runtime.package.v1"
#define XALLET_RUNTIME_WORKER_SCHEMA "xallet.runtime.worker.v1"
#define XALLET_RUNTIME_CONTAINER_SCHEMA "xallet.runtime.container.v1"
#define XALLET_RUNTIME_RELATION_SCHEMA "xallet.runtime.relation.v1"

typedef enum xallet_runtime_package_role {
    XALLET_RUNTIME_PACKAGE_ORGANIZER = 0,
    XALLET_RUNTIME_PACKAGE_MANAGER = 1,
    XALLET_RUNTIME_PACKAGE_BUILDER = 2,
    XALLET_RUNTIME_PACKAGE_WORKER = 3
} xallet_runtime_package_role_t;

typedef enum xallet_runtime_object_ownership {
    XALLET_RUNTIME_OWNERSHIP_OBSERVED = 0,
    XALLET_RUNTIME_OWNERSHIP_MANAGED = 1
} xallet_runtime_object_ownership_t;

typedef enum xallet_runtime_relation_kind {
    XALLET_RUNTIME_RELATION_OWNS = 0,
    XALLET_RUNTIME_RELATION_CONTAINS = 1,
    XALLET_RUNTIME_RELATION_PARENT_OF = 2,
    XALLET_RUNTIME_RELATION_RUNS_ON = 3,
    XALLET_RUNTIME_RELATION_OBSERVED_THROUGH = 4,
    XALLET_RUNTIME_RELATION_REFERENCES = 5
    ,XALLET_RUNTIME_RELATION_MANAGES = 6
} xallet_runtime_relation_kind_t;

typedef struct xallet_runtime xallet_runtime_t;

typedef struct xallet_runtime_buffer {
    const uint8_t *data;
    size_t length;
} xallet_runtime_buffer_t;

typedef struct xallet_runtime_result {
    uint32_t code;
    xallet_runtime_buffer_t payload;
    const char *error_message;
} xallet_runtime_result_t;

typedef enum xallet_runtime_status {
    XALLET_RUNTIME_OK = 0,
    XALLET_RUNTIME_INVALID_ARGUMENT = 1,
    XALLET_RUNTIME_INVALID_STATE = 2,
    XALLET_RUNTIME_UNSUPPORTED = 3,
    XALLET_RUNTIME_NOT_FOUND = 4,
    XALLET_RUNTIME_BUSY = 5,
    XALLET_RUNTIME_IO_ERROR = 6,
    XALLET_RUNTIME_INTERNAL_ERROR = 255
} xallet_runtime_status_t;

typedef struct xallet_runtime_config {
    uint32_t size;             /* sizeof(xallet_runtime_config_t) */
    uint32_t abi_major;
    uint32_t abi_minor;
    const char *state_path;    /* borrowed; copied during create */
    const char *node_id;       /* borrowed; copied during create */
    const char *node_role;     /* host, link, or sync */
    const char *node_placement;/* device or remote */
} xallet_runtime_config_t;

typedef enum xallet_registry_source_kind {
    XALLET_REGISTRY_FILESYSTEM = 0,
    XALLET_REGISTRY_BUNDLE = 1,
    XALLET_REGISTRY_REMOTE = 2
} xallet_registry_source_kind_t;

/* Paths and URLs are borrowed and copied by the implementation when used. */
typedef struct xallet_registry_source_config {
    uint32_t size;             /* sizeof(xallet_registry_source_config_t) */
    uint32_t kind;             /* xallet_registry_source_kind_t */
    const char *root;          /* development filesystem root */
    const char *url;           /* remote bundle URL */
    const char *bundle_path;   /* packaged JSON/YAML bundle path */
} xallet_registry_source_config_t;

/* Registry responses remain versioned JSON so native clients do not need to
 * mirror the Go/TypeScript manifest structs. */
typedef struct xallet_registry_bundle {
    uint32_t schema_major;
    const char *source;
    xallet_runtime_buffer_t json;
} xallet_registry_bundle_t;

XALLET_RUNTIME_API uint32_t xallet_runtime_abi_major(void);
XALLET_RUNTIME_API uint32_t xallet_runtime_abi_minor(void);

XALLET_RUNTIME_API xallet_runtime_status_t
xallet_runtime_create(const xallet_runtime_config_t *config,
                      xallet_runtime_t **out_runtime);

/* Optional provider entry point. Implementations may load raw registry source
 * bytes; callers decode and validate JSON/YAML in their host language. */
XALLET_RUNTIME_API xallet_runtime_result_t
xallet_registry_load(const xallet_registry_source_config_t *config);

/* Returns a JSON capability/inventory document owned by the runtime. */
XALLET_RUNTIME_API xallet_runtime_result_t
xallet_runtime_inventory(xallet_runtime_t *runtime);

/* Applies one versioned JSON command and returns one versioned JSON result. */
XALLET_RUNTIME_API xallet_runtime_result_t
xallet_runtime_command(xallet_runtime_t *runtime,
                        xallet_runtime_buffer_t command);

/* Frees payloads returned by inventory/command and error strings. */
XALLET_RUNTIME_API void
xallet_runtime_result_free(xallet_runtime_result_t *result);

XALLET_RUNTIME_API void
xallet_runtime_destroy(xallet_runtime_t *runtime);

#ifdef __cplusplus
}
#endif

#endif /* XALLET_RUNTIME_H */
