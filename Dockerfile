FROM golang:1.23-alpine

RUN apk add --no-cache ca-certificates git

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build \
    -ldflags="-X main.version=1.0.0 -X main.buildTime=$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
    -o client \
    cmd/client/main.go

RUN mkdir -p /app/data /app/logs /app/state /app/configs

RUN addgroup -S -g 1001 appgroup && \
    adduser -S -u 1001 -G appgroup appuser && \
    chown -R appuser:appgroup /app

COPY configs/config.yaml /app/configs/config.yaml

USER appuser

ENV CLIENT_SERVER_URL="" \
    CLIENT_SERVER_API_URL="" \
    CLIENT_CLIENT_ID="client-001" \
    CLIENT_CLIENT_DATA_DIR="/app/data" \
    CLIENT_LOGGING_LEVEL="info" \
    CLIENT_LOGGING_FILE="/app/logs/client.log" \
    CLIENT_UPLOAD_CHUNKED_UPLOAD_THRESHOLD="524288000" \
    CLIENT_UPLOAD_CHUNKED_UPLOAD_CHUNK_SIZE="5242880" \
    CLIENT_UPLOAD_CHUNKED_UPLOAD_ENABLE_RESUME="true" \
    CLIENT_CONNECTION_RECONNECT_ATTEMPTS="5"

VOLUME ["/app/data", "/app/logs", "/app/state"]

ENTRYPOINT ["/app/client"]
CMD ["--config", "/app/configs/config.yaml"]
