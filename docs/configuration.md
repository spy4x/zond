# Configuration

| Option | Env var | Default | Description |
|---|---|---|---|
| `port` | `ZOND_PORT` | `8080` | HTTP listen port |
| `targets[].name` | — | required | URL slug in `/health/<name>`, must be unique |
| `targets[].url` | — | required | Internal URL to probe (Docker DNS or any) |
| `targets[].timeout` | — | `5000` | Per-target probe timeout in **milliseconds** |

Config resolution (highest priority first):
1. `ZOND_TARGETS` env var (overrides targets entirely; default timeout applies; uses target name from `name=url` pairs)
2. `ZOND_CONFIG_PATH` env var → YAML file (supports `.yml` and `.yaml`)
3. `./zond.yml` in working directory (falls back to `./zond.yaml`)

For `port`: `ZOND_PORT` env var overrides the YAML `port` field. Only `ZOND_TARGETS`
short-circuits both — when it is set, the YAML file is not consulted at all. The image sets no
`ZOND_PORT`, so `port:` in `zond.yml` applies in Docker too, and `zond -healthcheck` probes the
same resolved port.

Duplicate target names are rejected at load time (env or YAML). So are a `port` outside
1–65535 (omit it for `8080`), a negative `timeout` (omit it or use `0` for `5000`) and a
`timeout` above `3600000` (1 hour).

A target may take as long as its `timeout`: the server's write timeout is sized from the slowest
target, so a slow probe still gets its `ok` or `unreachable` answer. `GET /` and `GET /health`
probe at most 16 targets at the same time, under an overall deadline of the slowest target's
timeout plus 1 second — with more than 16 targets, slow early targets can leave later ones short
of the deadline and reported `unreachable`.

## Config file

```yaml
# zond.yml
port: 8080
targets:
  - name: metube
    url: http://hl-metube:8081/
  - name: ollama
    url: http://hl-ollama:11434/api/tags
    timeout: 10000  # ms, default 5000
  - name: grafana
    url: http://hl-grafana:3000/api/health
    timeout: 3000
```

## Environment variables

```bash
docker run -p 8080:8080 \
  -e ZOND_TARGETS="metube=http://hl-metube:8081/,ollama=http://hl-ollama:11434/api/tags" \
  ghcr.io/spy4x/zond:latest
```

Note: env var targets use the default timeout (5000ms). For custom timeouts,
use a config file.
