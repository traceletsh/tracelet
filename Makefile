VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
VPKG    := github.com/traceletsh/tracelet/internal/version
LDFLAGS := -s -w -X $(VPKG).Version=$(VERSION) -X $(VPKG).Commit=$(COMMIT) -X $(VPKG).Date=$(DATE)

GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
PNPM ?= pnpm
POSTGRES_IMAGE ?= postgres:17-alpine
S3_IMAGE ?= chrislusf/seaweedfs:4.59
COVER_DIR ?=
COVER_MIN ?= 87

# With COVER_DIR set, a test target records coverage in COVER_DIR/<suite> for cover-report.
cover_args = $(if $(COVER_DIR),-cover -args -test.gocoverdir=$(abspath $(COVER_DIR))/$(1))
cover_mkdir = $(if $(COVER_DIR),mkdir -p $(COVER_DIR)/$(1))

.PHONY: build run dev test test-sqlite test-postgres test-s3 cover cover-report fmt lint check clean docker web-install web-dev web-build web-check web-test web-e2e web-fmt docs-install docs-dev docs-build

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
	$(call cover_mkdir,sqlite)
	TRACELET_TEST_DATABASE_URL= go test -race ./... $(call cover_args,sqlite)

# Uses TRACELET_TEST_POSTGRES_URL if set (CI); otherwise starts a throwaway Postgres container.
test-postgres:
	$(call cover_mkdir,postgres)
ifdef TRACELET_TEST_POSTGRES_URL
	TRACELET_TEST_DATABASE_URL='$(TRACELET_TEST_POSTGRES_URL)' go test -race ./... $(call cover_args,postgres)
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
	TRACELET_TEST_DATABASE_URL="postgres://tracelet:tracelet@127.0.0.1:$$port/tracelet?sslmode=disable" go test -race ./... $(call cover_args,postgres)
endif

# Uses TRACELET_TEST_S3_URL if set; otherwise starts a throwaway SeaweedFS, which serves S3 and
# accepts any keys.
test-s3:
	$(call cover_mkdir,s3)
ifdef TRACELET_TEST_S3_URL
	go test -race -count=1 -run TestS3 ./internal/blob $(call cover_args,s3)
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
	TRACELET_TEST_S3_URL="http://tracelet:tracelet@127.0.0.1:$$port/tracelet-test" go test -race -count=1 -run TestS3 ./internal/blob $(call cover_args,s3)
endif

cover:
	rm -rf coverage
	$(MAKE) test-sqlite test-postgres test-s3 COVER_DIR=coverage
	$(MAKE) cover-report COVER_DIR=coverage

cover-report:
	go tool covdata textfmt -i=$$(ls -d $(COVER_DIR)/*/ | paste -sd, -) -o $(COVER_DIR)/coverage.out
	@total=$$(go tool cover -func=$(COVER_DIR)/coverage.out | tail -1 | awk '{print $$NF}' | tr -d %); \
	echo "Go coverage: $$total% (minimum $(COVER_MIN)%)"; \
	echo "go tool cover -html=$(COVER_DIR)/coverage.out shows it by line."; \
	awk -v t=$$total -v m=$(COVER_MIN) 'BEGIN { exit !(t >= m) }' || { echo "Coverage fell below $(COVER_MIN)%." >&2; exit 1; }

fmt: web-fmt
	$(GOLANGCI_LINT) fmt

lint: web-check
	go vet ./...
	$(GOLANGCI_LINT) run

check: lint test

clean:
	rm -rf bin web/dist coverage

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

# PLAYWRIGHT_CHANNEL=chrome uses an installed Chrome instead of Playwright's own browser.
web-e2e: build
	$(PNPM) -C web e2e

web-fmt:
	$(PNPM) -C web format

docs-install:
	$(PNPM) -C docs install --frozen-lockfile

docs-dev:
	$(PNPM) -C docs dev

docs-build:
	$(PNPM) -C docs build
