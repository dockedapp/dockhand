# Dockhand

A small agent that lets [Docked](https://github.com/dodgerbluee/docked) see and upgrade the containers on another Docker host.

Dockhand has no pages of its own. You use it from Docked.

## What it does

It answers an HTTP API, protected by an API key, that Docked calls to:

- List containers and their current images
- Upgrade a container (pull latest, recreate via Compose or `docker run`)
- Stream live upgrade output and container logs to Docked
- Run operations you define in its config file. The command stays on the host; Docked sees only the name and description.

## Install

You need Docker Engine, and port `7777` reachable from your Docked server.

```yaml
services:
  dockhand:
    image: ghcr.io/dockedapp/dockhand:latest
    container_name: dockhand
    restart: unless-stopped
    ports:
      - "7777:7777"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - ./config.yaml:/etc/dockhand/config.yaml:ro
      - dockhand-data:/var/lib/dockhand
    environment:
      - TZ=America/New_York

volumes:
  dockhand-data:
```

1. Save the above as `docker-compose.yml`. It is also in [docker-compose.example.yml](docker-compose.example.yml).
2. Copy [config.example.yaml](config.example.yaml) to `config.yaml` beside it, and set a name. Do this before you start, or Docker makes a folder with that name.
3. Run `docker compose up -d`.

Images are for `linux/amd64`, `linux/arm64` and `linux/arm/v7`. To stay on one version, use its number instead of `latest`, such as `ghcr.io/dockedapp/dockhand:0.9.4`. Docked can also install Dockhand on a host without a container, as a systemd service.

**Dockhand has full control of the host.** It runs as root because the Docker socket gives root on the host anyway, and its API can start and remove any container. Keep the API key secret, and let only Docked reach the port: the traffic, key included, is plain HTTP. Across an untrusted network, use a VPN or a reverse proxy with HTTPS.

## First-run setup

1. Dockhand makes an API key on its first start. Read it with `docker logs dockhand`. To choose your own, set `api_key` in the config file.
2. In Docked, go to **Settings → Runners** and add the host's URL and the key.

### Configuration

```yaml
server:
  port: 7777
  api_key: ""        # auto-generated on first run if blank

runner:
  name: "my-host"   # display name shown in Docked UI

docker:
  enabled: true
  socket: "/var/run/docker.sock"
  compose_binary: "docker"   # "docker" = Compose v2 plugin; "docker-compose" = v1

# Named operations — command stays on the host, only name/description exposed to Docked UI.
# operations:
#   deploy:
#     command: "bash /opt/deploy.sh"
#     description: "Deploy latest build"
#     timeout: 300          # seconds; default 300
#     working_dir: "/"
#     persistent: false     # if true, the command keeps running even if Docked
#                           # disconnects mid-run (e.g. an update that restarts
#                           # the Docker daemon hosting Docked); its real exit
#                           # code is saved to history for Docked to reconcile.
#                           # Default timeout for persistent ops is 3600s.
#
#     # Optional: version tracking (Tier 2 — GitHub releases)
#     current_version: "v1.4.2"
#     version_source:
#       type: github
#       repo: myorg/my-app
#
#     # Optional: version tracking (Tier 3 — dynamic command)
#     # Runs on startup and after each successful run; result written back here.
#     version_command: "myapp --version | awk '{print $2}'"
```

These environment variables win over the config file:

| Variable | Config key |
|---|---|
| `DOCKHAND_API_KEY` | `server.api_key` |
| `DOCKHAND_PORT` | `server.port` |
| `DOCKHAND_NAME` | `runner.name` |
| `DOCKHAND_RUNNER_URL` | `runner.url` |
| `DOCKHAND_DOCKED_URL` | `runner.docked_url` |
| `DOCKHAND_ENROLLMENT_TOKEN` | `runner.enrollment_token` |
| `DOCKER_HOST` | `docker.socket` |

## Backup and upgrade

Keep a copy of `config.yaml`. The `dockhand-data` volume holds the API key Dockhand made and the history of operations. Without it, Dockhand makes a new key, which you then enter in Docked.

To upgrade, run `docker compose pull && docker compose up -d`, or use Docked.

## Development

You need Go 1.27. Before a pull request, run `gofmt -l cmd internal`, `go vet ./...` and `go test -race ./...`.

### Build from source

```bash
git clone https://github.com/dockedapp/dockhand.git
cd dockhand
go build -o dockhand ./cmd/runner
./dockhand --config config.example.yaml
```

**Build with version embedded:**

```bash
go build \
  -ldflags="-s -w -X github.com/dockedapp/dockhand/internal/api.Version=v0.1.7" \
  -o dockhand \
  ./cmd/runner
```

**Cross-compile release binaries locally** (requires `CGO_ENABLED=0`):

```bash
VERSION=v0.1.7

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -ldflags="-s -w -X github.com/dockedapp/dockhand/internal/api.Version=$VERSION" \
  -o dockhand-linux-amd64 ./cmd/runner

CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
  go build -ldflags="-s -w -X github.com/dockedapp/dockhand/internal/api.Version=$VERSION" \
  -o dockhand-linux-arm64 ./cmd/runner

CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 \
  go build -ldflags="-s -w -X github.com/dockedapp/dockhand/internal/api.Version=$VERSION" \
  -o dockhand-linux-armv7 ./cmd/runner
```

### Release

Every merge to `main` runs the tests, builds the image, starts it and publishes it as `dev`. The number comes from `VERSION`, or the next patch once that is released.

To release, run the **Promote to latest** workflow. It turns the current `dev` image into `X.Y.Z` and `latest`, creates the GitHub release, and attaches the Linux binaries and `SHA256SUMS`. To move `latest` back, run it with an earlier version.

### API

All endpoints except `GET /health` and `GET /healthz` require `Authorization: Bearer <api_key>`.

| Method | Path | Description |
|---|---|---|
| `GET` | `/health` | Version, uptime, Docker status |
| `GET` | `/healthz` | `ok` while Dockhand itself runs; used by the container's health check |
| `GET` | `/containers` | List all running + stopped containers |
| `GET` | `/containers/{id}` | Single container detail |
| `POST` | `/containers/{id}/upgrade` | Upgrade a container (SSE stream) |
| `GET` | `/containers/{id}/logs` | Tail container logs (SSE stream) |
| `GET` | `/operations` | List configured operations with last-run info |
| `POST` | `/operations/{name}/run` | Run a named operation (SSE stream) |
| `DELETE` | `/operations/{name}/run` | Cancel a currently running operation |
| `GET` | `/operations/history` | Recent run history across all operations |
| `GET` | `/operations/{name}/history` | Execution history for a specific operation |
| `POST` | `/update` | Download and apply a new dockhand binary, then restart |
| `POST` | `/uninstall` | Remove dockhand from the host (disables service, deletes all files) |
| `POST` | `/reload` | Hot-reload `config.yaml` without restarting (operations only) |

## Licence

[PolyForm Noncommercial 1.0.0](LICENSE): free for noncommercial use, and the source is available. See [NOTICE](NOTICE).
