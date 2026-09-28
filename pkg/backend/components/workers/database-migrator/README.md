# Xallet database migration Worker

This Worker owns SQLite schema evolution for `xalletd`. The Go daemon sends a
single JSON request over stdin and reads a single JSON response from stdout.
The Worker is deliberately separate from the long-running kernel so the
database migration implementation can use PHP and `illuminate/database`
without making Go responsible for schema changes.

Migrations use the normal Illuminate pattern: one timestamped file per table,
returning an anonymous Migration subclass with up() and down() methods.

## Local development

```sh
composer install
printf '%s\n' '{"protocol":"xallet.database.v1","operation":"migrate","database":"/tmp/xallet-control.db"}' \
  | php bin/xallet-migrate.php
```

`xalletd` discovers this source Worker from the repository during development.
Packaged installations should set `XALLET_DATABASE_MIGRATOR_BIN` to the
bundled Static PHP binary.

## Static PHP build

The `craft.yml` file declares the CLI SAPI and SQLite extensions required by
this Worker. With Static PHP Composer and `spc` available:

```sh
composer install --no-dev --classmap-authoritative
php -d phar.readonly=0 tools/build-phar.php

# Run from this package directory, using the static-php-cli checkout after
# its dependencies are downloaded.
/path/to/static-php-cli/bin/spc craft --debug
/path/to/static-php-cli/bin/spc micro:combine build/xallet-migrate.phar \
  --with-micro=buildroot/bin/micro.sfx \
  --output=bin/xallet-migrate
```

The final executable should be placed at:

```text
pkg/backend/components/workers/database-migrator/bin/xallet-migrate
```

Generated binaries and Composer dependencies are not committed.
