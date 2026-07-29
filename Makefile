.PHONY: gowa-pair-code

gowa-pair-code:
	@if [ -z "$(PHONE)" ]; then echo "PHONE is required (e.g. make gowa-pair-code PHONE=628912345678)"; exit 1; fi
	python3 infra/scripts/gowa_pair_code.py --phone $(PHONE) --base-url http://127.0.0.1:3003
