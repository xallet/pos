# Go Module Publication

Xallet's public Go module is `github.com/xallet/xallet`. In this monorepo its
source lives under `pkg/backend/` solely to keep related implementation projects
scoped together. That physical directory is not part of the module identity and
must never appear in a Go import.

Public imports therefore use paths such as:

```go
import (
	"github.com/xallet/xallet/protocol/plugin"
	"github.com/xallet/xallet/sdk/hostpermit"
	"github.com/xallet/xallet/transport/ipc"
)
```

## Release root

Go resolves `github.com/xallet/xallet` from a repository root containing
`go.mod`. The monorepo root intentionally does not contain that file, so a Go
release must be produced from the module-root export rather than tagged at the
monorepo commit directly.

Stage the publishable tree with:

```sh
npm run export:go-module
```

The command writes `dist/go-module/` with `pkg/backend/` promoted to the root
and includes the declarative registry, protocol-schema, and Pocket-example
fixtures required by module tests. The export uses an explicit source
allowlist, so local caches, development files, and generated binaries cannot
enter the release tree. It rejects the old module identity and any import that
exposes the local `pkg/backend` path.

Before publishing, verify the staged root:

```sh
cd dist/go-module
go test ./...
```

Publish that directory as the root of `github.com/xallet/xallet` and create Go
semantic-version tags on the exported history. Do not create module release
tags on the monorepo-layout commit, because its root is not the Go module root.
