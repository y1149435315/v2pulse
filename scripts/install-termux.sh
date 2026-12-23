#!/data/data/com.termux/files/usr/bin/bash
set -euo pipefail

echo "=========================================="
echo "  V2Pulse · Android Termux 一键安装脚本"
echo "=========================================="

# 1. 安装代理内核（优先 sing-box，兼容性最强，支持 VLESS/REALITY/VMess/Trojan/SS/Hysteria2/TUIC）
echo "[1/3] 更新 Termux 软件源并安装 sing-box 与 golang..."
pkg update -y
pkg install -y sing-box golang

# 如果你想改用 xray 内核，也可额外执行: pkg install -y xray

# 2. 编译 V2Pulse 单文件二进制（纯 Go 标准库，零外部依赖，离线可编）
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
echo "[2/3] 正在编译 V2Pulse (${SCRIPT_DIR})..."
cd "${SCRIPT_DIR}"
go build -trimpath -ldflags="-s -w" -o "${PREFIX}/bin/v2pulse" .

# 3. 安装快捷启动脚本
echo "[3/3] 安装启动命令 v2pulse-start..."
cp "${SCRIPT_DIR}/scripts/start-termux.sh" "${PREFIX}/bin/v2pulse-start"
chmod +x "${PREFIX}/bin/v2pulse" "${PREFIX}/bin/v2pulse-start"

echo ""
echo "✅ 安装完成！"
echo "  前台启动：v2pulse"
echo "  后台常驻（自动申请唤醒锁防杀后台）：v2pulse-start"
echo "  演示预览（无需订阅）：v2pulse --demo"
echo ""
echo "打开手机浏览器访问：http://127.0.0.1:8787"
echo "⚠️ 重要：在 v2rayNG → 设置 → 分应用代理 → 开启「绕过模式」并勾选 Termux！"
