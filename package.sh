#!/bin/sh
set -eu

cd "$(dirname "$0")"
rm -rf dist
mkdir -p dist/arm64 dist/armhf
export CGO_ENABLED=0 GOOS=linux
GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o dist/arm64/aircast-pi-camera ./cmd/aircast-pi-camera
GOARCH=arm GOARM=7 go build -trimpath -ldflags='-s -w' -o dist/armhf/aircast-pi-camera ./cmd/aircast-pi-camera
cp extension.json icon.svg dist/
unset CGO_ENABLED GOOS
go run github.com/aircast-one/aircast-cli/cmd/aircast-cli@v0.1.1-0.20261229083325-c3a089f64ea5 "${1:-check}" dist
