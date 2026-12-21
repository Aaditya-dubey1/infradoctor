#!/usr/bin/env sh
# Run in Linux/WSL from an environment you own or are authorized to inspect.
set -eu
cd "$(dirname "$0")/.."
go version
go env GOOS GOARCH
test -z "$(gofmt -l cmd internal)"
go mod tidy
go vet ./...
go test -race -coverprofile=coverage.out ./...
mkdir -p bin
go build -trimpath -o bin/infradoctor ./cmd/infradoctor
./bin/infradoctor --version
./bin/infradoctor --config config.example.json --check-config
./bin/infradoctor --demo --format text
./bin/infradoctor --redact --run-timeout 30s --format json
printf '\nReview the real local observations above; UNKNOWN is not healthy.\n'
