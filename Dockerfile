# syntax=docker/dockerfile:1

FROM node:22-bookworm-slim AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.24-alpine AS backend-builder
WORKDIR /src/backend
ARG VERSION=dev
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/multica-hub ./cmd/server

FROM alpine:3.22 AS runtime
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 hub \
    && adduser -S -D -H -u 10001 -G hub hub \
    && mkdir -p /data \
    && chown 10001:10001 /data
WORKDIR /app
COPY --from=backend-builder /out/multica-hub /app/multica-hub
COPY --from=web-builder /src/web/dist /app/web/dist
ENV HUB_ADDR=0.0.0.0:8080 \
    HUB_STATIC_DIR=/app/web/dist \
    HUB_DATA_DIR=/data
EXPOSE 8080
USER 10001:10001
HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=5 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/api/health || exit 1
ENTRYPOINT ["/app/multica-hub"]
