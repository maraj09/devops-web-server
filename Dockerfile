# Stage 1: Build static Go binary
FROM golang:1.27.4-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY *.go ./
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/server .

# Stage 2: Minimal runtime image
FROM alpine:3.21

LABEL org.opencontainers.image.title="devops-web-server" \
      org.opencontainers.image.description="Go web service with Prometheus metrics and JSON logging" \
      org.opencontainers.image.version="1.0.0"

RUN adduser -D -u 10001 appuser
COPY --from=builder /out/server /usr/local/bin/server

ENV PORT=8080 \
    LOG_LEVEL=info \
    ENVIRONMENT=production \
    APP_VERSION=1.0.0

USER appuser
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/health || exit 1

ENTRYPOINT ["/usr/local/bin/server"]
