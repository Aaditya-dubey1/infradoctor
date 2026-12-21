# Development and release helpers. Requires Go 1.22+; `race` also needs cgo and a C compiler.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PKG     := ./cmd/infradoctor

.PHONY: check fmt vet test race fuzz build demo verify clean

check: fmt vet test

fmt:
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; echo 'run: gofmt -w cmd internal'; exit 1; }

vet:
	go vet ./...

test:
	go test -cover ./...

race:
	go test -race ./...

fuzz:
	go test -run '^$$' -fuzz '^FuzzParseConfig$$' -fuzztime 20s ./internal/doctor
	go test -run '^$$' -fuzz '^FuzzHostParsers$$' -fuzztime 20s ./internal/doctor
	go test -run '^$$' -fuzz '^FuzzStorageArithmetic$$' -fuzztime 10s ./internal/doctor

# Static Linux binaries and checksums, as the release workflow builds them.
build:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/infradoctor-linux-amd64 $(PKG)
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/infradoctor-linux-arm64 $(PKG)
	cd dist && sha256sum infradoctor-linux-amd64 infradoctor-linux-arm64 > SHA256SUMS

# Regenerate the committed synthetic examples with the real renderer.
demo:
	sh scripts/render-demo.sh

# Full Linux release verification, including race tests and a host smoke run.
verify:
	sh scripts/verify.sh

clean:
	rm -rf bin dist coverage.out
