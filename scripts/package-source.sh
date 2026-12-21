#!/usr/bin/env sh
# Build a portable source ZIP. Uses git archive for a committed tree; otherwise
# zips the working tree without local-only evidence, binaries or reports.
set -eu
cd "$(dirname "$0")/.."
mkdir -p dist
out=dist/infradoctor-source.zip
rm -f "$out"
if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
	git archive --format=zip -o "$out" HEAD
else
	zip -qr "$out" . -x '.git/*' '.review/*' 'bin/*' 'dist/*' 'reports/*' '*coverage*.out' '*.test' 'report.html' 'report.json' 'infradoctor'
fi
sha256sum "$out"
