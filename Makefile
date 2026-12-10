.PHONY: test build-web build-linux build-all package clean

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
BIN     := bin/komunikasi-linux-amd64
PKG     := bin/komunikasi

test:
	go test ./...

build-web:
	pnpm --dir web install --frozen-lockfile
	pnpm --dir web build

build-linux:
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN) ./cmd/server

build-all: build-web build-linux

# Assemble the exact layout expected under /opt/komunikasi (see deploy/).
package: build-all
	rm -rf $(PKG) && mkdir -p $(PKG)/web
	cp $(BIN) $(PKG)/komunikasi-server
	cp -r web/dist $(PKG)/web/dist
	cp -r deploy $(PKG)/deploy
	tar -C bin -czf bin/komunikasi-$(VERSION)-linux-amd64.tar.gz komunikasi
	@echo "→ bin/komunikasi-$(VERSION)-linux-amd64.tar.gz"

clean:
	rm -rf bin web/dist
