# Build stage — pinned for reproducibility
FROM golang:1.25-alpine AS build

WORKDIR /src

# Cache deps separately from source for faster rebuilds.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Static, stripped, fully static binary. CGO disabled for portability.
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/zond \
    ./cmd/zond

# Runtime stage — distroless for minimal attack surface (~10MB).
# `static` variant: no shell, no wget/curl. The binary itself does
# the healthcheck via its own `-healthcheck` flag.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/zond /usr/local/bin/zond

# WORKDIR makes the relative config path ./zond.yaml resolve here,
# matching the volume mount point used in docker-compose.
WORKDIR /app

# No ENV ZOND_PORT here: it would silently override `port:` in zond.yml.
# EXPOSE only documents the default port.
EXPOSE 8080

# Self-probe: binary connects to its own listening socket.
# JSON-array form (no shell) is required because distroless-static
# has no shell. exit 0 = alive, exit 1 = dead.
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/usr/local/bin/zond", "-healthcheck"]

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/zond"]