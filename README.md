# V2Pulse

<p align="center">
  <strong>Real-time Proxy Node Latency Monitor, <code>ipx.al</code> IP Quality Scorer, Country Grouper &amp; Zero-Downtime Switcher</strong>
</p>

<p align="center">
  <strong>English</strong> | <a href="./README_ZH.md">简体中文</a>
</p>

---

**V2Pulse** is a lightweight, self-hosted local proxy gateway and mobile-first Web console built specifically for **Android Termux** (as well as Linux, macOS, and Windows). It compiles to a single zero-dependency Go binary (~6.7 MB) with an embedded UI and works seamlessly with **Clash / FlClash / Mihomo / Clash Verge**, **v2rayNG / v2rayN**, **sing-box / NekoBox / Hiddify**, **Shadowrocket / Karing**, and **Surge / Surfboard / Loon**.

## Key Features

- **Universal Subscription Importer**
  Auto-detects and parses **Clash / Mihomo YAML** (both block and inline `{...}` flow syntax), **v2rayNG / Shadowrocket Base64 &amp; share URIs**, **sing-box JSON**, and **Surge `[Proxy]`** configs across `VLESS` (incl. REALITY), `VMess`, `Trojan`, `Shadowsocks`, `Hysteria2`, `TUIC`, `SOCKS5`, and `HTTP`.
- **Real-Time Latency &amp; Stability Monitoring**
  Continuously tests real HTTP RTT (default `https://cp.cloudflare.com/generate_204`) concurrently in the background, tracking 24-sample rolling latency sparklines, average RTT, jitter, and packet loss rate, pushed live via Server-Sent Events (SSE).
- **Local `ipx.al` IP Quality Scoring (Zero Subscription Leak)**
  Queries `https://ipx.al/json` *directly through each proxy node from your own device*—never sending your subscription URL to third-party web checkers. Displays:
  - 0–100 Health Score &amp; Grade (`A+` / `A` / `B` / `C` / `D`)
  - Native vs. Broadcast IP verdict (`Registered Country → Actual Country`)
  - IP Type (`Residential ISP` / `Mobile` / `Education` / `Business` / `Pseudo-Residential` / `Datacenter`)
  - Cloudflare Radar human traffic percentage, 13 DNSBL blacklists, and 5 risk categories
  - Shared 6-hour cache per exit IP (avoids redundant queries when multiple relay lines share an exit IP) with automatic fallback to `ip-api.com`.
- **Real Exit Country Grouping**
  Pre-groups nodes by flag emoji/name keywords, then automatically corrects each node's country group to its verified exit IP country once `ipx.al` checks it.
- **Instant Zero-Restart Node Switching**
  Runs a single multiplexed `sing-box` or `xray` core process (low RAM footprint for phones) behind a fixed local SOCKS5 (`127.0.0.1:10808`) and HTTP (`127.0.0.1:10809`) gateway. Clicking any node or country "Best" button switches traffic atomically in milliseconds **without disconnecting your VPN app**. Supports Manual Pin, Auto-Best in Country, Global Auto-Best, and Automatic Failover.
- **Multi-Client Gateway &amp; Filtered Subscription Exporters**
  - **Clash / FlClash / Mihomo / Clash Verge**: `/sub/clash/gateway`, `/sub/clash/all`, `/sub/clash/country/{CC}` (auto-generates per-country `proxy-groups` &amp; `url-test`)
  - **v2rayNG / v2rayN / Shadowrocket / Karing**: `/sub/gateway`, `/sub/all`, `/sub/country/{CC}`
  - **sing-box / NekoBox / Hiddify / SFI**: `/sub/singbox/gateway`, `/sub/singbox/all`, `/sub/singbox/country/{CC}`
  - **Surge / Surfboard / Loon**: `/sub/surge/gateway`, `/sub/surge/all`
  - Optional query filters: `?minScore=70` (keep only clean IPs with score ≥ 70), `?online=1` (drop offline nodes), `?raw=1` (plain text).

---

## Quick Start on Android Termux

> Install **Termux** from [F-Droid](https://f-droid.org/packages/com.termux/) or [GitHub Releases](https://github.com/termux/termux-app/releases) (avoid the outdated Play Store build).

### 1. Install &amp; Start V2Pulse in Termux

```bash
pkg update -y && pkg install -y git
git clone https://github.com/y1149435315/v2pulse.git
cd v2pulse

# Installs sing-box + Go, compiles v2pulse, and installs launcher scripts
bash scripts/install-termux.sh

# Start in background with wake-lock (prevents Android Doze from killing it)
v2pulse-start
```

Want to preview the UI immediately without importing a subscription?

```bash
v2pulse --demo
```

Open your phone browser and visit: **`http://127.0.0.1:8787`**

### 2. Connect Your VPN App (Zero-Loop Setup, One-Time)

Because V2Pulse runs inside Termux and exposes a local SOCKS5 gateway on `127.0.0.1:10808`, **excluding Termux from your VPN app** prevents routing loops:

- **Clash (FlClash / ClashMetaForAndroid)**
  1. Open **Settings → Access Control (Per-App Proxy)** → choose **Blacklist / Exclude Mode** → check **Termux**.
  2. In V2Pulse (`http://127.0.0.1:8787`), import your existing subscription under **Subscriptions**, then go to **Connect Clients → Clash** and tap **One-Click Import to Clash** (or copy `http://127.0.0.1:8787/sub/clash/gateway`).
  3. Select **`⚡ V2Pulse 智能网关`** (or any country auto-best entry like `🇯🇵 日本 · 自动优选`) and connect.

- **v2rayNG**
  1. Open **Menu → Settings → Per-App Proxy** → enable **Bypass Mode** → check **Termux**.
  2. In V2Pulse, go to **Connect Clients → v2rayNG** and import `http://127.0.0.1:8787/sub/gateway` as a subscription.
  3. Select **`⚡ V2Pulse 智能网关`** and connect.

- **sing-box / NekoBox / Hiddify**
  1. Add **Termux** to the Per-App Bypass list.
  2. Import `http://127.0.0.1:8787/sub/singbox/gateway` (or `/sub/gateway` for NekoBox URI mode).

- **iOS (Shadowrocket / Surge / Loon) or Desktop on Same Wi-Fi**
  Start V2Pulse with `-lan` (`v2pulse-start -lan`), then open `http://<phone-lan-ip>:8787` from your other device to copy the LAN gateway subscription.

---

## Desktop / Linux Server Usage

```bash
# Install sing-box or xray on PATH, then build & run:
go build -o v2pulse .
./v2pulse
```

To cross-compile static binaries for Linux `amd64` and Android Termux `arm64`:

```bash
./build.sh
```

## CLI Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-web` | `127.0.0.1:8787` | Web console &amp; subscription server bind address |
| `-socks` | `127.0.0.1:10808` | Fixed local SOCKS5 gateway bind address |
| `-http` | `127.0.0.1:10809` | Fixed local HTTP/CONNECT proxy bind address |
| `-data` | `~/.v2pulse` | Directory for config, history, and IP quality cache |
| `-lan` | `false` | Expose Web UI &amp; proxy ports to LAN devices |
| `-demo` | `false` | Run with built-in demo nodes &amp; simulated latency |

## Architecture

```
Phone Apps ──► VPN App (Clash / v2rayNG / sing-box, bypass Termux)
                    │
                    ▼  SOCKS5 (127.0.0.1:10808)
           ┌─────────────────┐
           │  V2Pulse (Go)   │◄─── Mobile Browser (http://127.0.0.1:8787)
           │  Atomic Switch  │     • Real-time latency &amp; sparklines (SSE)
           │  Latency Probe  │     • ipx.al IP health scoring &amp; 6h cache
           │  ipx.al Scorer  │     • Country grouping &amp; auto-failover
           └────────┬────────┘
                    │  Single multiplexed SOCKS5 port (127.0.0.1:10818)
                    ▼  username = outbound tag
           ┌─────────────────┐
           │ sing-box / xray │ ──► Direct Internet (bypasses VPN app)
           └─────────────────┘
```

## License

MIT
