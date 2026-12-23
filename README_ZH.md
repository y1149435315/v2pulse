# V2Pulse

<p align="center">
  <strong>多客户端通用的代理节点实时延迟监控、<code>ipx.al</code> IP 质量评分、按国家分组与毫秒级零断连切换网关</strong>
</p>

<p align="center">
  <a href="./README.md">English</a> | <strong>简体中文</strong>
</p>

---

**V2Pulse** 是一款专为 **Android Termux**（同时支持 Linux / macOS / Windows）打造的轻量级本地代理网关与移动端 Web 控制台。纯 Go 标准库实现、零外部依赖、单文件静态二进制（约 6.7 MB，已内嵌 Web 界面），全面兼容 **Clash / FlClash / Mihomo / Clash Verge**、**v2rayNG / v2rayN**、**sing-box / NekoBox / Hiddify**、**Shadowrocket / Karing**、**Surge / Surfboard / Loon** 等主流 VPN 客户端。

## 核心功能

- **多格式订阅自动识别导入**
  自动解析 **Clash / Mihomo YAML**（兼容块状与机场常见的行内 `{...}` 语法）、**v2rayNG / Shadowrocket Base64 与分享链接**、**sing-box JSON**、**Surge `[Proxy]`** 配置，支持 `VLESS`（含 REALITY）、`VMess`、`Trojan`、`Shadowsocks`、`Hysteria2`、`TUIC`、`SOCKS5`、`HTTP` 协议，并自动过滤「剩余流量/到期时间」等占位节点。
- **实时延迟与稳定性监控**
  后台定时并发测试全部节点的真实 HTTP 延迟（默认 `https://cp.cloudflare.com/generate_204`），记录近 24 次波动柱状图、平均延迟、抖动与丢包率，通过 SSE 实时推送到前端。
- **本地直连 `ipx.al` IP 质量评分（绝不泄露订阅）**
  完全在你的手机/电脑本地经由每个代理节点直连 `https://ipx.al/json`，**不向任何第三方网站上传你的订阅链接**，完整呈现：
  - 0–100 健康分与等级（`A+ 极佳` / `A 良好` / `B 一般` / `C 较差` / `D 高风险`）
  - 原生 IP / 广播 IP 判定（注册国 → 实际使用国）
  - IP 类型识别（家宽 / 移动 / 教育网 / 企业 / 疑似伪家宽 / 机房）
  - Cloudflare Radar 人类流量占比、13 项 DNSBL 黑名单与 5 大风险维度明细
  - 按出口 IP 共享 6 小时本地缓存（多条中转共享同一出口 IP 时不会重复刷接口）；`ipx.al` 不可达时自动降级到 `ip-api.com` 备用评分。
- **按真实出口国家自动分组**
  导入时先按国旗/名称预分组，完成 `ipx.al` 检测后自动校准为**真实出口国家**；支持地区卡片统计、关键词/IP/ASN 搜索，以及「仅在线 / 仅原生 / 仅家宽」快捷筛选。
- **毫秒级零重启切换节点**
  底层仅运行 1 个 `sing-box`（或 `xray`）进程 + 单端口用户名多路复用（手机内存占用极低），对外暴露固定本地 SOCKS5（`127.0.0.1:18080`）和 HTTP（`127.0.0.1:18081`）入口。在手机浏览器点击任意节点或国家「⚡ 切最优」即可原子切换出口，**Clash / v2rayNG 全程无需断开重连**。支持手动锁定、指定国家自动择优、全局自动择优与断线自动故障转移。
- **全主流客户端一键导出**
  - **Clash / FlClash / Mihomo / Clash Verge**：`/sub/clash/gateway`、`/sub/clash/all`、`/sub/clash/country/JP`（自动按国家生成 `proxy-groups` 与 `url-test`）
  - **v2rayNG / v2rayN / Shadowrocket / Karing**：`/sub/gateway`、`/sub/all`、`/sub/country/JP`
  - **sing-box / NekoBox / Hiddify / SFI**：`/sub/singbox/gateway`、`/sub/singbox/all`、`/sub/singbox/country/JP`
  - **Surge / Surfboard / Loon**：`/sub/surge/gateway`、`/sub/surge/all`
  - 支持过滤参数：`?minScore=70`（只保留健康分 ≥ 70 的纯净节点）、`?online=1`（过滤离线节点）、`?raw=1`（明文输出）。

---

## 安卓手机 Termux 完整使用教程

> 请从 [F-Droid](https://f-droid.org/packages/com.termux/) 或 [Termux GitHub Releases](https://github.com/termux/termux-app/releases) 下载新版 Termux（不要用 Google Play 的旧版）。

### 第 1 步：在 Termux 安装并启动 V2Pulse

```bash
pkg update -y && pkg install -y git
git clone https://github.com/y1149435315/v2pulse.git
cd v2pulse

# 自动安装 sing-box 与 golang，编译并安装快捷启动命令
bash scripts/install-termux.sh

# 后台常驻启动（自动申请 termux-wake-lock 防安卓锁屏杀后台）
v2pulse-start
```

> 第一次想先看看界面效果，可以运行演示模式：`v2pulse --demo`

启动后，打开手机浏览器访问：**`http://127.0.0.1:8787`**

### 第 2 步：在网页里导入你原来的订阅

1. 切换到 **「订阅管理」**，直接粘贴你原来的机场订阅链接（Clash / v2rayNG / sing-box 链接全都支持，或者直接粘贴节点文本）。
2. 点 **「导入并开始监控」**，回到 **「节点监控」** 页：
   - 延迟会自动开始并发检测；
   - 点击右上角 **「🛡️ 测质量」** 开始逐个通过节点查 `ipx.al` 评分并自动按真实出口国家分组。

### 第 3 步：把你的 VPN App 接入 V2Pulse（只需配置 1 次）

**核心防环路原则**：一定要在你的 VPN App 的「分应用代理」里**排除/绕过 Termux**，这样 Termux 里的 `sing-box` 直连外网节点，手机其他所有 App 走 VPN App → 本地 `127.0.0.1:18080` → V2Pulse 网关，绝不死循环。

#### A. 使用 Clash（FlClash / ClashMetaForAndroid / Clash Verge）
1. **排除 Termux**：在 FlClash / ClashMetaForAndroid 打开 **设置 → 访问控制（分应用代理）** → 选 **黑名单 / 排除模式** → 勾选 **Termux**。
2. **一键导入网关**：在手机浏览器 `http://127.0.0.1:8787` 切到 **「接入客户端」→ Clash**，点 **「一键拉起 Clash 导入」**（或复制 `http://127.0.0.1:8787/sub/clash/gateway` 添加订阅）。
3. **开始使用**：在 Clash 策略组选中 **⚡ V2Pulse 智能网关**（或直接选某个国家的 `🇯🇵 日本 · 自动优选`）并开启连接。

#### B. 使用 v2rayNG
1. **绕过 Termux**：打开 **v2rayNG → 左上角菜单 → 设置 → 分应用代理** → 开启分应用代理 → 勾选 **绕过模式** → 勾选 **Termux**。
2. **导入网关**：在浏览器切到 **「接入客户端」→ v2rayNG**，复制 `http://127.0.0.1:8787/sub/gateway` 添加到 v2rayNG 订阅并更新。
3. **开始使用**：选中 **⚡ V2Pulse 智能网关** 点右下角连接即可。

#### C. 使用 sing-box / NekoBox / Hiddify / Surfboard
1. 在 App 的分应用代理里绕过 **Termux**。
2. 在 **「接入客户端」** 选择对应 App，导入生成的专属网关订阅（`/sub/singbox/gateway` 或 `/sub/surge/gateway`）即可。

#### D. iPhone（Shadowrocket / Surge / Loon）或电脑局域网共用
启动时加上 `-lan` 参数：`v2pulse-start -lan`（或在 Web 面板「设置」开启「允许局域网访问」并重启），然后用其他设备访问 `http://<手机局域网IP>:8787` 复制对应的订阅链接导入即可。

---

## 电脑 / Linux 服务器运行

```bash
# 确保系统已安装 sing-box 或 xray，然后编译运行：
go build -o v2pulse .
./v2pulse
```

交叉编译 Linux `amd64` 与 Android Termux `arm64` 静态二进制：

```bash
./build.sh
```

## 常用命令行参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-web` | `127.0.0.1:8787` | Web 控制台与订阅导出监听地址 |
| `-socks` | `127.0.0.1:18080` | 本地固定 SOCKS5 网关地址 |
| `-http` | `127.0.0.1:18081` | 本地固定 HTTP/HTTPS 代理地址 |
| `-data` | `~/.v2pulse` | 配置、节点历史与 IP 评分缓存目录 |
| `-lan` | `false` | 是否允许局域网内其他设备访问 |
| `-demo` | `false` | 启用内置演示节点与模拟延迟，用于预览界面 |

## 架构原理

```
手机其他 App ──► VPN App (Clash / v2rayNG / sing-box，分应用绕过 Termux)
                      │
                      ▼  SOCKS5 (127.0.0.1:18080)
             ┌─────────────────┐
             │  V2Pulse (Go)   │◄─── 手机浏览器 (http://127.0.0.1:8787)
             │  原子毫秒热切换   │     • 实时延迟曲线与丢包监控 (SSE)
             │  并发延迟探针    │     • 本地经节点查 ipx.al 质量分 (6h 缓存)
             │  ipx.al 评分器   │     • 按真实出口国家分组 &amp; 断线自动切
             └────────┬────────┘
                      │  单端口用户名多路复用 (127.0.0.1:18088)
                      ▼  username = 节点 Tag
             ┌─────────────────┐
             │ sing-box / xray │ ──► 直连外网节点（已绕过 VPN App）
             └─────────────────┘
```

## 开源协议

MIT
