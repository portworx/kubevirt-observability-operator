SHELL := /bin/bash

BIN_DIR := $(CURDIR)/bin
GOLANGCI_LINT := $(BIN_DIR)/golangci-lint
GOLANGCI_LINT_VERSION ?= v2.5.0
LINT_BASE ?= origin/main

.PHONY: all fmt fmt-check fmt-check-full test build lint lint-full lint-install check check-full clean

all: check

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './vendor/*' -not -path './bin/*')

fmt-check:
	@files="$$( { \
		git diff --name-only --diff-filter=ACMRT "$(LINT_BASE)" -- '*.go'; \
		git ls-files --others --exclude-standard -- '*.go'; \
	} | sort -u )"; \
	if [ -n "$$files" ]; then \
		bad="$$(gofmt -l $$files)"; \
		if [ -n "$$bad" ]; then \
			echo "The following changed Go files are not formatted:"; \
			echo "$$bad"; \
			exit 1; \
		fi; \
	fi

fmt-check-full:
	@files="$$(gofmt -l $$(find . -name '*.go' -not -path './vendor/*' -not -path './bin/*'))"; \
	if [ -n "$$files" ]; then \
		echo "The following Go files are not formatted:"; \
		echo "$$files"; \
		exit 1; \
	fi

test:
	go test ./...

build:
	go build ./...

lint-install:
	@if [ ! -x "$(GOLANGCI_LINT)" ]; then \
		echo "Installing golangci-lint $(GOLANGCI_LINT_VERSION)..."; \
		mkdir -p "$(BIN_DIR)"; \
		GOBIN="$(BIN_DIR)" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION); \
	fi

lint: lint-install
	$(GOLANGCI_LINT) run --new-from-rev="$(LINT_BASE)" ./...

lint-full: lint-install
	$(GOLANGCI_LINT) run ./...

check: fmt-check test build lint
	git diff --check

check-full: fmt-check-full test build lint-full
	git diff --check

clean:
	rm -rf "$(BIN_DIR)"
