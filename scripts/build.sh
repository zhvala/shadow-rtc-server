#!/bin/bash

set -e

VERSION=${VERSION:-"0.1.0"}
BUILD_TIME=$(date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS="-X main.Version=$VERSION -X main.BuildTime=$BUILD_TIME -s -w"

echo "Building shadow-rtc version $VERSION..."

# 创建输出目录
mkdir -p bin

# 构建服务端 (路由器 amd64)
echo "Building server for linux/amd64..."
GOOS=linux GOARCH=amd64 go build -ldflags "$LDFLAGS" \
    -o bin/server-linux-amd64 ./cmd/server

# 构建客户端 (安卓 arm64)
echo "Building client for linux/arm64 (Android)..."
GOOS=linux GOARCH=arm64 go build -ldflags "$LDFLAGS" \
    -o bin/client-linux-arm64 ./cmd/client

# 可选: 构建本地测试版本
echo "Building local test binaries..."
go build -ldflags "$LDFLAGS" -o bin/server ./cmd/server
go build -ldflags "$LDFLAGS" -o bin/client ./cmd/client

echo ""
echo "Build complete!"
echo "Output files:"
ls -la bin/
echo ""
echo "Server (router):  bin/server-linux-amd64"
echo "Client (Android): bin/client-linux-arm64"

# Additional configuration added

# Modified at 2026-01-28T07:42:41.418907

# Modified at 2026-01-28T07:42:41.510472

# Additional configuration added
