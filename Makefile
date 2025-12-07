.PHONY: gowa-pair-code

gowa-pair-code:
	@if [ -z "$(PHONE)" ]; then echo "PHONE is required (e.g. make gowa-pair-code PHONE=628912345678)"; exit 1; fi
	docker compose run --rm scripts scripts/gowa_pair_code.py --phone $(PHONE) --base-url http://whatsapp-bot:3000

.PHONY: up
up:
	docker compose up --build -d

.PHONY: db-init
db-init:
	docker compose exec pgsql sh -c '\
	DB_NAME=$${DB_DATABASE:-jangolova}; \
	DB_USER=$${DB_USERNAME:-postgres}; \
	if [ -z "$$DB_NAME" ]; then echo "DB_DATABASE not set"; exit 1; fi; \
	psql -U "$$DB_USER" -tc "SELECT 1 FROM pg_database WHERE datname='\''$$DB_NAME'\''" | grep -q 1 || psql -U "$$DB_USER" -c "CREATE DATABASE \"$$DB_NAME\""' || true

.PHONY: db-migrate
db-migrate:
	docker compose exec portal sh -c 'cd /srv/src && GOOSE_DRIVER=postgres GOOSE_DBSTRING="$$DATABASE_URL" goose -dir migrations up'

.PHONY: db-migrate-down
db-migrate-down:
	docker compose exec portal sh -c 'cd /srv/src && GOOSE_DRIVER=postgres GOOSE_DBSTRING="$$DATABASE_URL" goose -dir migrations down'

.PHONY: db-refresh
db-refresh: db-migrate-down db-migrate

model-pull:
	docker compose exec ollama ollama pull $$OLLAMA_MODEL
