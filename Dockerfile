# syntax=docker/dockerfile:1

# ---- Build stage -----------------------------------------------------------
FROM golang:1.26-bookworm AS build
WORKDIR /src

# Cache dependencies first for fast incremental builds.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# Static, stripped binary; CGO disabled for a minimal runtime image.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# ---- Runtime stage ---------------------------------------------------------
# Distroless: no shell, minimal attack surface, runs as nonroot.
FROM gcr.io/distroless/static-debian12:nonroot AS runtime
WORKDIR /app
COPY --from=build /out/server /app/server

# gRPC, REST, and metrics ports.
EXPOSE 9090 8080 9091
USER nonroot:nonroot
ENTRYPOINT ["/app/server"]
