VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
VPKG    := github.com/tracelet-sh/tracelet/internal/version
LDFLAGS := -s -w -X $(VPKG).Version=$(VERSION) -X $(VPKG).Commit=$(COMMIT) -X $(VPKG).Date=$(DATE)

GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
PNPM ?= pnpm

.PHONY: build run test fmt lint check clean web-install web-dev web-build web-check web-test web-fmt

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/tracelet ./cmd/tracelet

# Runs the built binary rather than `go run`, which exits 1 on Ctrl-C.
run: build
	./bin/tracelet serve

test: web-test
	go test -race ./...

fmt: web-fmt
	$(GOLANGCI_LINT) fmt

lint: web-check
	go vet ./...
	$(GOLANGCI_LINT) run

check: lint test

clean:
	rm -rf bin web/dist

web-install:
	$(PNPM) -C web install --frozen-lockfile

web-dev:
	$(PNPM) -C web dev

web-build:
	$(PNPM) -C web build

web-check:
	$(PNPM) -C web check

web-test:
	$(PNPM) -C web test

web-fmt:
	$(PNPM) -C web format
