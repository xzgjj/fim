PYTHON ?= python3

.PHONY: ci docs sync test hooks

ci:
	$(PYTHON) scripts/ci.py

docs:
	$(PYTHON) scripts/ci.py docs

sync:
	$(PYTHON) scripts/gen_testing.py

test:
	$(PYTHON) scripts/ci.py tests

hooks:
	$(PYTHON) scripts/ci.py install-hooks