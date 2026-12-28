VERSION ?= dev
HOST ?= docker

.PHONY: tools ui build run phone test image

tools:
	./scripts/fetch-tools.sh

ui:
	cd web && npm ci --no-fund --no-audit && npm run build
	touch internal/webui/dist/.gitkeep

build: ui
	go build -o bin/doggofon ./cmd/doggofon

# This Mac only: http://localhost:8470
run: build
	DOGGOFON_TESTDATA=testdata ./bin/doggofon

# Also reachable from the home network, so a phone can film. Protected by an access key.
phone: build
	DOGGOFON_LAN=1 DOGGOFON_TESTDATA=testdata ./bin/doggofon

test:
	go vet ./... && go test ./...
	cd web && npm run lint && npx tsc --noEmit

# The container, built on the Docker host itself: make image VERSION=0.1.0 HOST=docker
image:
	./scripts/build-image.sh $(HOST) $(VERSION)
