FROM golang:1.24.6-bookworm AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN GOTOOLCHAIN=local go mod download
COPY . .
RUN CGO_ENABLED=0 GOTOOLCHAIN=local go build -trimpath -ldflags="-s -w" -o /out/crossreach-server ./cmd/server

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=build /out/crossreach-server /usr/local/bin/crossreach-server
RUN mkdir -p /data && chown 65532:65532 /data
USER 65532:65532
ENV CROSSREACH_HTTP_ADDR=:8080 \
    CROSSREACH_DATABASE_PATH=/data/crossreach.db
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=2s --start-period=5s --retries=12 \
  CMD curl -fsS http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["crossreach-server"]
