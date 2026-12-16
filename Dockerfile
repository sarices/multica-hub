# syntax=docker/dockerfile:1

FROM node:22-alpine AS web-builder
ARG NPM_REGISTRY=https://registry.npmjs.org
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm config set registry "$NPM_REGISTRY" && npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.24-alpine AS backend-builder
WORKDIR /src/backend
ARG VERSION=dev
ARG GOPROXY=https://mirrors.tencent.com/go,https://proxy.golang.org,direct
COPY backend/go.mod backend/go.sum ./
RUN GOPROXY="$GOPROXY" go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux GOPROXY="$GOPROXY" go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/multica-hub ./cmd/server

FROM alpine:3.20 AS runtime
ARG ALPINE_MIRROR=https://mirrors.aliyun.com
RUN sed -i "s|https://dl-cdn.alpinelinux.org|${ALPINE_MIRROR}|g" /etc/apk/repositories \
    && apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 hub \
    && adduser -S -D -H -u 10001 -G hub hub
WORKDIR /app
COPY --from=backend-builder /out/multica-hub /app/multica-hub
COPY --from=web-builder /src/web/dist /app/web/dist
RUN mkdir -p /app/data && chown -R 10001:10001 /app/data
ENV HUB_ADDR=0.0.0.0:3100 \
    HUB_DATA_DIR=/app/data \
    HUB_STATIC_DIR=/app/web/dist
EXPOSE 3100
USER 10001:10001
HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=5 \
  CMD wget -q -O /dev/null http://127.0.0.1:3100/healthz || exit 1
ENTRYPOINT ["/app/multica-hub"]
