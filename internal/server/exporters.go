package server

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"v2pulse/internal/core"
	"v2pulse/internal/model"
)

func (s *Server) resolveGatewayHostPort(r *http.Request, snap model.Snapshot) (string, int) {
	host := "127.0.0.1"
	port := 18080
	if h, p, err := net.SplitHostPort(snap.Status.SocksAddr); err == nil {
		if h != "" && h != "0.0.0.0" && h != "::" {
			host = h
		}
		if pi, err := strconv.Atoi(p); err == nil && pi > 0 {
			port = pi
		}
	}
	if reqHost, _, err := net.SplitHostPort(r.Host); err == nil && reqHost != "" && reqHost != "127.0.0.1" && reqHost != "localhost" {
		host = reqHost
	}
	return host, port
}

func filterAndLabelNodes(snap model.Snapshot, r *http.Request, countryCode string) []model.Node {
	minScore, _ := strconv.Atoi(r.URL.Query().Get("minScore"))
	onlyOnline := r.URL.Query().Get("online") != "0"

	var filtered []model.Node
	for _, n := range snap.Nodes {
		if countryCode != "" && !strings.EqualFold(n.CountryCode, countryCode) {
			continue
		}
		if onlyOnline && n.Status == "offline" {
			continue
		}
		if minScore > 0 && (n.Quality == nil || n.Quality.Score < minScore) {
			continue
		}
		filtered = append(filtered, n)
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].CompositeScore != filtered[j].CompositeScore {
			return filtered[i].CompositeScore > filtered[j].CompositeScore
		}
		return filtered[i].Name < filtered[j].Name
	})
	return filtered
}

func formatScoredNodeName(n model.Node, used map[string]int) string {
	tagParts := []string{}
	if n.Quality != nil && n.Quality.Error == "" {
		tagParts = append(tagParts, fmt.Sprintf("%d分·%s", n.Quality.Score, n.Quality.IPTypeLabel))
	}
	if n.LatencyMs > 0 {
		tagParts = append(tagParts, fmt.Sprintf("%dms", n.LatencyMs))
	}
	base := stripLeadingFlag(n.Name)
	display := n.Name
	if len(tagParts) > 0 {
		display = fmt.Sprintf("%s [%s] %s", n.CountryFlag, strings.Join(tagParts, "|"), base)
	}
	used[display]++
	if used[display] > 1 {
		display = fmt.Sprintf("%s #%d", display, used[display])
	}
	return display
}

// ---------- Clash / Mihomo / FlClash / Clash Verge YAML Exporters ----------

func (s *Server) handleSubClashGateway(w http.ResponseWriter, r *http.Request) {
	snap := s.engine.Snapshot()
	host, port := s.resolveGatewayHostPort(r, snap)

	var sb strings.Builder
	sb.WriteString("# V2Pulse · Clash / Mihomo / FlClash 智能网关配置\n")
	sb.WriteString("mixed-port: 7890\n")
	sb.WriteString("allow-lan: false\n")
	sb.WriteString("mode: rule\n")
	sb.WriteString("log-level: warning\n")
	sb.WriteString("ipv6: true\n\n")

	globalName := "⚡ V2Pulse 智能网关（随面板实时切换）"
	groupMembers := []string{globalName}

	sb.WriteString("proxies:\n")
	fmt.Fprintf(&sb, "  - name: %s\n    type: socks5\n    server: %s\n    port: %d\n    udp: false\n",
		yamlQuote(globalName), yamlQuote(host), port)

	for _, c := range snap.Countries {
		if c.Code == "UN" {
			continue
		}
		label := fmt.Sprintf("%s %s · 自动优选", c.Flag, c.Name)
		groupMembers = append(groupMembers, label)
		fmt.Fprintf(&sb, "  - name: %s\n    type: socks5\n    server: %s\n    port: %d\n    username: %s\n    password: %s\n    udp: false\n",
			yamlQuote(label), yamlQuote(host), port, yamlQuote("country-"+c.Code), yamlQuote(core.InternalAuthPass))
	}

	sb.WriteString("\nproxy-groups:\n")
	sb.WriteString("  - name: \"🚀 节点选择\"\n    type: select\n    proxies:\n")
	for _, m := range groupMembers {
		fmt.Fprintf(&sb, "      - %s\n", yamlQuote(m))
	}
	sb.WriteString("      - DIRECT\n")

	sb.WriteString("\nrules:\n")
	sb.WriteString("  - IP-CIDR,127.0.0.0/8,DIRECT,no-resolve\n")
	sb.WriteString("  - IP-CIDR,10.0.0.0/8,DIRECT,no-resolve\n")
	sb.WriteString("  - IP-CIDR,172.16.0.0/12,DIRECT,no-resolve\n")
	sb.WriteString("  - IP-CIDR,192.168.0.0/16,DIRECT,no-resolve\n")
	sb.WriteString("  - GEOIP,CN,DIRECT\n")
	sb.WriteString("  - MATCH,🚀 节点选择\n")

	w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="v2pulse-clash-gateway.yaml"`)
	w.Header().Set("Profile-Update-Interval", "1")
	_, _ = w.Write([]byte(sb.String()))
}

func (s *Server) handleSubClashAll(w http.ResponseWriter, r *http.Request) {
	s.serveClashNodes(w, r, "")
}

func (s *Server) handleSubClashCountry(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(strings.Trim(strings.TrimPrefix(r.URL.Path, "/sub/clash/country/"), "/"))
	s.serveClashNodes(w, r, code)
}

func (s *Server) serveClashNodes(w http.ResponseWriter, r *http.Request, countryCode string) {
	snap := s.engine.Snapshot()
	nodes := filterAndLabelNodes(snap, r, countryCode)

	var sb strings.Builder
	sb.WriteString("# V2Pulse · Clash / Mihomo 清洗优选订阅（已按 ipx.al 质量+延迟排序）\n")
	sb.WriteString("mixed-port: 7890\n")
	sb.WriteString("allow-lan: false\n")
	sb.WriteString("mode: rule\n")
	sb.WriteString("log-level: warning\n")
	sb.WriteString("ipv6: true\n\n")
	sb.WriteString("proxies:\n")

	used := make(map[string]int)
	var allNames []string
	byCountry := make(map[string][]string)
	countryOrder := []string{}
	countryMeta := make(map[string]string)

	for _, n := range nodes {
		name := formatScoredNodeName(n, used)
		yamlEntry := nodeToClashYAML(n, name)
		if yamlEntry == "" {
			continue
		}
		sb.WriteString(yamlEntry)
		allNames = append(allNames, name)
		cc := n.CountryCode
		if cc == "" {
			cc = "UN"
		}
		if _, exists := byCountry[cc]; !exists {
			countryOrder = append(countryOrder, cc)
			countryMeta[cc] = fmt.Sprintf("%s %s节点", n.CountryFlag, n.CountryName)
		}
		byCountry[cc] = append(byCountry[cc], name)
	}

	sb.WriteString("\nproxy-groups:\n")
	sb.WriteString("  - name: \"🚀 节点选择\"\n    type: select\n    proxies:\n")
	if len(allNames) > 0 {
		sb.WriteString("      - \"♻️ 自动测速\"\n")
	}
	if countryCode == "" {
		for _, cc := range countryOrder {
			fmt.Fprintf(&sb, "      - %s\n", yamlQuote(countryMeta[cc]))
		}
	}
	for _, nm := range allNames {
		fmt.Fprintf(&sb, "      - %s\n", yamlQuote(nm))
	}
	sb.WriteString("      - DIRECT\n")

	if len(allNames) > 0 {
		sb.WriteString("  - name: \"♻️ 自动测速\"\n    type: url-test\n    url: \"https://cp.cloudflare.com/generate_204\"\n    interval: 300\n    tolerance: 50\n    proxies:\n")
		for _, nm := range allNames {
			fmt.Fprintf(&sb, "      - %s\n", yamlQuote(nm))
		}
	}

	if countryCode == "" {
		for _, cc := range countryOrder {
			fmt.Fprintf(&sb, "  - name: %s\n    type: select\n    proxies:\n", yamlQuote(countryMeta[cc]))
			for _, nm := range byCountry[cc] {
				fmt.Fprintf(&sb, "      - %s\n", yamlQuote(nm))
			}
		}
	}

	sb.WriteString("\nrules:\n")
	sb.WriteString("  - IP-CIDR,127.0.0.0/8,DIRECT,no-resolve\n")
	sb.WriteString("  - IP-CIDR,10.0.0.0/8,DIRECT,no-resolve\n")
	sb.WriteString("  - IP-CIDR,172.16.0.0/12,DIRECT,no-resolve\n")
	sb.WriteString("  - IP-CIDR,192.168.0.0/16,DIRECT,no-resolve\n")
	sb.WriteString("  - GEOIP,CN,DIRECT\n")
	sb.WriteString("  - MATCH,🚀 节点选择\n")

	filename := "v2pulse-clash.yaml"
	if countryCode != "" {
		filename = fmt.Sprintf("v2pulse-clash-%s.yaml", strings.ToLower(countryCode))
	}
	w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Profile-Update-Interval", "1")
	_, _ = w.Write([]byte(sb.String()))
}

func nodeToClashYAML(n model.Node, displayName string) string {
	p := n.Params
	var b strings.Builder
	writeField := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			fmt.Fprintf(&b, "    %s: %s\n", k, yamlQuote(v))
		}
	}
	writeBool := func(k string, v bool) {
		if v {
			fmt.Fprintf(&b, "    %s: true\n", k)
		}
	}

	switch n.Protocol {
	case model.ProtoVLESS:
		fmt.Fprintf(&b, "  - name: %s\n    type: vless\n    server: %s\n    port: %d\n", yamlQuote(displayName), yamlQuote(n.Server), n.Port)
		writeField("uuid", p["uuid"])
		writeField("flow", p["flow"])
		writeField("network", defaultStr(p["type"], "tcp"))
		sec := strings.ToLower(p["security"])
		if sec == "tls" || sec == "reality" {
			b.WriteString("    tls: true\n")
			writeField("servername", p["sni"])
			writeField("client-fingerprint", defaultStr(p["fp"], "chrome"))
			writeBool("skip-cert-verify", isTruthy(p["allowInsecure"]))
		}
		if sec == "reality" {
			b.WriteString("    reality-opts:\n")
			fmt.Fprintf(&b, "      public-key: %s\n", yamlQuote(p["pbk"]))
			if p["sid"] != "" {
				fmt.Fprintf(&b, "      short-id: %s\n", yamlQuote(p["sid"]))
			}
		}
		writeClashTransport(&b, p)
		b.WriteString("    udp: true\n")

	case model.ProtoVMess:
		aid, _ := strconv.Atoi(p["alterId"])
		fmt.Fprintf(&b, "  - name: %s\n    type: vmess\n    server: %s\n    port: %d\n", yamlQuote(displayName), yamlQuote(n.Server), n.Port)
		writeField("uuid", p["uuid"])
		fmt.Fprintf(&b, "    alterId: %d\n", aid)
		writeField("cipher", defaultStr(p["security"], "auto"))
		writeField("network", defaultStr(p["type"], "tcp"))
		if strings.ToLower(p["tls"]) == "tls" {
			b.WriteString("    tls: true\n")
			writeField("servername", p["sni"])
			writeBool("skip-cert-verify", isTruthy(p["allowInsecure"]))
		}
		writeClashTransport(&b, p)
		b.WriteString("    udp: true\n")

	case model.ProtoTrojan:
		fmt.Fprintf(&b, "  - name: %s\n    type: trojan\n    server: %s\n    port: %d\n", yamlQuote(displayName), yamlQuote(n.Server), n.Port)
		writeField("password", p["password"])
		writeField("sni", p["sni"])
		writeField("network", defaultStr(p["type"], "tcp"))
		writeBool("skip-cert-verify", isTruthy(p["allowInsecure"]))
		writeClashTransport(&b, p)
		b.WriteString("    udp: true\n")

	case model.ProtoSS:
		fmt.Fprintf(&b, "  - name: %s\n    type: ss\n    server: %s\n    port: %d\n", yamlQuote(displayName), yamlQuote(n.Server), n.Port)
		writeField("cipher", p["method"])
		writeField("password", p["password"])
		b.WriteString("    udp: true\n")

	case model.ProtoHysteria2:
		fmt.Fprintf(&b, "  - name: %s\n    type: hysteria2\n    server: %s\n    port: %d\n", yamlQuote(displayName), yamlQuote(n.Server), n.Port)
		writeField("password", p["password"])
		writeField("sni", p["sni"])
		writeField("obfs", p["obfs"])
		writeField("obfs-password", p["obfsPassword"])
		writeBool("skip-cert-verify", isTruthy(p["allowInsecure"]))

	case model.ProtoTUIC:
		fmt.Fprintf(&b, "  - name: %s\n    type: tuic\n    server: %s\n    port: %d\n", yamlQuote(displayName), yamlQuote(n.Server), n.Port)
		writeField("uuid", p["uuid"])
		writeField("password", p["password"])
		writeField("sni", p["sni"])
		writeField("congestion-controller", defaultStr(p["congestionControl"], "bbr"))
		writeField("udp-relay-mode", defaultStr(p["udpRelayMode"], "native"))
		writeBool("skip-cert-verify", isTruthy(p["allowInsecure"]))

	case model.ProtoSocks:
		fmt.Fprintf(&b, "  - name: %s\n    type: socks5\n    server: %s\n    port: %d\n", yamlQuote(displayName), yamlQuote(n.Server), n.Port)
		writeField("username", p["username"])
		writeField("password", p["password"])

	case model.ProtoHTTP:
		fmt.Fprintf(&b, "  - name: %s\n    type: http\n    server: %s\n    port: %d\n", yamlQuote(displayName), yamlQuote(n.Server), n.Port)
		writeField("username", p["username"])
		writeField("password", p["password"])
		writeBool("tls", isTruthy(p["tls"]))

	default:
		return ""
	}
	return b.String()
}

func writeClashTransport(b *strings.Builder, p map[string]string) {
	netType := strings.ToLower(p["type"])
	switch netType {
	case "ws":
		b.WriteString("    ws-opts:\n")
		fmt.Fprintf(b, "      path: %s\n", yamlQuote(defaultStr(p["path"], "/")))
		if p["host"] != "" {
			b.WriteString("      headers:\n")
			fmt.Fprintf(b, "        Host: %s\n", yamlQuote(p["host"]))
		}
	case "grpc":
		b.WriteString("    grpc-opts:\n")
		svc := p["serviceName"]
		if svc == "" {
			svc = p["path"]
		}
		fmt.Fprintf(b, "      grpc-service-name: %s\n", yamlQuote(svc))
	}
}

func yamlQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// ---------- sing-box / NekoBox / Hiddify / SFI JSON Exporters ----------

func (s *Server) handleSubSingBoxGateway(w http.ResponseWriter, r *http.Request) {
	snap := s.engine.Snapshot()
	host, port := s.resolveGatewayHostPort(r, snap)

	globalTag := "⚡ V2Pulse 智能网关"
	selectorTags := []string{globalTag}
	outbounds := []map[string]any{
		{
			"type":        "socks",
			"tag":         globalTag,
			"server":      host,
			"server_port": port,
			"version":     "5",
		},
	}

	for _, c := range snap.Countries {
		if c.Code == "UN" {
			continue
		}
		tag := fmt.Sprintf("%s %s · 自动优选", c.Flag, c.Name)
		selectorTags = append(selectorTags, tag)
		outbounds = append(outbounds, map[string]any{
			"type":        "socks",
			"tag":         tag,
			"server":      host,
			"server_port": port,
			"version":     "5",
			"username":    "country-" + c.Code,
			"password":    core.InternalAuthPass,
		})
	}

	selectorTags = append(selectorTags, "direct")
	finalOutbounds := append([]map[string]any{
		{
			"type":      "selector",
			"tag":       "🚀 节点选择",
			"outbounds": selectorTags,
			"default":   globalTag,
		},
	}, outbounds...)
	finalOutbounds = append(finalOutbounds, map[string]any{"type": "direct", "tag": "direct"})

	profile := map[string]any{
		"log": map[string]any{"level": "warn"},
		"inbounds": []map[string]any{
			{
				"type":        "mixed",
				"tag":         "mixed-in",
				"listen":      "127.0.0.1",
				"listen_port": 2080,
			},
		},
		"outbounds": finalOutbounds,
		"route": map[string]any{
			"rules": []map[string]any{
				{"ip_is_private": true, "outbound": "direct"},
			},
			"final": "🚀 节点选择",
		},
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="v2pulse-singbox-gateway.json"`)
	w.Header().Set("Profile-Update-Interval", "1")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(profile)
}

func (s *Server) handleSubSingBoxAll(w http.ResponseWriter, r *http.Request) {
	s.serveSingBoxNodes(w, r, "")
}

func (s *Server) handleSubSingBoxCountry(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(strings.Trim(strings.TrimPrefix(r.URL.Path, "/sub/singbox/country/"), "/"))
	s.serveSingBoxNodes(w, r, code)
}

func (s *Server) serveSingBoxNodes(w http.ResponseWriter, r *http.Request, countryCode string) {
	snap := s.engine.Snapshot()
	nodes := filterAndLabelNodes(snap, r, countryCode)

	used := make(map[string]int)
	labeledNodes := make([]model.Node, 0, len(nodes))
	for _, n := range nodes {
		cp := n
		cp.Tag = formatScoredNodeName(n, used)
		labeledNodes = append(labeledNodes, cp)
	}

	// Reuse core.GenerateSingBoxConfig to build authentic sing-box outbounds, then wrap in client selector profile
	rawCfg, tags, _ := core.GenerateSingBoxConfig(labeledNodes, 10818)
	var parsed struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	_ = json.Unmarshal(rawCfg, &parsed)

	selectorList := append([]string(nil), tags...)
	selectorList = append(selectorList, "direct")
	outbounds := append([]map[string]any{
		{
			"type":      "selector",
			"tag":       "🚀 节点选择",
			"outbounds": selectorList,
		},
	}, parsed.Outbounds...)

	profile := map[string]any{
		"log": map[string]any{"level": "warn"},
		"inbounds": []map[string]any{
			{
				"type":        "mixed",
				"tag":         "mixed-in",
				"listen":      "127.0.0.1",
				"listen_port": 2080,
			},
		},
		"outbounds": outbounds,
		"route": map[string]any{
			"rules": []map[string]any{
				{"ip_is_private": true, "outbound": "direct"},
			},
			"final": "🚀 节点选择",
		},
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Profile-Update-Interval", "1")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(profile)
}

// ---------- Surge / Surfboard / Loon Exporters ----------

func (s *Server) handleSubSurgeGateway(w http.ResponseWriter, r *http.Request) {
	snap := s.engine.Snapshot()
	host, port := s.resolveGatewayHostPort(r, snap)

	var sb strings.Builder
	sb.WriteString("# V2Pulse · Surge / Surfboard 智能网关配置\n[Proxy]\n")
	globalName := "⚡ V2Pulse 智能网关"
	members := []string{globalName}
	fmt.Fprintf(&sb, "%s = socks5, %s, %d\n", globalName, host, port)

	for _, c := range snap.Countries {
		if c.Code == "UN" {
			continue
		}
		label := fmt.Sprintf("%s %s · 自动优选", c.Flag, c.Name)
		members = append(members, label)
		fmt.Fprintf(&sb, "%s = socks5, %s, %d, username=country-%s, password=%s\n", label, host, port, c.Code, core.InternalAuthPass)
	}

	sb.WriteString("\n[Proxy Group]\n")
	fmt.Fprintf(&sb, "🚀 节点选择 = select, %s, DIRECT\n", strings.Join(members, ", "))
	sb.WriteString("\n[Rule]\nGEOIP,CN,DIRECT\nFINAL,🚀 节点选择\n")

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Profile-Update-Interval", "1")
	_, _ = w.Write([]byte(sb.String()))
}

func (s *Server) handleSubSurgeAll(w http.ResponseWriter, r *http.Request) {
	snap := s.engine.Snapshot()
	nodes := filterAndLabelNodes(snap, r, "")

	var sb strings.Builder
	sb.WriteString("# V2Pulse · Surge / Surfboard 清洗优选节点\n[Proxy]\n")
	used := make(map[string]int)
	var names []string

	for _, n := range nodes {
		name := strings.ReplaceAll(formatScoredNodeName(n, used), ",", " ")
		line := nodeToSurgeLine(n, name)
		if line == "" {
			continue
		}
		sb.WriteString(line + "\n")
		names = append(names, name)
	}
	if len(names) > 0 {
		sb.WriteString("\n[Proxy Group]\n")
		fmt.Fprintf(&sb, "🚀 节点选择 = select, %s, DIRECT\n", strings.Join(names, ", "))
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Profile-Update-Interval", "1")
	_, _ = w.Write([]byte(sb.String()))
}

func nodeToSurgeLine(n model.Node, name string) string {
	p := n.Params
	switch n.Protocol {
	case model.ProtoTrojan:
		parts := []string{fmt.Sprintf("%s = trojan, %s, %d, password=%s", name, n.Server, n.Port, p["password"])}
		if p["sni"] != "" {
			parts = append(parts, "sni="+p["sni"])
		}
		if isTruthy(p["allowInsecure"]) {
			parts = append(parts, "skip-cert-verify=true")
		}
		return strings.Join(parts, ", ")
	case model.ProtoVMess:
		parts := []string{fmt.Sprintf("%s = vmess, %s, %d, username=%s", name, n.Server, n.Port, p["uuid"])}
		if strings.ToLower(p["tls"]) == "tls" {
			parts = append(parts, "tls=true")
		}
		if p["sni"] != "" {
			parts = append(parts, "sni="+p["sni"])
		}
		if strings.ToLower(p["type"]) == "ws" {
			parts = append(parts, "ws=true", "ws-path="+defaultStr(p["path"], "/"))
		}
		return strings.Join(parts, ", ")
	case model.ProtoSS:
		return fmt.Sprintf("%s = ss, %s, %d, encrypt-method=%s, password=%s", name, n.Server, n.Port, p["method"], p["password"])
	case model.ProtoHysteria2:
		parts := []string{fmt.Sprintf("%s = hysteria2, %s, %d, password=%s", name, n.Server, n.Port, p["password"])}
		if p["sni"] != "" {
			parts = append(parts, "sni="+p["sni"])
		}
		return strings.Join(parts, ", ")
	case model.ProtoSocks:
		if p["username"] != "" {
			return fmt.Sprintf("%s = socks5, %s, %d, username=%s, password=%s", name, n.Server, n.Port, p["username"], p["password"])
		}
		return fmt.Sprintf("%s = socks5, %s, %d", name, n.Server, n.Port)
	case model.ProtoHTTP:
		scheme := "http"
		if isTruthy(p["tls"]) {
			scheme = "https"
		}
		if p["username"] != "" {
			return fmt.Sprintf("%s = %s, %s, %d, %s, %s", name, scheme, n.Server, n.Port, p["username"], p["password"])
		}
		return fmt.Sprintf("%s = %s, %s, %d", name, scheme, n.Server, n.Port)
	default:
		return ""
	}
}

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func isTruthy(v string) bool {
	s := strings.ToLower(strings.TrimSpace(v))
	return s == "1" || s == "true" || s == "yes"
}
