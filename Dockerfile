FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder

WORKDIR /build

# Download dependencies first (cached layer)
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Embed version from build arg
ARG VERSION=dev
ARG TARGETOS TARGETARCH TARGETVARIANT
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} go build \
    -ldflags="-s -w -X github.com/dockedapp/dockhand/internal/api.Version=v${VERSION}" \
    -o runner \
    ./cmd/runner

# ─────────────────────────────────────────────────────────────
FROM alpine:3.25

ARG VERSION=dev
LABEL org.opencontainers.image.title="Dockhand" \
    org.opencontainers.image.source="https://github.com/dockedapp/dockhand" \
    org.opencontainers.image.version="$VERSION" \
    org.opencontainers.image.licenses="PolyForm-Noncommercial-1.0.0"

# docker CLI + compose plugin so the runner can exec compose commands
RUN apk upgrade --no-cache && apk add --no-cache \
    docker-cli \
    docker-cli-compose \
    ca-certificates \
    tzdata

COPY --from=builder /build/runner /usr/local/bin/runner

# Config and data volumes
VOLUME ["/etc/dockhand", "/var/lib/dockhand"]

EXPOSE 7777

# Finds the port by itself, from the config file or DOCKHAND_PORT.
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD ["runner", "--healthcheck"]

# Runs as root: the Docker socket it manages gives root on the host anyway.

ENTRYPOINT ["runner"]
CMD ["--config", "/etc/dockhand/config.yaml"]
