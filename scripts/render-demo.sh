#!/usr/bin/env sh
set -eu
cd "$(dirname "$0")/.."
mkdir -p bin
go build -trimpath -o bin/infradoctor ./cmd/infradoctor
# Only these committed synthetic samples are intentionally regenerated.
./bin/infradoctor --demo --format html > examples/demo-report.html
./bin/infradoctor --demo --format json > examples/demo-report.json
