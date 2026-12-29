VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
VPKG    := github.com/tracelet-sh/tracelet/internal/version
LDFLAGS := -s -w -X $(VPKG).Version=$(VERSION) -X $(VPKG).Commit=$(COMMIT) -X $(VPKG).Date=$(DATE)

GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
PNPM ?= pnpm
POSTGRES_IMAGE ?= postgres:17-alpine
S3_IMAGE ?= chrislusf/seaweedfs:4.59

.PHONY: build run dev test test-sqlite test-postgres test-s3 fmt lint check clean docker web-install web-dev web-build web-check web-test web-fmt

build: web-build
	CGO_ENABLED=0 go build -tags webui -trimpath -ldflags "$(LDFLAGS)" -o bin/tracelet ./cmd/tracelet

# Runs the built binary rather than `go run`, which exits 1 on Ctrl-C.
run: build
	./bin/tracelet serve

# Open the Vite dev server (TRACELET_WEB_DEV_PORT, default 5173); it proxies /api to Go.
dev:
	go build -o bin/tracelet-dev ./cmd/tracelet
	@trap 'kill 0' EXIT; TRACELET_WEB_ENABLED=false ./bin/tracelet-dev serve & $(PNPM) -C web dev

test: test-sqlite test-postgres test-s3 web-test

test-sqlite:
	TRACELET_TEST_DATABASE_URL= go test -race ./...

# Uses TRACELET_TEST_POSTGRES_URL if set (CI); otherwise starts a throwaway Postgres container.
test-postgres:
ifdef TRACELET_TEST_POSTGRES_URL
	TRACELET_TEST_DATABASE_URL='$(TRACELET_TEST_POSTGRES_URL)' go test -race ./...
else
	@set -e; \
	cid=$$(docker run -d --rm -e POSTGRES_USER=tracelet -e POSTGRES_PASSWORD=tracelet \
		-e POSTGRES_DB=tracelet -p 127.0.0.1::5432 $(POSTGRES_IMAGE)); \
	trap 'docker stop $$cid >/dev/null' EXIT; \
	port=$$(docker port $$cid 5432/tcp | head -1 | cut -d: -f2); \
	tries=0; until docker exec $$cid pg_isready -U tracelet -h 127.0.0.1 >/dev/null 2>&1; do \
		tries=$$((tries + 1)); \
		if [ $$tries -ge 60 ]; then echo "postgres did not become ready within 60s" >&2; exit 1; fi; \
		sleep 1; \
	done; \
	echo "go test -race ./... against postgres on 127.0.0.1:$$port"; \
	TRACELET_TEST_DATABASE_URL="postgres://tracelet:tracelet@127.0.0.1:$$port/tracelet?sslmode=disable" go test -race ./...
endif

# Uses TRACELET_TEST_S3_URL if set; otherwise starts a throwaway SeaweedFS, which serves S3 and
# accepts any keys.
test-s3:
ifdef TRACELET_TEST_S3_URL
	go test -race -count=1 -run TestS3 ./internal/blob
else
	@set -e; \
	cid=$$(docker run -d --rm -p 127.0.0.1::8333 $(S3_IMAGE) server -s3); \
	trap 'docker stop $$cid >/dev/null' EXIT; \
	port=$$(docker port $$cid 8333/tcp | head -1 | cut -d: -f2); \
	tries=0; until curl -s -o /dev/null "http://127.0.0.1:$$port"; do \
		tries=$$((tries + 1)); \
		if [ $$tries -ge 60 ]; then echo "s3 did not become ready within 60s" >&2; exit 1; fi; \
		sleep 1; \
	done; \
	echo "go test -run TestS3 ./internal/blob against s3 on 127.0.0.1:$$port"; \
	TRACELET_TEST_S3_URL="http://tracelet:tracelet@127.0.0.1:$$port/tracelet-test" go test -race -count=1 -run TestS3 ./internal/blob
endif

fmt: web-fmt
	$(GOLANGCI_LINT) fmt

lint: web-check
	go vet ./...
	$(GOLANGCI_LINT) run

check: lint test

clean:
	rm -rf bin web/dist

DOCKER_IMAGE ?= tracelet:dev

docker:
	docker build -t $(DOCKER_IMAGE) \
		--build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg DATE=$(DATE) .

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
