# Shadow RTC Server

Enable mobile devices to securely access API services deployed on home LANs **without domain names or TLS certificates**.

## What Problem Does It Solve?

```
┌─────────────────┐                         ┌─────────────────┐
│  Mobile LLM App │ ──── HTTPS? ────────▶   │  Home API       │
│                 │                         │  192.168.x.x    │
└─────────────────┘                         └─────────────────┘
        ❌ Failure reasons:
        1. Android prohibits non-localhost HTTP requests
        2. No domain → cannot apply for TLS certificate
        3. Self-signed certificate → App doesn't trust it
```

**Shadow RTC Solution:**

```
┌─────────────┐   localhost   ┌─────────────┐   WebRTC    ┌─────────────┐   HTTP    ┌─────────────┐
│  LLM App    │ ───────────▶  │  Client     │ ─────────▶  │  Server     │ ───────▶  │  Local API  │
│  (Phone)    │ http://127..  │  (Phone)    │  DTLS       │  (Router)   │           │  Ollama etc │
└─────────────┘               └─────────────┘             └─────────────┘           └─────────────┘
      ✅ Valid                       ✅ Auto-encryption           ✅ No certificates
```

## Quick Start

### 1. Start Server on Router/VPS

```bash
./shadow-server -public-ip YOUR_PUBLIC_IP -upstream http://192.168.x.x:11434 -psk "your-secret-key"
```

### 2. Start Client on Phone/Computer

```bash
./shadow-client -server YOUR_PUBLIC_IP:8802 -psk "your-secret-key" -port 8080
```

### 3. Configure LLM App

| Setting | Value |
|---------|-------|
| API Base URL | `http://127.0.0.1:8080` |
| API Key | Your upstream service API Key |
| Model | Model supported by upstream |

## Why WebRTC?

| Requirement | How WebRTC Satisfies |
|-------------|---------------------|
| No domain/certificate | DTLS self-signed certificate, verified by fingerprint |
| Android HTTP limit | Client listens on localhost, bypasses restrictions |
| Encrypted transmission | DataChannel has built-in DTLS encryption |
| NAT traversal | ICE protocol natively supports it |

## Architecture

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

**Data Flow:**
1. LLM app sends HTTP request to local shadow-client (`http://127.0.0.1:8080`)
2. Client encrypts and transmits via WebRTC DataChannel to Server
3. Server forwards request to upstream API and returns response
4. Response returns via the same encrypted channel

## Why Local HTTP API?

Android enforces network security policy:

| Connection Type | Allowed | Reason |
|-----------------|---------|--------|
| `http://api.openai.com` | ❌ | Plaintext HTTP not allowed |
| `https://api.openai.com` | ✅ | HTTPS required |
| `http://192.168.x.x` | ❌ | Private IP HTTP forbidden by default |
| `http://localhost` | ✅ | Loopback exception |

Shadow Client listens on `localhost:8080`, using loopback exception to bypass restrictions.

## Build

```bash
# Linux AMD64 (Router/VPS)
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o shadow-server ./cmd/server

# Linux ARM64 (Android)
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="-s -w" -o shadow-client ./cmd/client
```

## Deployment

### Server (Router/VPS)

```bash
./shadow-server \
    -public-ip 203.0.113.1 \
    -upstream http://192.168.2.100:11434 \
    -psk "your-secret-key" \
    -port 8802
```

Parameters:
- `-public-ip`: Server public IP
- `-upstream`: Internal network API address
- `-psk`: Pre-shared key
- `-port`: Listen port (default 8802)

### Client (Android/Magisk)

```bash
# Deploy to phone
adb shell "su -c 'mkdir -p /data/adb/shadow-rtc-llm'"
adb push shadow-client /data/local/tmp/client
adb shell "su -c 'mv /data/local/tmp/client /data/adb/shadow-rtc-llm/client'"
adb shell "su -c 'chmod 755 /data/adb/shadow-rtc-llm/client'"

# Start
adb shell "su -c '/data/adb/shadow-rtc-llm/client -server YOUR_IP:8802 -psk YOUR_PSK -port 8080 &'"
```

Boot auto-start: Create `/data/adb/service.d/shadow-rtc-llm.sh`

## Using Third-Party LLM Clients

Shadow RTC is a transparent proxy, supporting all OpenAI-compatible clients:

- **ChatBox** (Desktop/Mobile)
- **OpenCat** (iOS/macOS)
- **BotGem** (Android)
- **Cursor** (IDE)
- **Continue** (VS Code)

Configuration example:
```
API Base URL: http://127.0.0.1:8080
API Key: sk-your-upstream-api-key
```

**Note**: API Key is the upstream service's key, not PSK. PSK is used for authentication between Client and Server.

## Features

- **Single-port design**: HTTP and ICE protocols share the same TCP port
- **Auto-reconnect**: Automatically refresh Token and reconnect after disconnection
- **Multi-client**: Supports multiple concurrent client connections
- **Rate limiting**: Token bucket algorithm prevents abuse
- **Message chunking**: Automatically handles messages larger than 16KB

## Configuration Files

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

## Troubleshooting

| Problem | Solution |
|---------|----------|
| Token fetch failed | Check if Server is running, PSK matches |
| Connection timeout | Check if firewall allows UDP/TCP ports |
| ICE failed | Try TCP fallback, check NAT settings |
| Permission denied (Android) | Ensure binary has execute permission (`chmod 755`) |
| Network unreachable (Android) | Add `sleep 30` in startup script to wait for network |

## Security Notes

1. **PSK**: Use strong password, Client and Server must match
2. **Token expiration**: Token has TTL, Client will auto-refresh
3. **Firewall**: Only need to open Server port (default 8802)
4. **Encryption**: WebRTC DataChannel uses DTLS encryption

## About SNI Configuration

Server supports SNI configuration (`-sni` flag), originally intended to reduce packet dropping by setting well-known service SNI. However, due to pion/webrtc v4 library limitations, this configuration **actually does not take effect**. For this feature, a custom WebRTC implementation is needed.

## Limitations

- Single upstream: Currently only supports one upstream API URL
- DataChannel size: Messages over 16KB are automatically chunked
- SNI configuration: Not effective due to library limitations

## Dependencies

- Go 1.21+
- [pion/webrtc v4](https://github.com/pion/webrtc)

## License

MIT License

# Additional configuration added

# Modified at 2026-01-28T07:45:26.445417

# Modified at 2026-01-28T07:45:26.470763

# Additional configuration added



# Modified at 2026-01-28T07:48:32.075117

# Additional configuration added
