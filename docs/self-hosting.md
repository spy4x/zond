# Self-hosting

## Docker

```bash
docker run -p 8080:8080 \
  -v $(pwd)/zond.yml:/app/zond.yml \
  ghcr.io/spy4x/zond:latest

curl http://localhost:8080/health/metube
# ok
```

### Build the image yourself

```bash
docker build -t ghcr.io/spy4x/zond:latest .
docker run --network proxy \
  -v $(pwd)/zond.yml:/app/zond.yml \
  ghcr.io/spy4x/zond:latest
```

The container image includes a `HEALTHCHECK` that calls `zond -healthcheck`,
which connects to the listening socket. The compose healthcheck can remain a
pure HTTP probe (`wget --spider`) or be replaced with `CMD-SHELL`-less form —
either works.

## Docker Compose

```yaml
services:
  zond:
    image: ghcr.io/spy4x/zond:latest
    container_name: zond
    restart: unless-stopped
    ports:
      - "8080:8080"
    volumes:
      - ./zond.yml:/app/zond.yml:ro
    networks:
      - internal  # same network as your probes
    deploy:
      resources:
        limits:
          memory: 32M
          cpus: "0.1"
```

### Stop grace period

On `docker stop`, zond lets in-flight requests finish for the slowest target's `timeout` plus 5s,
so 10s with the default timeouts. Docker kills the container after 10s by default. If any target's
`timeout` is above `5000`, set `stop_grace_period` above that timeout plus 5s, or slow requests are
cut off on shutdown:

```yaml
services:
  zond:
    stop_grace_period: 20s  # slowest target timeout: 10000 ms → 10s + 5s, with margin
```

## Rate-limit `/health` at the proxy

`/health` and `/` have no login, by design, and every request to them probes
every target. Publish zond behind a rate limit at your reverse proxy (Traefik's
`rateLimit` middleware, nginx's `limit_req`), so a flood of requests cannot
reach your internal services through it.

## Compile (standalone)

```bash
go build -trimpath -ldflags="-s -w" -o zond ./cmd/zond
./zond
./zond -healthcheck && echo alive
```
