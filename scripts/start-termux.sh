#!/data/data/com.termux/files/usr/bin/bash
set -euo pipefail

LOG_DIR="${HOME}/.v2pulse"
mkdir -p "${LOG_DIR}"
PID_FILE="${LOG_DIR}/v2pulse.pid"
LOG_FILE="${LOG_DIR}/v2pulse.log"

if [ -f "${PID_FILE}" ] && kill -0 "$(cat "${PID_FILE}")" 2>/dev/null; then
  echo "V2Pulse 已在运行中 (PID $(cat "${PID_FILE}"))"
  echo "Web 控制台: http://127.0.0.1:8787"
  exit 0
fi

# 申请 Termux 唤醒锁，防止安卓锁屏后休眠断流
if command -v termux-wake-lock >/dev/null 2>&1; then
  termux-wake-lock || true
fi

nohup v2pulse "$@" > "${LOG_FILE}" 2>&1 &
NEW_PID=$!
echo "${NEW_PID}" > "${PID_FILE}"

echo "✅ V2Pulse 已在后台启动 (PID ${NEW_PID})"
echo "  Web 控制台 : http://127.0.0.1:8787"
echo "  SOCKS5 网关: 127.0.0.1:10808"
echo "  查看日志   : tail -f ${LOG_FILE}"
echo "  停止服务   : kill \$(cat ${PID_FILE})"
