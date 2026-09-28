# Database migrations

Xallet uses a dedicated Worker for SQLite schema evolution. `xalletd` remains
the Go kernel for identity, trust, graph, capabilities, events, audit,
reconciliation, and Package supervision; it does not own the migration
implementation.

The database Worker lives at
`pkg/backend/components/workers/database-migrator/`. It uses PHP and
`illuminate/database`, receives one `xallet.database.v1` JSON request over
stdin, and returns one JSON response over stdout. The Go side only owns the
IPC client and startup gate.

Migrations follow the normal Illuminate file pattern. Every file returns an
anonymous Migration subclass with up() and down() methods, and each
control-plane table has its own timestamped file under
database/migrations/. Indexes and upgrade-time columns stay with the table
they belong to.

For durable FS and SQLite state backends, the Worker migrates:

```text
<state path directory>/control.db
```

The memory backend remains in-process and does not invoke a separate Worker.
Each PHP migration is tracked in the Illuminate `migrations` table. The
legacy `schema_migrations` table has its own table migration because the
control-plane schema historically included that version-marker table.

## Development

```sh
cd pkg/backend/components/workers/database-migrator
composer install
printf '%s\n' '{"protocol":"xallet.database.v1","operation":"migrate","database":"/tmp/xallet-control.db"}' \
  | php bin/xallet-migrate.php
```

When running `xalletd` from the repository, it discovers the PHP source Worker
automatically. `npm run build:database-migrator` installs the locked runtime
dependencies and publishes an installable Worker directory at
`dist/database-migrator`. `npm run build:backend` includes that step.

`xallet service install` and `xallet service upgrade` require this directory
as `--migrator-dir`; they copy it into the backend-owned installation at
`components/workers/database-migrator`. A durable installed daemon resolves
that copy before looking for any source-tree Worker. Set
`XALLET_DATABASE_MIGRATOR_BIN` only for a release that replaces the PHP
launcher with a bundled Static PHP executable.

## Static PHP packaging

`pkg/backend/components/workers/database-migrator/craft.yml` declares the CLI SAPI
and `pdo_sqlite`/`sqlite3` extensions. Static PHP documents standalone CLI
builds and the micro/PHAR packaging path for distributing a self-contained
Worker: [Static PHP guide](https://static-php.dev/en/guide/) and
[manual build](https://static-php.dev/en/guide/manual-build.html).

The built executable is expected at:

```text
pkg/backend/components/workers/database-migrator/bin/xallet-migrate
```

Generated binaries and Composer dependencies remain build artifacts.
