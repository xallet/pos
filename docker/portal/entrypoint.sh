#!/bin/sh
set -e

APP_MODE=${APP_MODE:-prod}

if [ "$APP_MODE" = "dev" ]; then
  exec air -c .air.toml
fi

exec api
