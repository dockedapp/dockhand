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

ENTRYPOINT ["runner"]
CMD ["--config", "/etc/dockhand/config.yaml"]
