GO ?= go
BINARY := bin/j2me-revival
PREVIEW_BINARY := bin/j2me-preview

.PHONY: all build preview check fmt test vet clean

all: check build

build:
	$(GO) build -o $(BINARY) ./cmd/j2me-revival

preview:
	$(GO) build -o $(PREVIEW_BINARY) ./cmd/j2me-preview
	./$(PREVIEW_BINARY)

fmt:
	$(GO) fmt ./...

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

check: fmt vet test

clean:
	$(GO) clean -testcache
