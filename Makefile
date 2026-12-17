VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
VPKG    := github.com/tracelet-sh/tracelet/internal/version
LDFLAGS := -s -w -X $(VPKG).Version=$(VERSION) -X $(VPKG).Commit=$(COMMIT) -X $(VPKG).Date=$(DATE)

GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0

.PHONY: build run test fmt lint check clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/tracelet ./cmd/tracelet

# Runs the built binary rather than `go run`, which exits 1 on Ctrl-C.
run: build
	./bin/tracelet serve

test:
	go test -race ./...

fmt:
	$(GOLANGCI_LINT) fmt

lint:
	go vet ./...
	$(GOLANGCI_LINT) run

check: lint test

clean:
	rm -rf bin
