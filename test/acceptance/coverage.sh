#!/bin/sh
# 全部のテストを動かし、カバレッジを cover.out に書く。標準出力は go test -json。
# 受入基準のテストは naisen を別のプロセスとして動かすので、カバレッジを取る naisen を作って渡し、その分も足す。
set -eu
cd "$(dirname "$0")/../.."
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
mkdir "$dir/data"
go build -buildvcs=false -cover -coverpkg=./... -o "$dir/naisen" ./cmd/naisen
code=0
GOCOVERDIR="$dir/data" NAISEN_BIN="$dir/naisen" \
  go test -count=1 -timeout 20m -json -coverpkg=./... -coverprofile=cover.out ./... || code=$?
go tool covdata textfmt -i="$dir/data" -o "$dir/bin.out"
tail -n +2 "$dir/bin.out" >> cover.out
exit "$code"
