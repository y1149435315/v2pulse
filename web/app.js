(() => {
  const state = {
    snapshot: null,
    selectedCountry: "ALL",
    sortBy: "composite",
    search: "",
    onlyOnline: false,
    onlyNative: false,
    onlyISP: false,
    drawerNodeId: null,
    importMode: "url",
    selectedClient: "clash",
    sseConnected: false,
  };

  const $ = (id) => document.getElementById(id);

  // Theme initialization
  function initTheme() {
    const saved = localStorage.getItem("v2pulse-theme");
    const theme = saved || (window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
    document.documentElement.setAttribute("data-theme", theme);
    $("btnTheme").addEventListener("click", () => {
      const next = document.documentElement.getAttribute("data-theme") === "dark" ? "light" : "dark";
      document.documentElement.setAttribute("data-theme", next);
      localStorage.setItem("v2pulse-theme", next);
    });
  }

  // Toast helper
  let toastTimer = null;
  function showToast(msg) {
    const el = $("toast");
    el.textContent = msg;
    el.classList.remove("hidden");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => el.classList.add("hidden"), 2800);
  }

  // API helpers
  async function api(method, path, body) {
    const opts = { method, headers: {} };
    if (body !== undefined) {
      opts.headers["Content-Type"] = "application/json";
      opts.body = JSON.stringify(body);
    }
    const res = await fetch(path, opts);
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      throw new Error(data.error || `请求失败 (${res.status})`);
    }
    return data;
  }

  // Tabs navigation
  function switchTab(tab) {
    document.querySelectorAll(".view").forEach((v) => v.classList.toggle("active", v.id === `view-${tab}`));
    document.querySelectorAll("[data-tab]").forEach((b) => b.classList.toggle("active", b.dataset.tab === tab));
    window.scrollTo({ top: 0, behavior: "smooth" });
  }

  function initNavigation() {
    document.querySelectorAll("[data-tab]").forEach((btn) => {
      btn.addEventListener("click", () => switchTab(btn.dataset.tab));
    });
    document.querySelectorAll("[data-jump]").forEach((btn) => {
      btn.addEventListener("click", () => switchTab(btn.dataset.jump));
    });
  }

  // SSE live connection
  function connectSSE() {
    const es = new EventSource("/api/events");
    es.addEventListener("snapshot", (ev) => {
      state.sseConnected = true;
      try {
        state.snapshot = JSON.parse(ev.data);
        renderAll();
      } catch (e) {
        console.error("Failed to parse snapshot:", e);
      }
    });
    es.onerror = () => {
      state.sseConnected = false;
      renderHeaderStatus();
    };
  }

  // Formatters
  function formatBytes(bytes) {
    if (!bytes || bytes <= 0) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let i = 0;
    let val = bytes;
    while (val >= 1024 && i < units.length - 1) {
      val /= 1024;
      i++;
    }
    return `${val >= 10 || i === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[i]}`;
  }

  function scoreClass(score) {
    if (score === null || score === undefined) return "";
    if (score >= 70) return "grade-good";
    if (score >= 50) return "grade-warn";
    return "grade-bad";
  }

  function latencyClass(ms) {
    if (!ms || ms < 0) return "lat-bad";
    if (ms <= 120) return "lat-good";
    if (ms <= 260) return "lat-warn";
    return "lat-bad";
  }

  function escapeHtml(s) {
    return String(s ?? "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function cleanNodeName(name) {
    return String(name ?? "").replace(/^[\u{1F1E6}-\u{1F1FF}]{2}\s*/u, "").trim();
  }

  function renderSparklineSVG(history, width = 68, height = 22) {
    const samples = (history || []).slice(-16);
    if (!samples.length) {
      return `<svg class="sparkline" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}"><line x1="2" y1="${height / 2}" x2="${width - 2}" y2="${height / 2}" stroke="var(--border-strong)" stroke-dasharray="2 2" stroke-width="1.2"/></svg>`;
    }
    const okVals = samples.filter((s) => s.ok && s.ms > 0).map((s) => s.ms);
    const maxV = Math.max(120, ...okVals);
    const barW = Math.max(2, (width - 4) / samples.length - 1.2);
    let bars = "";
    samples.forEach((s, idx) => {
      const x = 2 + idx * ((width - 4) / samples.length);
      if (!s.ok || s.ms <= 0) {
        bars += `<rect x="${x.toFixed(1)}" y="${height - 4}" width="${barW.toFixed(1)}" height="3" rx="1" fill="var(--bad)" opacity="0.8"/>`;
      } else {
        const h = Math.max(3, Math.round((s.ms / maxV) * (height - 4)));
        const y = height - h - 1;
        const fill = s.ms <= 120 ? "var(--good)" : s.ms <= 260 ? "var(--warn)" : "var(--bad)";
        bars += `<rect x="${x.toFixed(1)}" y="${y}" width="${barW.toFixed(1)}" height="${h}" rx="1" fill="${fill}"/>`;
      }
    });
    return `<svg class="sparkline" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}" aria-hidden="true">${bars}</svg>`;
  }

  // Renderers
  function renderAll() {
    if (!state.snapshot) return;
    renderHeaderStatus();
    renderGatewayCard();
    renderCountries();
    renderNodes();
    renderSubscriptions();
    renderConnectGuide();
    renderSettingsIfUntouched();
    if (state.drawerNodeId) {
      renderDrawer();
    }
  }

  function renderHeaderStatus() {
    const snap = state.snapshot;
    if (!snap) return;
    const st = snap.status;
    const sseText = state.sseConnected ? "实时已连" : "重连中";
    const coreLabel = st.coreRunning ? `${st.coreEngine} 运行中` : `内核未就绪 (${st.coreEngine})`;
    $("coreStatusLine").textContent = `${coreLabel} · ${sseText}`;

    const showAlert = !st.demoMode && !st.coreRunning && st.coreError;
    $("coreAlert").classList.toggle("hidden", !showAlert);
    if (showAlert) {
      $("coreAlertMsg").textContent = st.coreError;
    }
    $("demoBanner").classList.toggle("hidden", !st.demoMode);

    // Probe status bar
    const probeActive = st.probingLatency || st.probingQuality;
    $("probeBar").classList.toggle("hidden", !probeActive);
    if (st.probingQuality) {
      $("probeBarText").textContent = `正在经代理节点请求 ipx.al 质量评分 (${st.qualityProgress || "准备中"})…`;
    } else if (st.probingLatency) {
      $("probeBarText").textContent = "正在并发测试全部节点真连接延迟…";
    }
    $("btnProbeLatency").disabled = st.probingLatency;
    $("btnProbeQuality").disabled = st.probingQuality;
  }

  function renderGatewayCard() {
    const snap = state.snapshot;
    const st = snap.status;
    const active = snap.nodes.find((n) => n.id === st.activeNodeID || n.id === st.activeNodeId);

    if (active) {
      $("activeFlag").textContent = active.countryFlag || "🌐";
      $("activeName").textContent = cleanNodeName(active.name);
      const q = active.quality;
      $("activeSub").textContent = q && !q.error
        ? `${q.ip} · AS${q.asn || "-"} ${q.org || ""} · ${q.city || active.countryName}`
        : `${active.protocol.toUpperCase()} · ${active.server}:${active.port}`;

      const badges = [];
      badges.push(`<span class="tag">${escapeHtml(active.protocol.toUpperCase())}</span>`);
      if (q && !q.error) {
        const typeCls = q.ipType === "isp" || q.ipType === "mobile" ? "tag-good" : q.ipType === "hosting" ? "tag-warn" : "";
        badges.push(`<span class="tag ${typeCls}">${escapeHtml(q.ipTypeLabel)}</span>`);
        const natCls = q.nativeVerdict === "native" ? "tag-good" : q.nativeVerdict === "broadcast" ? "tag-warn" : "";
        badges.push(`<span class="tag ${natCls}">${escapeHtml(q.nativeLabel)}</span>`);
        if (q.dnsblHits === 0 && q.dnsblTotal > 0) {
          badges.push(`<span class="tag tag-good">黑名单干净</span>`);
        } else if (q.dnsblHits > 0) {
          badges.push(`<span class="tag tag-bad">DNSBL ${q.dnsblHits}/${q.dnsblTotal}</span>`);
        }
      }
      $("activeBadges").innerHTML = badges.join("");

      const scoreEl = $("activeScore");
      if (q && !q.error) {
        scoreEl.textContent = `${q.score}`;
        scoreEl.className = `metric-value mono ${q.score >= 70 ? "lat-good" : q.score >= 50 ? "lat-warn" : "lat-bad"}`;
        $("activeGrade").textContent = `${q.grade} · ${q.gradeLabel}`;
      } else {
        scoreEl.textContent = "--";
        scoreEl.className = "metric-value mono";
        $("activeGrade").textContent = "点击「测质量」获取";
      }

      const latEl = $("activeLatency");
      if (active.latencyMs > 0) {
        latEl.textContent = `${active.latencyMs} ms`;
        latEl.className = `metric-value mono ${latencyClass(active.latencyMs)}`;
        $("activeJitter").textContent = `抖动 ±${active.jitterMs || 0} ms`;
      } else {
        latEl.textContent = active.status === "offline" ? "超时" : "--";
        latEl.className = "metric-value mono lat-bad";
        $("activeJitter").textContent = active.lastLatencyErr || "等待测速";
      }
    } else {
      $("activeFlag").textContent = "🌐";
      $("activeName").textContent = "暂无活跃节点";
      $("activeSub").textContent = "请前往「订阅管理」粘贴 v2rayNG 订阅链接或节点";
      $("activeBadges").innerHTML = "";
      $("activeScore").textContent = "--";
      $("activeGrade").textContent = "未检测";
      $("activeLatency").textContent = "--";
      $("activeJitter").textContent = "--";
    }

    $("gatewayTraffic").textContent = formatBytes((st.totalBytesUp || 0) + (st.totalBytesDown || 0));
    $("gatewayConns").textContent = `${st.activeConnections || 0} 活跃 / ${st.totalConnections || 0} 次`;
    $("gatewayAddrInfo").textContent = `SOCKS5 ${st.socksAddr || "127.0.0.1:18080"} · HTTP ${st.httpAddr || "127.0.0.1:18081"}`;

    // Sync policy controls
    const p = snap.config.policy;
    $("policyMode").value = p.mode || "manual";
    $("policyStrategy").value = p.strategy || "composite";
    $("policyFailover").checked = !!p.failover;
    $("policyCountryWrap").classList.toggle("hidden", p.mode !== "auto_country");

    const cSel = $("policyCountry");
    const curOptions = Array.from(cSel.options).map((o) => o.value).join(",");
    const nextOptions = snap.countries.map((c) => c.code).join(",");
    if (curOptions !== nextOptions) {
      cSel.innerHTML = snap.countries
        .map((c) => `<option value="${escapeHtml(c.code)}">${escapeHtml(c.flag)} ${escapeHtml(c.name)} (${c.onlineCount}/${c.totalCount})</option>`)
        .join("");
    }
    if (p.targetCountry) {
      cSel.value = p.targetCountry;
    }
  }

  function renderCountries() {
    const snap = state.snapshot;
    const countries = snap.countries || [];
    const totalNodes = snap.nodes.length;
    const totalOnline = snap.nodes.filter((n) => n.status === "online").length;

    $("countrySummary").textContent = `共 ${countries.length} 个地区 · ${totalOnline}/${totalNodes} 节点在线`;

    const allCard = `
      <div class="country-card ${state.selectedCountry === "ALL" ? "selected" : ""}" data-country="ALL">
        <div class="country-top">
          <div class="country-title"><span>🌐</span><span>全部地区</span></div>
          <span class="country-count mono">${totalOnline}/${totalNodes}</span>
        </div>
        <div class="country-stats">
          <span>按真实出口归类</span>
        </div>
      </div>
    `;

    const cards = countries.map((c) => {
      const latTxt = c.bestLatency > 0 ? `${c.bestLatency}ms` : "--";
      const scoreTxt = c.bestScore >= 0 ? `${c.bestScore}分` : "未评";
      return `
        <div class="country-card ${state.selectedCountry === c.code ? "selected" : ""}" data-country="${escapeHtml(c.code)}">
          <div class="country-top">
            <div class="country-title"><span>${escapeHtml(c.flag)}</span><span>${escapeHtml(c.name)}</span></div>
            <span class="country-count mono">${c.onlineCount}/${c.totalCount}</span>
          </div>
          <div class="country-stats mono">
            <span>最高 ${scoreTxt}</span>
            <span>最快 ${latTxt}</span>
          </div>
          <button class="country-quick-btn" data-switch-country="${escapeHtml(c.code)}" title="一键切换到${escapeHtml(c.name)}最优节点">⚡ 切${escapeHtml(c.name)}最优</button>
        </div>
      `;
    });

    $("countryStrip").innerHTML = allCard + cards.join("");

    $("countryStrip").querySelectorAll(".country-card").forEach((el) => {
      el.addEventListener("click", (ev) => {
        if (ev.target.closest("[data-switch-country]")) return;
        state.selectedCountry = el.dataset.country;
        renderCountries();
        renderNodes();
      });
    });

    $("countryStrip").querySelectorAll("[data-switch-country]").forEach((btn) => {
      btn.addEventListener("click", async (ev) => {
        ev.stopPropagation();
        const code = btn.dataset.switchCountry;
        try {
          const res = await api("POST", `/api/countries/${encodeURIComponent(code)}/switch`, {
            strategy: state.snapshot.config.policy.strategy,
          });
          showToast(`已切换至 ${res.activeNode.countryFlag} ${res.activeNode.name}`);
        } catch (err) {
          showToast(err.message);
        }
      });
    });
  }

  function renderNodes() {
    const snap = state.snapshot;
    const activeId = snap.status.activeNodeId;
    const qLower = state.search.trim().toLowerCase();

    let list = snap.nodes.filter((n) => {
      if (state.selectedCountry !== "ALL" && n.countryCode !== state.selectedCountry) return false;
      if (state.onlyOnline && n.status !== "online") return false;
      if (state.onlyNative && (!n.quality || n.quality.nativeVerdict !== "native")) return false;
      if (state.onlyISP && (!n.quality || (n.quality.ipType !== "isp" && n.quality.ipType !== "mobile"))) return false;
      if (qLower) {
        const hay = [
          n.name,
          n.server,
          n.countryName,
          n.countryCode,
          n.protocol,
          n.quality?.ip,
          n.quality?.org,
          n.quality?.city,
          n.quality?.asn ? `as${n.quality.asn}` : "",
        ].join(" ").toLowerCase();
        if (!hay.includes(qLower)) return false;
      }
      return true;
    });

    list.sort((a, b) => {
      if (state.sortBy === "score") {
        const sa = a.quality && !a.quality.error ? a.quality.score : -1;
        const sb = b.quality && !b.quality.error ? b.quality.score : -1;
        if (sb !== sa) return sb - sa;
      } else if (state.sortBy === "latency") {
        const la = a.latencyMs > 0 ? a.latencyMs : 999999;
        const lb = b.latencyMs > 0 ? b.latencyMs : 999999;
        if (la !== lb) return la - lb;
      } else if (state.sortBy === "name") {
        return a.name.localeCompare(b.name, "zh-CN");
      } else {
        if (b.compositeScore !== a.compositeScore) return b.compositeScore - a.compositeScore;
      }
      return (a.latencyMs > 0 ? a.latencyMs : 999999) - (b.latencyMs > 0 ? b.latencyMs : 999999);
    });

    if (list.length === 0) {
      $("nodeList").innerHTML = `
        <div class="empty-state">
          <h3>${snap.nodes.length === 0 ? "还没有导入任何节点" : "当前筛选条件下没有节点"}</h3>
          <p>${snap.nodes.length === 0 ? "前往「订阅管理」粘贴你的 v2rayNG 订阅链接或节点分享文本即可开始监控。" : "尝试清空搜索词或放宽筛选条件。"}</p>
          ${snap.nodes.length === 0 ? `<button class="btn btn-primary" id="btnGoSubs">去导入订阅</button>` : ""}
        </div>
      `;
      const goBtn = $("btnGoSubs");
      if (goBtn) goBtn.addEventListener("click", () => switchTab("subs"));
      return;
    }

    $("nodeList").innerHTML = list.map((n) => {
      const isActive = n.id === activeId;
      const q = n.quality && !n.quality.error ? n.quality : null;
      const sClass = q ? scoreClass(q.score) : "";
      const scoreText = n.qualityTesting ? "…" : q ? `${q.score}` : "--";
      const gradeText = n.qualityTesting ? "检测中" : q ? q.grade : "未评";

      const tags = [];
      if (q) {
        const typeCls = q.ipType === "isp" || q.ipType === "mobile" ? "tag-good" : q.ipType === "hosting" ? "tag-warn" : "";
        tags.push(`<span class="tag ${typeCls}">${escapeHtml(q.ipTypeLabel)}</span>`);
        const natCls = q.nativeVerdict === "native" ? "tag-good" : q.nativeVerdict === "broadcast" ? "tag-warn" : "";
        tags.push(`<span class="tag ${natCls}">${escapeHtml(q.nativeLabel)}</span>`);
        (q.riskFlags || []).slice(0, 2).forEach((f) => {
          tags.push(`<span class="tag tag-bad">${escapeHtml(f)}</span>`);
        });
        if (q.source === "fallback") {
          tags.push(`<span class="tag">备用源</span>`);
        }
      } else if (n.quality && n.quality.error) {
        tags.push(`<span class="tag tag-warn">评分失败</span>`);
      }

      const ipLine = q
        ? `${q.ip} · ${q.org || "未知运营商"}${q.city ? ` · ${q.city}` : ""}`
        : `${n.server}:${n.port}`;

      const latStr = n.latencyMs > 0 ? `${n.latencyMs} ms` : n.status === "offline" ? "离线" : "未测";

      return `
        <article class="node-card ${isActive ? "is-active" : ""} ${n.status === "offline" ? "is-offline" : ""}" data-node-id="${escapeHtml(n.id)}">
          <div class="score-tile ${sClass}" data-open-detail="${escapeHtml(n.id)}" title="查看 ipx.al 完整质量报告">
            <span class="score-num mono">${scoreText}</span>
            <span class="score-grade">${gradeText}</span>
          </div>

          <div class="node-center" data-open-detail="${escapeHtml(n.id)}">
            <div class="node-title-row">
              <span>${escapeHtml(n.countryFlag || "🌐")}</span>
              <span class="node-name">${escapeHtml(cleanNodeName(n.name))}</span>
              <span class="proto-pill">${escapeHtml(n.protocol)}</span>
            </div>
            <div class="node-ip-row mono">${escapeHtml(ipLine)}</div>
            <div class="node-tags">${tags.join("")}</div>
          </div>

          <div class="node-right">
            <div class="latency-block" data-open-detail="${escapeHtml(n.id)}">
              ${renderSparklineSVG(n.latencyHistory)}
              <span class="lat-num mono ${latencyClass(n.latencyMs)}">${latStr}</span>
            </div>
            <div class="node-actions">
              <button class="btn btn-sm ${isActive ? "btn-primary" : "btn-secondary"}" data-switch-node="${escapeHtml(n.id)}">
                ${isActive ? "✓ 使用中" : "切换"}
              </button>
            </div>
          </div>
        </article>
      `;
    }).join("");

    $("nodeList").querySelectorAll("[data-switch-node]").forEach((btn) => {
      btn.addEventListener("click", async (ev) => {
        ev.stopPropagation();
        const id = btn.dataset.switchNode;
        try {
          const res = await api("POST", `/api/nodes/${encodeURIComponent(id)}/switch`);
          showToast(`已切换出口：${res.activeNode.countryFlag} ${res.activeNode.name}`);
        } catch (err) {
          showToast(err.message);
        }
      });
    });

    $("nodeList").querySelectorAll("[data-open-detail]").forEach((el) => {
      el.addEventListener("click", () => {
        state.drawerNodeId = el.dataset.openDetail;
        openDrawer();
      });
    });
  }

  function renderSubscriptions() {
    const subs = state.snapshot.subscriptions || [];
    $("subCountHint").textContent = `${subs.length} 个订阅`;

    if (subs.length === 0) {
      $("subList").innerHTML = `<div class="empty-state"><h3>尚未添加订阅</h3><p>在左侧填入你的 v2rayNG 订阅链接或节点文本即可导入。</p></div>`;
      return;
    }

    $("subList").innerHTML = subs.map((s) => {
      const updated = s.lastUpdatedAt ? new Date(s.lastUpdatedAt).toLocaleString("zh-CN") : "未刷新";
      return `
        <div class="sub-item">
          <div class="sub-item-info">
            <div class="sub-item-title">${escapeHtml(s.name)} <span class="tag">${s.nodeCount} 节点</span></div>
            <div class="sub-item-meta">${s.url ? escapeHtml(s.url) : "手动粘贴导入"} · 更新于 ${updated}</div>
            ${s.lastError ? `<div class="sub-item-meta" style="color:var(--bad)">错误：${escapeHtml(s.lastError)}</div>` : ""}
          </div>
          <div class="sub-item-actions">
            ${s.url ? `<button class="btn btn-sm btn-secondary" data-refresh-sub="${escapeHtml(s.id)}">刷新</button>` : ""}
            <button class="btn btn-sm btn-danger" data-delete-sub="${escapeHtml(s.id)}">删除</button>
          </div>
        </div>
      `;
    }).join("");

    $("subList").querySelectorAll("[data-refresh-sub]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        btn.disabled = true;
        try {
          const res = await api("POST", `/api/subscriptions/${encodeURIComponent(btn.dataset.refreshSub)}/refresh`);
          showToast(`刷新成功，共 ${res.imported} 个节点`);
        } catch (err) {
          showToast(err.message);
        } finally {
          btn.disabled = false;
        }
      });
    });

    $("subList").querySelectorAll("[data-delete-sub]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        if (!confirm("确定删除该订阅及其所有节点吗？")) return;
        try {
          await api("DELETE", `/api/subscriptions/${encodeURIComponent(btn.dataset.deleteSub)}`);
          showToast("订阅已删除");
        } catch (err) {
          showToast(err.message);
        }
      });
    });
  }

  function renderConnectGuide() {
    const origin = window.location.origin;
    const socksAddr = state.snapshot.status.socksAddr || "127.0.0.1:18080";
    const hostPort = socksAddr.replace(/^0\.0\.0\.0:/, `${window.location.hostname || "127.0.0.1"}:`);
    const singleSocks = `socks://${hostPort}#V2Pulse%E6%99%BA%E8%83%BD%E7%BD%91%E5%85%B3`;
    const countries = (state.snapshot.countries || []).filter((c) => c.code !== "UN");

    const clientConfigs = {
      clash: {
        title: "Clash / FlClash / Mihomo / Clash Verge",
        formatLabel: "Clash / Mihomo YAML",
        step1Title: "在 Clash / FlClash 中排除 Termux（关键防环路）",
        step1Desc: "安卓端（FlClash / ClashMetaForAndroid）：打开 <strong>设置 → 访问控制（分应用代理）</strong>，选择<strong>「黑名单 / 排除模式」</strong>并勾选 <strong>Termux</strong>。桌面端（Clash Verge / Mihomo Party）若与 V2Pulse 同机运行，开启系统代理即可，无需额外绕过。",
        gatewayUrl: `${origin}/sub/clash/gateway`,
        deepLink: `clash://install-config?url=${encodeURIComponent(`${origin}/sub/clash/gateway`)}&name=V2Pulse`,
        deepLinkLabel: "一键拉起 Clash 导入",
        step2Desc: "导入下方 Clash YAML 网关订阅后，策略组「🚀 节点选择」里会自动出现 <strong>⚡ V2Pulse 智能网关（随面板秒切）</strong> 以及每个国家的自动优选虚拟节点，且已自带国内直连规则。",
        step3Desc: "启用系统代理 / TUN 后选中 <strong>⚡ V2Pulse 智能网关</strong>，之后在 V2Pulse 浏览器页面随手切换节点或开启自动择优，Clash 全程不断连。",
        exports: [
          { label: "🐱 Clash 全部在线节点（含自动按国家分组）", url: `${origin}/sub/clash/all` },
          { label: "🛡️ Clash 纯净高分节点（健康分 ≥ 70）", url: `${origin}/sub/clash/all?minScore=70` },
          ...countries.map((c) => ({
            label: `${c.flag} ${c.name} Clash 专享配置 (${c.onlineCount}/${c.totalCount})`,
            url: `${origin}/sub/clash/country/${c.code}`,
          })),
        ],
      },
      v2ray: {
        title: "v2rayNG / v2rayN",
        formatLabel: "V2Ray Base64 URI",
        step1Title: "在 v2rayNG 中设置绕过 Termux（关键防环路）",
        step1Desc: "打开 <strong>v2rayNG → 左上角菜单 → 设置 → 分应用代理</strong>，开启分应用代理，勾选<strong>「绕过模式」</strong>并选中 <strong>Termux</strong>。这样 Termux 里的内核直连外网，手机其他 App 全部走网关，绝不死循环。",
        gatewayUrl: `${origin}/sub/gateway`,
        extraUri: singleSocks,
        step2Desc: "复制下方「智能网关订阅链接」添加到 v2rayNG 的订阅分组并更新，即可得到 1 个全局实时切换网关 + 每个国家 1 个自动优选入口；或者直接复制单条 SOCKS5 节点导入。",
        step3Desc: "在 v2rayNG 选中 <strong>⚡ V2Pulse 智能网关</strong> 点击右下角连接。此后所有节点延迟、<code>ipx.al</code> 评分、按国家分组和切换全部在本页面实时完成。",
        exports: [
          { label: "🌐 全部在线节点（按综合分排序）", url: `${origin}/sub/all` },
          { label: "🛡️ 高质量纯净节点（健康分 ≥ 70）", url: `${origin}/sub/all?minScore=70` },
          ...countries.map((c) => ({
            label: `${c.flag} ${c.name} 分组订阅 (${c.onlineCount}/${c.totalCount})`,
            url: `${origin}/sub/country/${c.code}`,
          })),
        ],
      },
      singbox: {
        title: "sing-box / NekoBox / Hiddify",
        formatLabel: "sing-box JSON",
        step1Title: "在 NekoBox / Hiddify / sing-box 中绕过 Termux",
        step1Desc: "在安卓端客户端打开 <strong>设置 → 分应用代理 / 路由设置</strong>，将 <strong>Termux</strong> 加入绕过列表（Bypass），防止流量回环。",
        gatewayUrl: `${origin}/sub/singbox/gateway`,
        deepLink: `sing-box://import-remote-profile?url=${encodeURIComponent(`${origin}/sub/singbox/gateway`)}#V2Pulse`,
        deepLinkLabel: "一键拉起 sing-box 导入",
        step2Desc: "导入下方 sing-box JSON 远程配置，内置 <code>selector</code> 策略组，包含全局网关与所有国家自动优选出口（NekoBox 也可直接导入通用 Base64 链接 <code>/sub/gateway</code>）。",
        step3Desc: "启动连接并选中「⚡ V2Pulse 智能网关」，之后即可在 V2Pulse 实时监控延迟与 <code>ipx.al</code> 质量分并秒切节点。",
        exports: [
          { label: "📦 sing-box 全部在线节点 JSON", url: `${origin}/sub/singbox/all` },
          { label: "🛡️ sing-box 纯净高分节点（健康分 ≥ 70）", url: `${origin}/sub/singbox/all?minScore=70` },
          ...countries.map((c) => ({
            label: `${c.flag} ${c.name} sing-box 配置 (${c.onlineCount}/${c.totalCount})`,
            url: `${origin}/sub/singbox/country/${c.code}`,
          })),
        ],
      },
      shadowrocket: {
        title: "Shadowrocket（小火箭）/ Karing / Streisand",
        formatLabel: "通用 Base64 订阅",
        step1Title: "iOS / 跨设备接入说明",
        step1Desc: "在 Termux 启动时加上 <code>-lan</code>（或在「设置」中开启「允许局域网访问」并重启），然后用 iPhone / iPad 在同一 Wi-Fi 下访问手机局域网 IP 的 8787 端口即可自动生成局域网地址。",
        gatewayUrl: `${origin}/sub/gateway`,
        extraUri: singleSocks,
        step2Desc: "在 Shadowrocket / Karing 中添加下方订阅链接，即可获得局域网内共享的实时切换网关与按国家优选入口，或直接导入清洗评分后的节点列表。",
        step3Desc: "连接后在任意设备的浏览器里点选节点，所有接入的设备都会同步秒切到最新优选出口。",
        exports: [
          { label: "🛸 全部在线节点（带评分标签）", url: `${origin}/sub/all` },
          { label: "🛡️ 纯净高分节点（健康分 ≥ 70）", url: `${origin}/sub/all?minScore=70` },
          ...countries.map((c) => ({
            label: `${c.flag} ${c.name} 分组订阅 (${c.onlineCount}/${c.totalCount})`,
            url: `${origin}/sub/country/${c.code}`,
          })),
        ],
      },
      surge: {
        title: "Surge / Surfboard / Loon",
        formatLabel: "Surge [Proxy] 配置",
        step1Title: "安卓 Surfboard / iOS Surge 防环路与接入",
        step1Desc: "安卓 <strong>Surfboard</strong> 请在「设置 → 分应用代理」里绕过 <strong>Termux</strong>；iOS / macOS <strong>Surge / Loon</strong> 请开启「允许局域网访问」后从局域网地址拉取配置。",
        gatewayUrl: `${origin}/sub/surge/gateway`,
        step2Desc: "直接导入下方 Surge / Surfboard 网关配置（含 <code>[Proxy]</code>、<code>[Proxy Group]</code> 与基础分流规则），即可获得全局实时切换入口与各国家自动优选节点。",
        step3Desc: "选中「⚡ V2Pulse 智能网关」连接后，即可在 V2Pulse 面板实时监控延迟和 <code>ipx.al</code> 质量分并一键切换。",
        exports: [
          { label: "🌊 Surge / Surfboard 全部在线节点", url: `${origin}/sub/surge/all` },
          { label: "🛡️ Surge 纯净高分节点（健康分 ≥ 70）", url: `${origin}/sub/surge/all?minScore=70` },
        ],
      },
    };

    const cur = clientConfigs[state.selectedClient] || clientConfigs.clash;

    $("clientTabs").querySelectorAll("[data-client]").forEach((btn) => {
      btn.classList.toggle("active", btn.dataset.client === state.selectedClient);
    });

    $("clientSteps").innerHTML = `
      <div class="step-item">
        <div class="step-num">1</div>
        <div>
          <h3>${cur.step1Title}</h3>
          <p>${cur.step1Desc}</p>
        </div>
      </div>
      <div class="step-item">
        <div class="step-num">2</div>
        <div>
          <h3>导入 ${escapeHtml(cur.title)} 智能网关订阅</h3>
          <p>${cur.step2Desc}</p>
          <div class="copy-row">
            <code class="mono">${escapeHtml(cur.gatewayUrl)}</code>
            <button class="btn btn-sm btn-primary" data-copy-text="${escapeHtml(cur.gatewayUrl)}">复制订阅</button>
            ${cur.deepLink ? `<a class="btn btn-sm btn-secondary" style="text-decoration:none;" href="${escapeHtml(cur.deepLink)}">${escapeHtml(cur.deepLinkLabel)}</a>` : ""}
          </div>
          ${cur.extraUri ? `
            <div class="copy-row">
              <code class="mono">${escapeHtml(cur.extraUri)}</code>
              <button class="btn btn-sm btn-secondary" data-copy-text="${escapeHtml(cur.extraUri)}">复制单节点</button>
            </div>
          ` : ""}
        </div>
      </div>
      <div class="step-item">
        <div class="step-num">3</div>
        <div>
          <h3>连接并随时在面板切换</h3>
          <p>${cur.step3Desc}</p>
        </div>
      </div>
    `;

    $("exportTitle").textContent = `导出 ${cur.formatLabel} 直连订阅`;
    $("exportSubList").innerHTML = cur.exports.map((item) => `
      <div class="copy-row">
        <span style="font-size:12px;font-weight:600;white-space:nowrap;">${escapeHtml(item.label)}</span>
        <code class="mono">${escapeHtml(item.url)}</code>
        <button class="btn btn-sm btn-secondary" data-copy-text="${escapeHtml(item.url)}">复制</button>
      </div>
    `).join("");

    document.querySelectorAll("#view-connect [data-copy-text]").forEach((btn) => {
      btn.addEventListener("click", () => copyText(btn.dataset.copyText));
    });
  }

  let settingsLoaded = false;
  function renderSettingsIfUntouched() {
    if (settingsLoaded || !state.snapshot) return;
    settingsLoaded = true;
    const c = state.snapshot.config;
    $("cfgEngine").value = c.coreEngine || "auto";
    $("cfgBinaryPath").value = c.coreBinaryPath || "";
    $("cfgTestUrl").value = c.latencyTestURL || "";
    $("cfgInterval").value = c.latencyIntervalSec || 45;
    $("cfgTimeout").value = c.latencyTimeoutMs || 4000;
    $("cfgLatConc").value = c.latencyConcurrency || 10;
    $("cfgQualCache").value = c.qualityCacheHours || 6;
    $("cfgQualConc").value = c.qualityConcurrency || 2;
    $("cfgAutoProbe").checked = !!c.autoProbeEnabled;
    $("cfgAllowLAN").checked = !!c.allowLAN;
  }

  // Detail Drawer (ipx.al style breakdown)
  function openDrawer() {
    $("drawerBackdrop").classList.remove("hidden");
    $("detailDrawer").classList.remove("hidden");
    renderDrawer();
  }

  function closeDrawer() {
    state.drawerNodeId = null;
    $("drawerBackdrop").classList.add("hidden");
    $("detailDrawer").classList.add("hidden");
  }

  function renderDrawer() {
    const node = state.snapshot?.nodes?.find((n) => n.id === state.drawerNodeId);
    if (!node) {
      closeDrawer();
      return;
    }
    const q = node.quality && !node.quality.error ? node.quality : null;
    $("drawerFlag").textContent = node.countryFlag || "🌐";
    $("drawerName").textContent = cleanNodeName(node.name);
    $("drawerMeta").textContent = `${node.protocol.toUpperCase()} · ${node.server}:${node.port} · 综合推荐 ${node.compositeScore} 分`;

    const isActive = state.snapshot.status.activeNodeId === node.id;
    $("btnDrawerSwitch").textContent = isActive ? "✓ 当前使用中" : "切换到此节点";
    $("btnDrawerSwitch").disabled = isActive;

    let html = "";

    if (q) {
      const barColor = q.score >= 70 ? "var(--good)" : q.score >= 50 ? "var(--warn)" : "var(--bad)";
      html += `
        <div class="drawer-score-hero">
          <div class="kv-card">
            <div class="kv-k">健康分 · ${escapeHtml(q.grade)}</div>
            <div class="kv-v mono" style="color:${barColor}">${q.score} <span style="font-size:12px;font-weight:500;">${escapeHtml(q.gradeLabel)}</span></div>
            <div class="score-bar-track"><div class="score-bar-fill" style="width:${q.score}%;background:${barColor}"></div></div>
          </div>
          <div class="kv-card">
            <div class="kv-k">原生性</div>
            <div class="kv-v">${escapeHtml(q.nativeLabel)}</div>
            <div class="kv-k mono">${q.regCountry ? `${escapeHtml(q.regCountry)} → ${escapeHtml(q.useCountry || q.countryCode)}` : "单源参考"}</div>
          </div>
          <div class="kv-card">
            <div class="kv-k">IP 类型</div>
            <div class="kv-v">${escapeHtml(q.ipTypeLabel)}</div>
            <div class="kv-k mono">上限 ${q.ceiling} 分</div>
          </div>
          <div class="kv-card">
            <div class="kv-k">DNSBL 黑名单</div>
            <div class="kv-v mono">${q.dnsblHits === 0 ? "干净" : `${q.dnsblHits}/${q.dnsblTotal}`}</div>
            <div class="kv-k">${q.humanPct != null ? `人类流量 ${q.humanPct.toFixed(1)}%` : escapeHtml(q.source)}</div>
          </div>
        </div>

        <div class="kv-card">
          <div class="kv-k">出口网络画像 (${escapeHtml(q.source)})</div>
          <div style="margin-top:4px;font-size:13px;" class="mono">
            <strong>${escapeHtml(q.ip)}</strong> · AS${q.asn || "-"} ${escapeHtml(q.org || "")}
          </div>
          <div class="kv-k" style="margin-top:3px;">
            地区：${escapeHtml(node.countryFlag)} ${escapeHtml(node.countryName)} ${escapeHtml(q.city || "")} · 检测时间：${new Date(q.checkedAt).toLocaleString("zh-CN")}
          </div>
        </div>
      `;

      if (q.items && q.items.length > 0) {
        html += `
          <div>
            <div class="label-micro">健康分明细</div>
            <div class="item-list">
              ${q.items.map((it) => {
                const ptsLabel = it.pts < 0 ? `${it.pts}` : it.pts > 0 ? `+${it.pts}` : "✓";
                const cls = it.pts < 0 ? "tag-bad" : it.note === "pass" || it.pts > 0 ? "tag-good" : "";
                return `
                  <div class="item-row">
                    <span>${escapeHtml(it.label)} <span style="color:var(--text-3)">${escapeHtml(it.src || "")}</span></span>
                    <span class="tag mono ${cls}">${ptsLabel}</span>
                  </div>
                `;
              }).join("")}
            </div>
          </div>
        `;
      }

      if (q.categories && q.categories.length > 0) {
        html += `
          <div>
            <div class="label-micro">风险维度分类</div>
            <div class="cat-grid">
              ${q.categories.map((c) => `
                <div class="cat-box">
                  <div class="cat-head">
                    <span>${escapeHtml(c.label)}</span>
                    <span class="${c.hits > 0 ? "lat-bad" : "lat-good"} mono">${c.hits > 0 ? `命中 ${c.hits}` : "未命中"}</span>
                  </div>
                  <div class="cat-checks">
                    ${(c.checks || []).map((ch) => {
                      const cls = ch.hit === true ? "tag-bad" : ch.hit === false ? "tag-good" : "";
                      return `<span class="tag ${cls}">${escapeHtml(ch.label)}</span>`;
                    }).join("")}
                  </div>
                </div>
              `).join("")}
            </div>
          </div>
        `;
      }
    } else {
      html += `
        <div class="empty-state" style="padding:24px;">
          <h3>${node.qualityTesting ? "正在向 ipx.al 请求评分…" : "暂无 IP 质量评分报告"}</h3>
          <p>${node.quality?.error ? `上次检测失败：${escapeHtml(node.quality.error)}` : "点击下方「刷新 ipx.al」通过该节点实时获取健康分、原生/广播、家宽/机房和黑名单报告。"}</p>
        </div>
      `;
    }

    // Latency telemetry summary
    html += `
      <div class="kv-card">
        <div class="kv-k">延迟与稳定性监控（近 ${node.latencyHistory?.length || 0} 次采样）</div>
        <div style="display:flex;align-items:center;justify-content:space-between;margin-top:8px;gap:12px;">
          <div class="mono" style="font-size:12px;color:var(--text-2);">
            当前 <strong>${node.latencyMs > 0 ? node.latencyMs + " ms" : "离线"}</strong> ·
            均值 <strong>${node.avgLatencyMs > 0 ? node.avgLatencyMs + " ms" : "--"}</strong> ·
            抖动 <strong>±${node.jitterMs || 0} ms</strong> ·
            丢包 <strong>${Math.round((node.lossRate || 0) * 100)}%</strong>
          </div>
          ${renderSparklineSVG(node.latencyHistory, 120, 28)}
        </div>
      </div>
    `;

    $("drawerBody").innerHTML = html;
  }

  async function copyText(text) {
    if (window.V2PulseAndroid && typeof window.V2PulseAndroid.copy === "function") {
      try {
        window.V2PulseAndroid.copy(String(text));
        showToast("已复制到剪贴板");
        return;
      } catch {}
    }
    try {
      await navigator.clipboard.writeText(text);
      showToast("已复制到剪贴板");
    } catch {
      const ta = document.createElement("textarea");
      ta.value = text;
      document.body.appendChild(ta);
      ta.select();
      document.execCommand("copy");
      ta.remove();
      showToast("已复制到剪贴板");
    }
  }

  // Event bindings
  function initInteractions() {
    $("btnProbeLatency").addEventListener("click", async () => {
      try {
        await api("POST", "/api/probe/latency", {
          country: state.selectedCountry === "ALL" ? "" : state.selectedCountry,
        });
        showToast("已开始并发测延迟");
      } catch (err) {
        showToast(err.message);
      }
    });

    $("btnProbeQuality").addEventListener("click", async () => {
      try {
        await api("POST", "/api/probe/quality", {
          country: state.selectedCountry === "ALL" ? "" : state.selectedCountry,
          force: false,
        });
        showToast("已开始经节点请求 ipx.al 质量评分");
      } catch (err) {
        showToast(err.message);
      }
    });

    // Policy controls
    async function savePolicy() {
      const p = {
        mode: $("policyMode").value,
        targetCountry: $("policyCountry").value,
        strategy: $("policyStrategy").value,
        failover: $("policyFailover").checked,
        minScore: state.snapshot?.config?.policy?.minScore || 0,
      };
      $("policyCountryWrap").classList.toggle("hidden", p.mode !== "auto_country");
      try {
        await api("PUT", "/api/policy", p);
        showToast("切换策略已更新");
      } catch (err) {
        showToast(err.message);
      }
    }
    $("policyMode").addEventListener("change", savePolicy);
    $("policyCountry").addEventListener("change", savePolicy);
    $("policyStrategy").addEventListener("change", savePolicy);
    $("policyFailover").addEventListener("change", savePolicy);

    // Filters & search
    $("searchInput").addEventListener("input", (e) => {
      state.search = e.target.value;
      renderNodes();
    });
    $("sortSelect").addEventListener("change", (e) => {
      state.sortBy = e.target.value;
      renderNodes();
    });
    $("filterOnline").addEventListener("click", (e) => {
      state.onlyOnline = !state.onlyOnline;
      e.target.classList.toggle("active", state.onlyOnline);
      renderNodes();
    });
    $("filterNative").addEventListener("click", (e) => {
      state.onlyNative = !state.onlyNative;
      e.target.classList.toggle("active", state.onlyNative);
      renderNodes();
    });
    $("filterISP").addEventListener("click", (e) => {
      state.onlyISP = !state.onlyISP;
      e.target.classList.toggle("active", state.onlyISP);
      renderNodes();
    });

    // Subscription import mode toggle
    document.querySelectorAll("[data-import]").forEach((btn) => {
      btn.addEventListener("click", () => {
        state.importMode = btn.dataset.import;
        document.querySelectorAll("[data-import]").forEach((b) => b.classList.toggle("active", b === btn));
        $("importUrlField").classList.toggle("hidden", state.importMode !== "url");
        $("importRawField").classList.toggle("hidden", state.importMode !== "raw");
      });
    });

    $("subForm").addEventListener("submit", async (e) => {
      e.preventDefault();
      const btn = $("btnAddSub");
      btn.disabled = true;
      btn.textContent = "正在导入…";
      try {
        const payload = {
          name: $("subName").value.trim(),
          url: state.importMode === "url" ? $("subUrl").value.trim() : "",
          rawText: state.importMode === "raw" ? $("subRaw").value.trim() : "",
        };
        const res = await api("POST", "/api/subscriptions", payload);
        showToast(`成功导入 ${res.imported} 个节点，正在测延迟…`);
        $("subName").value = "";
        $("subUrl").value = "";
        $("subRaw").value = "";
        switchTab("nodes");
      } catch (err) {
        showToast(err.message);
      } finally {
        btn.disabled = false;
        btn.textContent = "导入并开始监控";
      }
    });

    // Client selector pills on Connect tab
    $("clientTabs").querySelectorAll("[data-client]").forEach((btn) => {
      btn.addEventListener("click", () => {
        state.selectedClient = btn.dataset.client;
        renderConnectGuide();
      });
    });

    // Copy target buttons
    document.querySelectorAll("[data-copy-target]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const target = $(btn.dataset.copyTarget);
        if (target) copyText(target.textContent);
      });
    });

    // Settings form
    $("settingsForm").addEventListener("submit", async (e) => {
      e.preventDefault();
      const cfg = {
        ...state.snapshot.config,
        coreEngine: $("cfgEngine").value,
        coreBinaryPath: $("cfgBinaryPath").value.trim(),
        latencyTestURL: $("cfgTestUrl").value.trim(),
        latencyIntervalSec: parseInt($("cfgInterval").value, 10) || 45,
        latencyTimeoutMs: parseInt($("cfgTimeout").value, 10) || 4000,
        latencyConcurrency: parseInt($("cfgLatConc").value, 10) || 10,
        qualityCacheHours: parseInt($("cfgQualCache").value, 10) || 6,
        qualityConcurrency: parseInt($("cfgQualConc").value, 10) || 2,
        autoProbeEnabled: $("cfgAutoProbe").checked,
        allowLAN: $("cfgAllowLAN").checked,
      };
      try {
        await api("PUT", "/api/settings", cfg);
        showToast("设置已保存");
      } catch (err) {
        showToast(err.message);
      }
    });

    // Drawer actions
    $("btnCloseDrawer").addEventListener("click", closeDrawer);
    $("drawerBackdrop").addEventListener("click", closeDrawer);
    $("btnDrawerSwitch").addEventListener("click", async () => {
      if (!state.drawerNodeId) return;
      try {
        const res = await api("POST", `/api/nodes/${encodeURIComponent(state.drawerNodeId)}/switch`);
        showToast(`已切换至 ${res.activeNode.countryFlag} ${res.activeNode.name}`);
      } catch (err) {
        showToast(err.message);
      }
    });
    $("btnDrawerLatency").addEventListener("click", async () => {
      if (!state.drawerNodeId) return;
      await api("POST", `/api/nodes/${encodeURIComponent(state.drawerNodeId)}/latency`);
      showToast("已开始测速");
    });
    $("btnDrawerQuality").addEventListener("click", async () => {
      if (!state.drawerNodeId) return;
      await api("POST", `/api/nodes/${encodeURIComponent(state.drawerNodeId)}/quality`);
      showToast("正在通过该节点重新查询 ipx.al…");
    });
    $("btnDrawerCopy").addEventListener("click", () => {
      const node = state.snapshot?.nodes?.find((n) => n.id === state.drawerNodeId);
      if (node?.rawUri) copyText(node.rawUri);
    });
  }

  // Boot
  initTheme();
  initNavigation();
  initInteractions();
  api("GET", "/api/snapshot").then((snap) => {
    state.snapshot = snap;
    renderAll();
  }).catch(() => {});
  connectSSE();
})();
