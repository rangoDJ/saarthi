# --- build stage ---
FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags="-s -w" -o /out/dashboard ./cmd/dashboard

# --- runtime stage ---
# distroless static: no shell, no package manager, ca-certificates bundled
# (needed for the outbound HTTPS calls plugins make to CoinGecko/Finnhub/
# Traefik/Immich/Nextcloud). Runs as root (not the :nonroot variant) so a
# plain bind-mounted host directory (docker-compose.yml uses ./data, not a
# named volume) works out of the box regardless of host-side ownership —
# the usual tradeoff self-hosted images make for that convenience.
FROM gcr.io/distroless/static-debian12
WORKDIR /app
COPY --from=build /out/dashboard /app/dashboard
COPY web/ /app/web/

EXPOSE 8090
ENTRYPOINT ["/app/dashboard"]
