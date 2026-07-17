GO ?= go
BINARY := bin/j2me-revival

.PHONY: all build check fmt test vet clean

all: check build

build:
	$(GO) build -o $(BINARY) ./cmd/j2me-revival

fmt:
	$(GO) fmt ./...

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

check: fmt vet test

clean:
	$(GO) clean -testcache

