.PHONY: test build-web build-linux build-all

test:
	go test -v ./...

build-web:
	pnpm --dir web install --frozen-lockfile || pnpm --dir web install
	pnpm --dir web build

build-linux:
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/komunikasi-linux-amd64 ./cmd/server

build-all: build-web build-linux
