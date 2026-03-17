#!/bin/sh
set -e

APP_MODE=${APP_MODE:-prod}

if [ "${MIGRATE_ON_START}" = "true" ] || [ "${MIGRATE_ON_START}" = "1" ]; then
  echo "Running migrations..."
  GOOSE_DRIVER=postgres GOOSE_DBSTRING="${DATABASE_URL}" goose -dir migrations up || exit 1
fi

if [ "$APP_MODE" = "dev" ]; then
  exec air -c .air.toml
fi

exec api
