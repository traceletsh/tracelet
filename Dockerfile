# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS go
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -tags webui -trimpath \
      -ldflags "-s -w \
        -X github.com/traceletsh/tracelet/internal/version.Version=${VERSION} \
        -X github.com/traceletsh/tracelet/internal/version.Commit=${COMMIT} \
        -X github.com/traceletsh/tracelet/internal/version.Date=${DATE}" \
      -o /out/tracelet ./cmd/tracelet \
 && mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=go /out/tracelet /tracelet
COPY --from=go --chown=nonroot:nonroot /out/data /data
ENV TRACELET_DATA_DIR=/data \
    TRACELET_SERVER_LOG_FORMAT=json
VOLUME /data
EXPOSE 8080 4317
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/tracelet", "healthcheck"]
ENTRYPOINT ["/tracelet"]
CMD ["serve"]
