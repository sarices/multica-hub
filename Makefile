SHELL := /bin/sh

VERSION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
HUB_PORT ?= 3100

.PHONY: dev-backend dev-frontend install-frontend typecheck test build build-frontend build-backend preview compose-up compose-down

dev-backend:
	cd backend && go run ./cmd/server

dev-frontend:
	cd web && npm run dev

install-frontend:
	cd web && npm ci

typecheck:
	cd web && npm run typecheck

test:
	cd backend && go test -race ./...
	cd web && npm run typecheck

build-frontend:
	cd web && npm run build

build-backend:
	mkdir -p bin
	cd backend && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o ../bin/multica-hub ./cmd/server

build: build-frontend build-backend

preview: build
	HUB_STATIC_DIR=web/dist ./bin/multica-hub

compose-up:
	HUB_PORT=$(HUB_PORT) docker compose up --build -d

compose-down:
	docker compose down
