#!/bin/sh
# The gate is now `pitwall gate`; this path stays for the hook settings that name it.
binary="$(dirname "$(readlink -f "$0")")/../build/pitwall"
[ -x "$binary" ] || { echo "pitwall: no binary at $binary; build it with: go build -o build/pitwall ./cmd/pitwall" >&2; exit 1; }
exec "$binary" gate "$@"
