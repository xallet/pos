.PHONY: gowa-pair-code

gowa-pair-code:
	@if [ -z "$(PHONE)" ]; then echo "PHONE is required (e.g. make gowa-pair-code PHONE=628912345678)"; exit 1; fi
	docker compose run --rm scripts infra/scripts/gowa_pair_code.py --phone $(PHONE) --base-url http://whatsapp-bot:3000

.PHONY: up
up:
	docker compose up --build -d

model-pull:
	docker compose exec ollama ollama pull $$OLLAMA_MODEL
