# syntax=docker/dockerfile:1

# Stage 1: Build SvelteKit Web UI
FROM docker.io/oven/bun:1 AS web-builder
WORKDIR /app/web

COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile

COPY web ./
RUN bun run build

# Stage 2: Build Golang Single Binary
FROM docker.io/library/golang:1.27-alpine AS backend-builder
WORKDIR /app

RUN apk add --no-cache git

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
COPY templates ./templates
COPY web/embed.go ./web/embed.go
# Ensure freshly built web dist is placed inside web/dist/
COPY --from=web-builder /app/web/dist ./web/dist

ARG GOPOD_VERSION=edge
ARG GOPOD_COMMIT=
ARG GOPOD_BUILD_DATE=
ARG GOPOD_CHANNEL=latest

# Build single static binary with embedded SPA frontend
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w -X github.com/ijon6k/gopod/internal/updater.Version=${GOPOD_VERSION} -X github.com/ijon6k/gopod/internal/updater.BuildCommit=${GOPOD_COMMIT} -X github.com/ijon6k/gopod/internal/updater.BuildDate=${GOPOD_BUILD_DATE} -X github.com/ijon6k/gopod/internal/updater.Channel=${GOPOD_CHANNEL}" -o /app/gopod ./cmd/gopod

# Stage 3: Minimal Production Container
FROM docker.io/library/alpine:3.21
WORKDIR /app

ARG TARGETARCH
ARG RAILPACK_VERSION=v0.44.0
ARG NIXPACKS_VERSION=v1.41.0
ARG BUILDKIT_VERSION=v0.35.1

RUN apk add --no-cache ca-certificates tzdata git podman podman-compose docker-cli-compose curl tar \
 && if [ -x /usr/libexec/docker/cli-plugins/docker-compose ] && [ ! -e /usr/local/bin/docker-compose ]; then \
      ln -s /usr/libexec/docker/cli-plugins/docker-compose /usr/local/bin/docker-compose; \
    fi \
 && ARCH="${TARGETARCH:-amd64}" \
 && case "${ARCH}" in \
      arm64|aarch64) RP_ARCH="arm64"; NX_ARCH="aarch64"; BK_ARCH="arm64" ;; \
      *)             RP_ARCH="x86_64"; NX_ARCH="x86_64"; BK_ARCH="amd64" ;; \
    esac \
 && curl -fsSL "https://github.com/railwayapp/railpack/releases/download/${RAILPACK_VERSION}/railpack-${RAILPACK_VERSION}-${RP_ARCH}-unknown-linux-musl.tar.gz" \
    | tar -xz -C /usr/local/bin railpack \
 && curl -fsSL "https://github.com/railwayapp/nixpacks/releases/download/${NIXPACKS_VERSION}/nixpacks-${NIXPACKS_VERSION}-${NX_ARCH}-unknown-linux-musl.tar.gz" \
    | tar -xz -C /usr/local/bin nixpacks \
 && curl -fsSL "https://github.com/moby/buildkit/releases/download/${BUILDKIT_VERSION}/buildkit-${BUILDKIT_VERSION}.linux-${BK_ARCH}.tar.gz" \
    | tar -xz -C /usr/local/bin --strip-components=1 bin/buildctl \
 && chmod +x /usr/local/bin/railpack /usr/local/bin/nixpacks /usr/local/bin/buildctl \
 && apk del --no-cache curl

COPY --from=backend-builder /app/gopod /app/gopod
COPY LICENSE /app/LICENSE

LABEL org.opencontainers.image.title="GoPod" \
      org.opencontainers.image.description="Single-binary, daemonless, Podman-native PaaS" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      org.opencontainers.image.source="https://github.com/ijon6k/gopod"

ENV PORT=8085
ENV GOPOD_DB_PATH=/app/data/gopod.db
EXPOSE 8085

ENTRYPOINT ["/app/gopod"]
