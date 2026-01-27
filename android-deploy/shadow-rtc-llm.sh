#!/system/bin/sh
# Shadow-RTC LLM Client - Magisk service.d script

MODDIR=/data/adb/shadow-rtc-llm
LOGFILE=$MODDIR/client.log

# 等待网络就绪
sleep 30

# 加载配置
. $MODDIR/config.env

# 启动客户端
echo "[$(date)] Starting Shadow-RTC Client..." >> $LOGFILE
$MODDIR/client -token "$TOKEN" -psk "$PSK" -port "$PORT" >> $LOGFILE 2>&1 &

echo "[$(date)] Client started with PID $!" >> $LOGFILE
