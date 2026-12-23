#!/usr/bin/env bash
set -euo pipefail

mkdir -p dist

echo "Building linux/amd64..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/v2pulse-linux-amd64 .

echo "Building linux/arm64 (Android Termux aarch64 compatible)..."
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/v2pulse-android-arm64 .

ls -lh dist/
