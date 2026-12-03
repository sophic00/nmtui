BIN_DIR := bin
BINARY := $(BIN_DIR)/nmt
VERSION ?= $(shell cat VERSION 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)
PREFIX ?= /usr/local
MANDIR ?= $(PREFIX)/share/man/man1

STATICCHECK_VERSION := v0.8.2
GOVULNCHECK_VERSION := v1.10.0

.PHONY: all build test test-race vet fmt fmt-check lint vuln check ci coverage run install man clean

all: build

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) .

test:
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

fmt-check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt needed on:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

lint: vet
	@if command -v staticcheck >/dev/null 2>&1; then \
		staticcheck ./...; \
	else \
		go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) ./...; \
	fi

vuln:
	@if command -v govulncheck >/dev/null 2>&1; then \
		govulncheck ./...; \
	else \
		go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...; \
	fi

check: fmt-check vet test

ci: fmt-check lint test-race vuln

coverage:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

run:
	go run . $(ARGS)

man:
	install -Dm644 docs/nmt.1 $(DESTDIR)$(MANDIR)/nmt.1

install: build man
	install -Dm755 $(BINARY) $(DESTDIR)$(PREFIX)/bin/nmt

clean:
	rm -rf $(BIN_DIR) coverage.out
