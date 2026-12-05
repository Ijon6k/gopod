# syntax=docker/dockerfile:1

# Stage 1: Build SvelteKit Frontend
FROM docker.io/oven/bun:1 AS frontend-builder
WORKDIR /app/frontend
RUN mkdir -p /app/backend

COPY frontend/package.json frontend/bun.lock ./
RUN bun install --frozen-lockfile

COPY frontend ./
RUN bun run build

# Stage 2: Build Golang Single Binary
FROM docker.io/library/golang:1.27-alpine AS backend-builder
WORKDIR /app/backend

RUN apk add --no-cache git

COPY backend/ ./
# Ensure freshly built frontend dist is placed inside dist/
COPY --from=frontend-builder /app/backend/dist ./dist

ARG GOPOD_VERSION=dev
ARG GOPOD_COMMIT=
ARG GOPOD_BUILD_DATE=
ARG GOPOD_CHANNEL=latest

# Build single static binary with embedded SPA frontend
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w -X gopod/internal/updater.Version=${GOPOD_VERSION} -X gopod/internal/updater.BuildCommit=${GOPOD_COMMIT} -X gopod/internal/updater.BuildDate=${GOPOD_BUILD_DATE} -X gopod/internal/updater.Channel=${GOPOD_CHANNEL}" -o /app/gopod ./cmd/server

# Stage 3: Minimal Production Container
FROM docker.io/library/alpine:3.21
WORKDIR /app

ARG TARGETARCH
ARG RAILPACK_VERSION=v0.44.0
ARG NIXPACKS_VERSION=v1.41.0
ARG BUILDKIT_VERSION=v0.35.1

RUN apk add --no-cache ca-certificates tzdata git podman podman-compose curl tar \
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
