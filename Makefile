VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/master2sid2/homedash/internal/version.Version=$(VERSION)
export GOFLAGS = -p=2

.PHONY: build dev test vet fmt lint docker

build: ## static binary in ./bin
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/homedash ./cmd/homedash
dev: ## serve the UI from disk: UI edits need no rebuild
	go run ./cmd/homedash -static-dir web/static -log-level debug
test:
	go test -race ./...
	node --test web/layout.test.mjs
vet:
	go vet ./...
fmt:
	gofmt -w cmd internal modules web docs
lint:
	golangci-lint run
docker:
	docker build --build-arg VERSION=$(VERSION) -t homedash:$(VERSION) -t homedash:latest .

# Maintainer targets, not needed to build the program.
-include release.mk
