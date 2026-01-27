#!/bin/bash

set -e

CLIENT_BIN="${CLIENT_BIN:-bin/client-linux-arm64}"
CONFIG_FILE="${CONFIG_FILE:-configs/client.yaml}"
TARGET_DIR="/data/local/tmp/shadow-rtc"

echo "Deploying to Android device..."

# 检查二进制文件是否存在
if [ ! -f "$CLIENT_BIN" ]; then
    echo "Error: $CLIENT_BIN not found. Run scripts/build.sh first."
    exit 1
fi

# 检查 adb 连接
if ! adb devices | grep -q "device$"; then
    echo "Error: No Android device connected."
    exit 1
fi

# 创建目标目录
echo "Creating target directory..."
adb shell "mkdir -p $TARGET_DIR"

# 推送二进制文件
echo "Pushing client binary..."
adb push "$CLIENT_BIN" "$TARGET_DIR/client"
adb shell "chmod +x $TARGET_DIR/client"

# 推送配置文件
if [ -f "$CONFIG_FILE" ]; then
    echo "Pushing config file..."
    adb push "$CONFIG_FILE" "$TARGET_DIR/client.yaml"
fi

echo ""
echo "Deployment complete!"
echo ""
echo "To run the client:"
echo "  adb shell '$TARGET_DIR/client -token <YOUR_TOKEN>'"
echo ""
echo "Or with config file:"
echo "  adb shell '$TARGET_DIR/client -config $TARGET_DIR/client.yaml -token <YOUR_TOKEN>'"
echo ""
echo "The client will start an HTTP server on localhost:8080 on the device."
