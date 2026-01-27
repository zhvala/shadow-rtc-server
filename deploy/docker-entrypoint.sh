#!/bin/sh
set -e

IP_CHECK_INTERVAL=${IP_CHECK_INTERVAL:-300}

get_public_ip() {
    if [ -n "$PUBLIC_DOMAIN" ]; then
        wget -qO- -T 10 "https://cloudflare-dns.com/dns-query?name=${PUBLIC_DOMAIN}&type=A" \
            --header="Accept: application/dns-json" 2>/dev/null | \
            grep -o '"data":"[^"]*"' | head -1 | cut -d'"' -f4
    else
        wget -qO- -T 5 ifconfig.me 2>/dev/null || \
        wget -qO- -T 5 icanhazip.com 2>/dev/null || \
        echo ""
    fi
}

# Determine public IP
if [ -n "$PUBLIC_IP" ]; then
    MONITOR_IP=false
    echo "Using static IP: $PUBLIC_IP"
elif [ -n "$PUBLIC_DOMAIN" ]; then
    echo "Resolving IP from domain: $PUBLIC_DOMAIN"
    PUBLIC_IP=$(get_public_ip)
    if [ -z "$PUBLIC_IP" ]; then
        echo "ERROR: Could not resolve $PUBLIC_DOMAIN"
        exit 1
    fi
    echo "Resolved IP: $PUBLIC_IP"
    MONITOR_IP=true
else
    echo "Detecting public IP..."
    PUBLIC_IP=$(get_public_ip)
    if [ -z "$PUBLIC_IP" ]; then
        echo "ERROR: Could not detect public IP"
        exit 1
    fi
    echo "Detected public IP: $PUBLIC_IP"
    MONITOR_IP=true
fi

# Validate required environment variables
if [ -z "$RST_PSK" ]; then
    echo "ERROR: RST_PSK is required"
    exit 1
fi

if [ -z "$UPSTREAM_URL" ]; then
    echo "ERROR: UPSTREAM_URL is required"
    exit 1
fi

PORT=${PORT:-8802}
LISTEN_IP=${LISTEN_IP:-0.0.0.0}
CURRENT_IP="$PUBLIC_IP"

echo "============================================"
echo "Starting Shadow-RTC Server"
echo "  Listen:    $LISTEN_IP:$PORT"
echo "  Public IP: $PUBLIC_IP"
echo "  Upstream:  $UPSTREAM_URL"
echo "============================================"

# Background IP monitor
if [ "$MONITOR_IP" = "true" ]; then
    (
        while true; do
            sleep "$IP_CHECK_INTERVAL"
            NEW_IP=$(get_public_ip)
            if [ -n "$NEW_IP" ] && [ "$NEW_IP" != "$CURRENT_IP" ]; then
                echo "[IP Monitor] IP changed: $CURRENT_IP -> $NEW_IP"
                kill 1
            fi
        done
    ) &
fi

exec ./shadow-server \
    -listen-ip "$LISTEN_IP" \
    -port "$PORT" \
    -public-ip "$PUBLIC_IP" \
    -psk "$RST_PSK" \
    -upstream "$UPSTREAM_URL"
