# Shadow RTC Server

让移动设备在**没有域名、没有 TLS 证书**的情况下，安全访问部署在家庭局域网中的 API 服务。

## 解决什么问题？

```
┌─────────────────┐                         ┌─────────────────┐
│  手机 LLM App   │ ──── HTTPS? ────────▶   │  家里的 API     │
│                 │                         │  192.168.x.x    │
└─────────────────┘                         └─────────────────┘
        ❌ 失败原因：
        1. Android 禁止非 localhost 的 HTTP 请求
        2. 没有域名 → 无法申请 TLS 证书
        3. 自签名证书 → App 不信任
```

**Shadow RTC 的解决方案：**

```
┌─────────────┐   localhost   ┌─────────────┐   WebRTC    ┌─────────────┐   HTTP    ┌─────────────┐
│  LLM App    │ ───────────▶  │  Client     │ ─────────▶  │  Server     │ ───────▶  │  本地 API   │
│  (手机)     │ http://127..  │  (手机后台)  │  DTLS加密   │  (路由器)    │           │  Ollama等   │
└─────────────┘               └─────────────┘             └─────────────┘           └─────────────┘
      ✅ 合法                      ✅ 自动加密                 ✅ 无需证书
```

## Quick Start

### 1. 在路由器/VPS 上启动 Server

```bash
./shadow-server -public-ip YOUR_PUBLIC_IP -upstream http://192.168.x.x:11434 -psk "your-secret-key"
```

### 2. 在手机/电脑上启动 Client

```bash
./shadow-client -server YOUR_PUBLIC_IP:8802 -psk "your-secret-key" -port 8080
```

### 3. 配置 LLM 应用

| 设置 | 值 |
|------|-----|
| API Base URL | `http://127.0.0.1:8080` |
| API Key | 你的上游服务 API Key |
| Model | 上游服务支持的模型 |

## 为什么选择 WebRTC？

| 需求 | WebRTC 如何满足 |
|------|----------------|
| 无域名/证书 | DTLS 自签名证书，通过 fingerprint 验证 |
| Android HTTP 限制 | Client 监听 localhost，绕过限制 |
| 加密传输 | DataChannel 内置 DTLS 加密 |
| NAT 穿透 | ICE 协议天然支持 |

## 架构说明

```
┌─────────────────┐     ┌──────────────────┐     ┌─────────────────┐
│  Android/LLM    │────▶│  Shadow Client   │────▶│  Shadow Server  │
│  Application    │ HTTP│  (Local Machine) │WebRTC│  (Router/VPS)   │
└─────────────────┘     └──────────────────┘     └─────────────────┘
                                                          │
                                                          ▼
                                                 ┌─────────────────┐
                                                 │  Upstream API    │
                                                 │  (Ollama/vLLM)   │
                                                 └─────────────────┘
```

**数据流：**
1. LLM 应用发送 HTTP 请求到本地 shadow-client (`http://127.0.0.1:8080`)
2. Client 通过 WebRTC DataChannel 加密传输到 Server
3. Server 转发请求到上游 API，返回响应
4. 响应通过同一加密通道返回

## 为什么需要本地 HTTP API？

Android 强制要求网络安全策略：

| 连接类型 | 是否允许 | 原因 |
|---------|---------|------|
| `http://api.openai.com` | ❌ | 明文 HTTP 不允许 |
| `https://api.openai.com` | ✅ | HTTPS 必需 |
| `http://192.168.x.x` | ❌ | 私有 IP HTTP 默认禁止 |
| `http://localhost` | ✅ | Loopback 例外 |

Shadow Client 监听 `localhost:8080`，利用 loopback 例外绕过限制。

## 编译

```bash
# Linux AMD64 (路由器/VPS)
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o shadow-server ./cmd/server

# Linux ARM64 (Android)
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="-s -w" -o shadow-client ./cmd/client
```

## 部署

### Server (路由器/VPS)

```bash
./shadow-server \
    -public-ip 203.0.113.1 \
    -upstream http://192.168.2.100:11434 \
    -psk "your-secret-key" \
    -port 8802
```

参数说明：
- `-public-ip`: 服务器公网 IP
- `-upstream`: 内网 API 地址
- `-psk`: 预共享密钥
- `-port`: 监听端口 (默认 8802)

### Client (Android/Magisk)

```bash
# 部署到手机
adb shell "su -c 'mkdir -p /data/adb/shadow-rtc-llm'"
adb push shadow-client /data/local/tmp/client
adb shell "su -c 'mv /data/local/tmp/client /data/adb/shadow-rtc-llm/client'"
adb shell "su -c 'chmod 755 /data/adb/shadow-rtc-llm/client'"

# 启动
adb shell "su -c '/data/adb/shadow-rtc-llm/client -server YOUR_IP:8802 -psk YOUR_PSK -port 8080 &'"
```

开机自启：创建 `/data/adb/service.d/shadow-rtc-llm.sh`

## 使用第三方 LLM 客户端

Shadow RTC 是透明代理，支持所有 OpenAI 兼容客户端：

- **ChatBox** (Desktop/Mobile)
- **OpenCat** (iOS/macOS)
- **BotGem** (Android)
- **Cursor** (IDE)
- **Continue** (VS Code)

配置示例：
```
API Base URL: http://127.0.0.1:8080
API Key: sk-your-upstream-api-key
```

**注意**：API Key 是上游服务的密钥，不是 PSK。PSK 用于 Client 和 Server 之间的认证。

## 功能特性

- **单端口设计**: HTTP 和 ICE 协议复用同一 TCP 端口
- **自动重连**: 断线后自动刷新 Token 重连
- **多客户端**: 支持多个客户端同时连接
- **速率限制**: Token bucket 算法防止滥用
- **消息分片**: 自动处理超过 16KB 的大消息

## 配置文件

### Client (`configs/client.yaml`)

```yaml
client:
  local_port: 8080

security:
  psk: "your-secret-key"
```

### Server (`configs/server.yaml`)

```yaml
server:
  listen_ip: "0.0.0.0"
  port: 8802
  public_ip: "203.0.113.1"

security:
  psk: "your-secret-key"

upstream:
  url: "http://192.168.2.100:11434"
```

## 故障排除

| 问题 | 解决方案 |
|------|---------|
| Token fetch failed | 检查 Server 是否运行，PSK 是否匹配 |
| Connection timeout | 检查防火墙是否开放 UDP/TCP 端口 |
| ICE failed | 尝试 TCP fallback，检查 NAT 设置 |
| Permission denied (Android) | 确保二进制有执行权限 (`chmod 755`) |
| Network unreachable (Android) | 启动脚本加 `sleep 30` 等待网络就绪 |

## 安全说明

1. **PSK**: 使用强密码，Client 和 Server 必须一致
2. **Token 过期**: Token 有时效限制，Client 会自动刷新
3. **防火墙**: 只需开放 Server 端口 (默认 8802)
4. **加密**: WebRTC DataChannel 使用 DTLS 加密

## 关于 SNI 配置

Server 支持配置 SNI 参数（`-sni` 标志），原本希望通过设置知名服务的 SNI 来减少运营商对数据包的丢弃。但由于 pion/webrtc v4 库的限制，该配置**实际上不会生效**。如需此功能，需要使用自定义 WebRTC 实现。

## 限制

- 单一上游：目前只支持一个上游 API URL
- DataChannel 大小：超过 16KB 的消息会自动分片
- SNI 配置：由于库限制暂不生效

## 依赖

- Go 1.21+
- [pion/webrtc v4](https://github.com/pion/webrtc)

## License

MIT License



# Modified at 2026-01-28T07:42:41.387403

# Additional configuration added

# Modified at 2026-01-28T07:42:41.477400

# Additional configuration added

# Modified at 2026-01-28T07:45:26.532128

# Modified at 2026-01-28T07:45:26.623974

# Modified at 2026-01-28T07:45:26.644236

# Modified at 2026-01-28T07:48:32.032672
