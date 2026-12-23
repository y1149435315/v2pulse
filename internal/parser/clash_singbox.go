package parser

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"v2pulse/internal/model"
)

// parseClashYAML parses Clash / Mihomo YAML subscriptions (both block style and inline flow `{...}` style)
// using zero external dependencies.
func parseClashYAML(content, subID, subName string) ([]model.Node, int) {
	items := extractClashProxyMaps(content)
	if len(items) == 0 {
		return nil, 0
	}

	var nodes []model.Node
	seen := make(map[string]bool)
	skipped := 0

	for _, m := range items {
		n, ok := clashMapToNode(m)
		if !ok {
			skipped++
			continue
		}
		if isDummyInfoNode(n) {
			skipped++
			continue
		}
		n.SubscriptionID = subID
		n.SubName = subName
		if seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		nodes = append(nodes, n)
	}
	return nodes, skipped
}

// extractClashProxyMaps extracts the list of proxy key-value objects under `proxies:`.
func extractClashProxyMaps(content string) []map[string]any {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	inProxies := false
	proxiesIndent := -1

	var result []map[string]any
	var cur map[string]any
	var nestedKey string
	var nestedIndent int
	var subNestedKey string
	var subNestedIndent int

	flushCur := func() {
		if len(cur) > 0 {
			result = append(result, cur)
			cur = nil
		}
		nestedKey = ""
		subNestedKey = ""
	}

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := countIndent(rawLine)

		if !inProxies {
			if strings.HasPrefix(trimmed, "proxies:") {
				inProxies = true
				proxiesIndent = indent
				// Handle inline flow array on same line if any: proxies: [...]
				rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "proxies:"))
				if strings.HasPrefix(rest, "[") {
					// Rare inline array; handled cleanly if single objects
					continue
				}
			}
			continue
		}

		// Left the `proxies:` top-level block when encountering another key at <= proxiesIndent
		if indent <= proxiesIndent && !strings.HasPrefix(trimmed, "-") {
			flushCur()
			break
		}

		// New list item
		if strings.HasPrefix(trimmed, "-") && (len(trimmed) == 1 || trimmed[1] == ' ' || trimmed[1] == '{') {
			// Check if this '-' is a sub-list item (like alpn: \n - h2) rather than a new proxy item
			if cur != nil && nestedKey != "" && indent > nestedIndent {
				val := unquoteYAML(strings.TrimSpace(trimmed[1:]))
				appendToListField(cur, nestedKey, val)
				continue
			}
			if cur != nil && indent > proxiesIndent+2 && !strings.Contains(trimmed, "name:") && !strings.Contains(trimmed, "type:") && !strings.HasPrefix(strings.TrimSpace(trimmed[1:]), "{") {
				// List value for previous key (e.g. alpn:\n  - h2)
				if nestedKey != "" {
					appendToListField(cur, nestedKey, unquoteYAML(strings.TrimSpace(trimmed[1:])))
				}
				continue
			}

			flushCur()
			itemBody := strings.TrimSpace(trimmed[1:])
			if strings.HasPrefix(itemBody, "{") {
				if m := parseFlowMap(itemBody); len(m) > 0 {
					result = append(result, m)
				}
				continue
			}

			cur = make(map[string]any)
			nestedKey = ""
			subNestedKey = ""
			if k, v, ok := splitYAMLKeyVal(itemBody); ok {
				assignYAMLField(cur, k, v, &nestedKey, &nestedIndent, indent+2)
			}
			continue
		}

		if cur == nil {
			continue
		}

		k, v, ok := splitYAMLKeyVal(trimmed)
		if !ok {
			continue
		}

		// Determine nesting level
		if subNestedKey != "" && indent > subNestedIndent {
			if parent, ok := cur[nestedKey].(map[string]any); ok {
				if sub, ok := parent[subNestedKey].(map[string]any); ok {
					sub[k] = parseYAMLScalarOrFlow(v)
					continue
				}
			}
		} else if indent <= subNestedIndent {
			subNestedKey = ""
		}

		if nestedKey != "" && indent > nestedIndent {
			parent, ok := cur[nestedKey].(map[string]any)
			if !ok {
				parent = make(map[string]any)
				cur[nestedKey] = parent
			}
			if v == "" {
				parent[k] = make(map[string]any)
				subNestedKey = k
				subNestedIndent = indent
			} else {
				parent[k] = parseYAMLScalarOrFlow(v)
			}
			continue
		} else if indent <= nestedIndent {
			nestedKey = ""
			subNestedKey = ""
		}

		assignYAMLField(cur, k, v, &nestedKey, &nestedIndent, indent)
	}

	flushCur()
	return result
}

func assignYAMLField(cur map[string]any, k, v string, nestedKey *string, nestedIndent *int, indent int) {
	if v == "" {
		cur[k] = make(map[string]any)
		*nestedKey = k
		*nestedIndent = indent
		return
	}
	cur[k] = parseYAMLScalarOrFlow(v)
}

func appendToListField(cur map[string]any, key, val string) {
	if val == "" {
		return
	}
	switch existing := cur[key].(type) {
	case []string:
		cur[key] = append(existing, val)
	default:
		cur[key] = []string{val}
	}
}

func parseYAMLScalarOrFlow(v string) any {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "{") {
		return parseFlowMap(v)
	}
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
		inner := strings.TrimSpace(v[1 : len(v)-1])
		if inner == "" {
			return []string{}
		}
		parts := splitTopLevel(inner, ',')
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := unquoteYAML(strings.TrimSpace(p)); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return unquoteYAML(v)
}

// parseFlowMap parses YAML flow-style inline objects like:
// {name: "🇯🇵 JP 01", type: vmess, server: a.com, port: 443, ws-opts: {path: /ws, headers: {Host: a.com}}}
func parseFlowMap(s string) map[string]any {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "{") {
		return nil
	}
	// Find matching closing brace
	end := strings.LastIndex(s, "}")
	if end <= 0 {
		return nil
	}
	inner := strings.TrimSpace(s[1:end])
	if inner == "" {
		return nil
	}

	out := make(map[string]any)
	entries := splitTopLevel(inner, ',')
	for _, entry := range entries {
		k, v, ok := splitYAMLKeyVal(strings.TrimSpace(entry))
		if !ok {
			continue
		}
		out[k] = parseYAMLScalarOrFlow(v)
	}
	return out
}

func splitTopLevel(s string, sep rune) []string {
	var parts []string
	var cur strings.Builder
	depthBrace := 0
	depthBracket := 0
	var quote rune
	escaped := false

	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if quote != 0 {
			if r == '\\' && quote == '"' {
				escaped = true
				cur.WriteRune(r)
				continue
			}
			if r == quote {
				quote = 0
			}
			cur.WriteRune(r)
			continue
		}
		switch r {
		case '"', '\'':
			quote = r
			cur.WriteRune(r)
		case '{':
			depthBrace++
			cur.WriteRune(r)
		case '}':
			if depthBrace > 0 {
				depthBrace--
			}
			cur.WriteRune(r)
		case '[':
			depthBracket++
			cur.WriteRune(r)
		case ']':
			if depthBracket > 0 {
				depthBracket--
			}
			cur.WriteRune(r)
		default:
			if r == sep && depthBrace == 0 && depthBracket == 0 {
				parts = append(parts, cur.String())
				cur.Reset()
			} else {
				cur.WriteRune(r)
			}
		}
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	return parts
}

func splitYAMLKeyVal(s string) (string, string, bool) {
	var quote rune
	for i := 0; i < len(s); i++ {
		ch := rune(s[i])
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == ':' && (i+1 == len(s) || s[i+1] == ' ' || s[i+1] == '\t') {
			k := unquoteYAML(strings.TrimSpace(s[:i]))
			v := strings.TrimSpace(s[i+1:])
			// Strip trailing inline YAML comment when outside quotes
			v = stripInlineComment(v)
			if k == "" {
				return "", "", false
			}
			return strings.ToLower(k), v, true
		}
	}
	return "", "", false
}

func stripInlineComment(v string) string {
	var quote rune
	for i := 0; i < len(v); i++ {
		ch := rune(v[i])
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == '#' && i > 0 && (v[i-1] == ' ' || v[i-1] == '\t') {
			return strings.TrimSpace(v[:i])
		}
	}
	return v
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if s[0] == '"' && s[len(s)-1] == '"' {
			if unq, err := strconv.Unquote(s); err == nil {
				return unq
			}
			return s[1 : len(s)-1]
		}
		if s[0] == '\'' && s[len(s)-1] == '\'' {
			return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
		}
	}
	return s
}

func countIndent(s string) int {
	n := 0
	for _, r := range s {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 2
		} else {
			break
		}
	}
	return n
}

func clashMapToNode(m map[string]any) (model.Node, bool) {
	ptype := strings.ToLower(mapStr(m, "type"))
	server := mapStr(m, "server")
	port := mapInt(m, "port")
	name := mapStr(m, "name")
	if server == "" || port <= 0 || port > 65535 {
		return model.Node{}, false
	}

	params := make(map[string]string)
	var proto model.Protocol

	switch ptype {
	case "vless":
		proto = model.ProtoVLESS
		params["uuid"] = mapStr(m, "uuid")
		if params["uuid"] == "" {
			return model.Node{}, false
		}
		params["encryption"] = "none"
		params["flow"] = mapStr(m, "flow")
		params["type"] = defaultStr(mapStr(m, "network"), "tcp")
		params["sni"] = firstNonEmpty(mapStr(m, "servername"), mapStr(m, "sni"))
		params["fp"] = mapStr(m, "client-fingerprint")
		params["alpn"] = mapCSV(m, "alpn")
		if mapBool(m, "skip-cert-verify") {
			params["allowInsecure"] = "1"
		}
		if ro, ok := m["reality-opts"].(map[string]any); ok {
			params["security"] = "reality"
			params["pbk"] = mapStr(ro, "public-key")
			params["sid"] = mapStr(ro, "short-id")
		} else if mapBool(m, "tls") {
			params["security"] = "tls"
		} else {
			params["security"] = "none"
		}
		applyClashTransportOpts(m, params)

	case "vmess":
		proto = model.ProtoVMess
		params["uuid"] = mapStr(m, "uuid")
		if params["uuid"] == "" {
			return model.Node{}, false
		}
		params["alterId"] = strconv.Itoa(mapInt(m, "alterid"))
		params["security"] = defaultStr(mapStr(m, "cipher"), "auto")
		params["type"] = defaultStr(mapStr(m, "network"), "tcp")
		params["sni"] = firstNonEmpty(mapStr(m, "servername"), mapStr(m, "sni"))
		params["fp"] = mapStr(m, "client-fingerprint")
		params["alpn"] = mapCSV(m, "alpn")
		if mapBool(m, "tls") {
			params["tls"] = "tls"
		}
		if mapBool(m, "skip-cert-verify") {
			params["allowInsecure"] = "1"
		}
		applyClashTransportOpts(m, params)

	case "trojan":
		proto = model.ProtoTrojan
		params["password"] = mapStr(m, "password")
		if params["password"] == "" {
			return model.Node{}, false
		}
		params["security"] = "tls"
		params["type"] = defaultStr(mapStr(m, "network"), "tcp")
		params["sni"] = firstNonEmpty(mapStr(m, "sni"), mapStr(m, "servername"))
		params["fp"] = mapStr(m, "client-fingerprint")
		params["alpn"] = mapCSV(m, "alpn")
		if mapBool(m, "skip-cert-verify") {
			params["allowInsecure"] = "1"
		}
		applyClashTransportOpts(m, params)

	case "ss", "shadowsocks":
		proto = model.ProtoSS
		params["method"] = mapStr(m, "cipher")
		params["password"] = mapStr(m, "password")
		if params["method"] == "" {
			return model.Node{}, false
		}

	case "hysteria2", "hy2":
		proto = model.ProtoHysteria2
		params["password"] = mapStr(m, "password")
		params["sni"] = firstNonEmpty(mapStr(m, "sni"), mapStr(m, "servername"))
		params["obfs"] = mapStr(m, "obfs")
		params["obfsPassword"] = mapStr(m, "obfs-password")
		if mapBool(m, "skip-cert-verify") {
			params["allowInsecure"] = "1"
		}

	case "tuic":
		proto = model.ProtoTUIC
		params["uuid"] = mapStr(m, "uuid")
		params["password"] = mapStr(m, "password")
		params["sni"] = firstNonEmpty(mapStr(m, "sni"), mapStr(m, "servername"))
		params["alpn"] = mapCSV(m, "alpn")
		params["congestionControl"] = defaultStr(mapStr(m, "congestion-controller"), "bbr")
		params["udpRelayMode"] = defaultStr(mapStr(m, "udp-relay-mode"), "native")
		if mapBool(m, "skip-cert-verify") {
			params["allowInsecure"] = "1"
		}

	case "socks5", "socks":
		proto = model.ProtoSocks
		params["username"] = mapStr(m, "username")
		params["password"] = mapStr(m, "password")

	case "http":
		proto = model.ProtoHTTP
		params["username"] = mapStr(m, "username")
		params["password"] = mapStr(m, "password")
		if mapBool(m, "tls") {
			params["tls"] = "1"
		}

	default:
		return model.Node{}, false
	}

	n := model.Node{
		Name:     strings.TrimSpace(name),
		Protocol: proto,
		Server:   server,
		Port:     port,
		Params:   params,
	}
	if n.Name == "" {
		n.Name = fmt.Sprintf("%s:%d", server, port)
	}
	n.RawURI = BuildShareURI(n)
	finalizeNode(&n)
	return n, true
}

func applyClashTransportOpts(m map[string]any, params map[string]string) {
	if ws, ok := m["ws-opts"].(map[string]any); ok {
		params["path"] = mapStr(ws, "path")
		if hdrs, ok := ws["headers"].(map[string]any); ok {
			params["host"] = firstNonEmpty(mapStr(hdrs, "host"), mapStr(hdrs, "Host"))
		}
	}
	if gr, ok := m["grpc-opts"].(map[string]any); ok {
		params["serviceName"] = mapStr(gr, "grpc-service-name")
	}
	if h2, ok := m["h2-opts"].(map[string]any); ok {
		params["path"] = mapStr(h2, "path")
		params["host"] = mapCSV(h2, "host")
	}
}

// parseSingBoxJSON parses a sing-box JSON profile's `outbounds` array.
func parseSingBoxJSON(content, subID, subName string) ([]model.Node, int) {
	var doc struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal([]byte(content), &doc); err != nil || len(doc.Outbounds) == 0 {
		return nil, 0
	}

	var nodes []model.Node
	seen := make(map[string]bool)
	skipped := 0

	for _, ob := range doc.Outbounds {
		n, ok := singBoxOutboundToNode(ob)
		if !ok {
			continue
		}
		if isDummyInfoNode(n) {
			skipped++
			continue
		}
		n.SubscriptionID = subID
		n.SubName = subName
		if seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		nodes = append(nodes, n)
	}
	return nodes, skipped
}

func singBoxOutboundToNode(ob map[string]any) (model.Node, bool) {
	ptype := strings.ToLower(mapStr(ob, "type"))
	switch ptype {
	case "direct", "block", "dns", "selector", "urltest", "":
		return model.Node{}, false
	}
	server := mapStr(ob, "server")
	port := mapInt(ob, "server_port")
	if server == "" || port <= 0 {
		return model.Node{}, false
	}

	params := make(map[string]string)
	var proto model.Protocol

	applyTLS := func() {
		tlsObj, ok := ob["tls"].(map[string]any)
		if !ok || !mapBool(tlsObj, "enabled") {
			return
		}
		params["sni"] = mapStr(tlsObj, "server_name")
		params["alpn"] = mapCSV(tlsObj, "alpn")
		if mapBool(tlsObj, "insecure") {
			params["allowInsecure"] = "1"
		}
		if utls, ok := tlsObj["utls"].(map[string]any); ok {
			params["fp"] = mapStr(utls, "fingerprint")
		}
		if real, ok := tlsObj["reality"].(map[string]any); ok && mapBool(real, "enabled") {
			params["security"] = "reality"
			params["pbk"] = mapStr(real, "public_key")
			params["sid"] = mapStr(real, "short_id")
		} else {
			params["security"] = "tls"
			params["tls"] = "tls"
		}
	}

	applyTransport := func() {
		tr, ok := ob["transport"].(map[string]any)
		if !ok {
			return
		}
		params["type"] = defaultStr(mapStr(tr, "type"), "tcp")
		params["path"] = mapStr(tr, "path")
		params["serviceName"] = mapStr(tr, "service_name")
		if hdrs, ok := tr["headers"].(map[string]any); ok {
			params["host"] = firstNonEmpty(mapStr(hdrs, "host"), mapStr(hdrs, "Host"))
		} else if h := mapCSV(tr, "host"); h != "" {
			params["host"] = h
		}
	}

	switch ptype {
	case "vless":
		proto = model.ProtoVLESS
		params["uuid"] = mapStr(ob, "uuid")
		params["flow"] = mapStr(ob, "flow")
		params["encryption"] = "none"
		params["type"] = "tcp"
		params["security"] = "none"
		applyTLS()
		applyTransport()
	case "vmess":
		proto = model.ProtoVMess
		params["uuid"] = mapStr(ob, "uuid")
		params["alterId"] = strconv.Itoa(mapInt(ob, "alter_id"))
		params["security"] = defaultStr(mapStr(ob, "security"), "auto")
		params["type"] = "tcp"
		applyTLS()
		applyTransport()
	case "trojan":
		proto = model.ProtoTrojan
		params["password"] = mapStr(ob, "password")
		params["security"] = "tls"
		params["type"] = "tcp"
		applyTLS()
		applyTransport()
	case "shadowsocks":
		proto = model.ProtoSS
		params["method"] = mapStr(ob, "method")
		params["password"] = mapStr(ob, "password")
	case "hysteria2":
		proto = model.ProtoHysteria2
		params["password"] = mapStr(ob, "password")
		applyTLS()
		if obfs, ok := ob["obfs"].(map[string]any); ok {
			params["obfs"] = mapStr(obfs, "type")
			params["obfsPassword"] = mapStr(obfs, "password")
		}
	case "tuic":
		proto = model.ProtoTUIC
		params["uuid"] = mapStr(ob, "uuid")
		params["password"] = mapStr(ob, "password")
		params["congestionControl"] = defaultStr(mapStr(ob, "congestion_control"), "bbr")
		params["udpRelayMode"] = defaultStr(mapStr(ob, "udp_relay_mode"), "native")
		applyTLS()
	case "socks":
		proto = model.ProtoSocks
		params["username"] = mapStr(ob, "username")
		params["password"] = mapStr(ob, "password")
	case "http":
		proto = model.ProtoHTTP
		params["username"] = mapStr(ob, "username")
		params["password"] = mapStr(ob, "password")
		applyTLS()
	default:
		return model.Node{}, false
	}

	n := model.Node{
		Name:     strings.TrimSpace(mapStr(ob, "tag")),
		Protocol: proto,
		Server:   server,
		Port:     port,
		Params:   params,
	}
	if n.Name == "" {
		n.Name = fmt.Sprintf("%s:%d", server, port)
	}
	n.RawURI = BuildShareURI(n)
	finalizeNode(&n)
	return n, true
}

// parseSurgeConfig parses Surge / Surfboard `[Proxy]` lines such as:
// JP 01 = trojan, jp.example.com, 443, password=xxx, sni=jp.example.com
func parseSurgeConfig(content, subID, subName string) ([]model.Node, int) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	inProxy := !strings.Contains(content, "[Proxy]")
	var nodes []model.Node
	seen := make(map[string]bool)
	skipped := 0

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inProxy = strings.EqualFold(line, "[Proxy]")
			continue
		}
		if !inProxy {
			continue
		}
		eq := strings.Index(line, "=")
		if eq <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:eq])
		fields := splitTopLevel(strings.TrimSpace(line[eq+1:]), ',')
		if len(fields) < 3 {
			continue
		}
		ptype := strings.ToLower(strings.TrimSpace(fields[0]))
		server := strings.TrimSpace(fields[1])
		port, err := strconv.Atoi(strings.TrimSpace(fields[2]))
		if err != nil || server == "" || port <= 0 {
			continue
		}
		kv := make(map[string]string)
		for _, f := range fields[3:] {
			if idx := strings.Index(f, "="); idx > 0 {
				kv[strings.ToLower(strings.TrimSpace(f[:idx]))] = unquoteYAML(strings.TrimSpace(f[idx+1:]))
			}
		}

		params := make(map[string]string)
		var proto model.Protocol
		switch ptype {
		case "trojan":
			proto = model.ProtoTrojan
			params["password"] = kv["password"]
			params["sni"] = kv["sni"]
			params["security"] = "tls"
			params["type"] = "tcp"
			if kv["ws"] == "true" {
				params["type"] = "ws"
				params["path"] = kv["ws-path"]
			}
		case "vmess":
			proto = model.ProtoVMess
			params["uuid"] = kv["username"]
			params["security"] = defaultStr(kv["encrypt-method"], "auto")
			params["type"] = "tcp"
			if kv["tls"] == "true" {
				params["tls"] = "tls"
			}
			params["sni"] = kv["sni"]
			if kv["ws"] == "true" {
				params["type"] = "ws"
				params["path"] = kv["ws-path"]
			}
		case "ss", "shadowsocks":
			proto = model.ProtoSS
			params["method"] = kv["encrypt-method"]
			params["password"] = kv["password"]
		case "hysteria2":
			proto = model.ProtoHysteria2
			params["password"] = kv["password"]
			params["sni"] = kv["sni"]
		case "socks5", "socks5-tls":
			proto = model.ProtoSocks
			params["username"] = kv["username"]
			params["password"] = kv["password"]
		case "http", "https":
			proto = model.ProtoHTTP
			params["username"] = kv["username"]
			params["password"] = kv["password"]
			if ptype == "https" || kv["tls"] == "true" {
				params["tls"] = "1"
			}
		default:
			continue
		}
		if kv["skip-cert-verify"] == "true" {
			params["allowInsecure"] = "1"
		}

		n := model.Node{
			Name:           name,
			Protocol:       proto,
			Server:         server,
			Port:           port,
			Params:         params,
			SubscriptionID: subID,
			SubName:        subName,
		}
		n.RawURI = BuildShareURI(n)
		finalizeNode(&n)
		if isDummyInfoNode(n) {
			skipped++
			continue
		}
		if !seen[n.ID] {
			seen[n.ID] = true
			nodes = append(nodes, n)
		}
	}
	return nodes, skipped
}

// BuildShareURI synthesizes a standard v2rayNG / Shadowrocket share URI from a normalized Node
// (essential when a node was imported from Clash YAML, sing-box JSON, or Surge config).
func BuildShareURI(n model.Node) string {
	p := n.Params
	frag := url.PathEscape(n.Name)
	hostPort := fmt.Sprintf("%s:%d", formatHost(n.Server), n.Port)

	switch n.Protocol {
	case model.ProtoVLESS:
		q := url.Values{}
		q.Set("encryption", defaultStr(p["encryption"], "none"))
		q.Set("security", defaultStr(p["security"], "none"))
		q.Set("type", defaultStr(p["type"], "tcp"))
		setIf(q, "flow", p["flow"])
		setIf(q, "sni", p["sni"])
		setIf(q, "fp", p["fp"])
		setIf(q, "pbk", p["pbk"])
		setIf(q, "sid", p["sid"])
		setIf(q, "alpn", p["alpn"])
		setIf(q, "host", p["host"])
		setIf(q, "path", p["path"])
		setIf(q, "serviceName", p["serviceName"])
		setIf(q, "allowInsecure", p["allowInsecure"])
		return fmt.Sprintf("vless://%s@%s?%s#%s", url.PathEscape(p["uuid"]), hostPort, q.Encode(), frag)

	case model.ProtoVMess:
		aid, _ := strconv.Atoi(p["alterId"])
		obj := map[string]any{
			"v":    "2",
			"ps":   n.Name,
			"add":  n.Server,
			"port": n.Port,
			"id":   p["uuid"],
			"aid":  aid,
			"scy":  defaultStr(p["security"], "auto"),
			"net":  defaultStr(p["type"], "tcp"),
			"type": defaultStr(p["headerType"], "none"),
			"host": p["host"],
			"path": p["path"],
			"tls":  p["tls"],
			"sni":  p["sni"],
			"alpn": p["alpn"],
			"fp":   p["fp"],
		}
		b, _ := json.Marshal(obj)
		return "vmess://" + base64.StdEncoding.EncodeToString(b)

	case model.ProtoTrojan:
		q := url.Values{}
		q.Set("security", defaultStr(p["security"], "tls"))
		q.Set("type", defaultStr(p["type"], "tcp"))
		setIf(q, "sni", p["sni"])
		setIf(q, "fp", p["fp"])
		setIf(q, "alpn", p["alpn"])
		setIf(q, "host", p["host"])
		setIf(q, "path", p["path"])
		setIf(q, "serviceName", p["serviceName"])
		setIf(q, "allowInsecure", p["allowInsecure"])
		return fmt.Sprintf("trojan://%s@%s?%s#%s", url.PathEscape(p["password"]), hostPort, q.Encode(), frag)

	case model.ProtoSS:
		creds := base64.RawURLEncoding.EncodeToString([]byte(p["method"] + ":" + p["password"]))
		return fmt.Sprintf("ss://%s@%s#%s", creds, hostPort, frag)

	case model.ProtoHysteria2:
		q := url.Values{}
		setIf(q, "sni", p["sni"])
		setIf(q, "obfs", p["obfs"])
		setIf(q, "obfs-password", p["obfsPassword"])
		setIf(q, "insecure", p["allowInsecure"])
		return fmt.Sprintf("hysteria2://%s@%s?%s#%s", url.PathEscape(p["password"]), hostPort, q.Encode(), frag)

	case model.ProtoTUIC:
		q := url.Values{}
		setIf(q, "sni", p["sni"])
		setIf(q, "alpn", p["alpn"])
		setIf(q, "congestion_control", p["congestionControl"])
		setIf(q, "udp_relay_mode", p["udpRelayMode"])
		setIf(q, "allow_insecure", p["allowInsecure"])
		return fmt.Sprintf("tuic://%s:%s@%s?%s#%s", url.PathEscape(p["uuid"]), url.PathEscape(p["password"]), hostPort, q.Encode(), frag)

	case model.ProtoSocks:
		if p["username"] != "" {
			creds := base64.StdEncoding.EncodeToString([]byte(p["username"] + ":" + p["password"]))
			return fmt.Sprintf("socks://%s@%s#%s", creds, hostPort, frag)
		}
		return fmt.Sprintf("socks://%s#%s", hostPort, frag)

	case model.ProtoHTTP:
		scheme := "http"
		if p["tls"] == "1" {
			scheme = "https"
		}
		if p["username"] != "" {
			return fmt.Sprintf("%s://%s:%s@%s#%s", scheme, url.PathEscape(p["username"]), url.PathEscape(p["password"]), hostPort, frag)
		}
		return fmt.Sprintf("%s://%s#%s", scheme, hostPort, frag)
	}
	return ""
}

func formatHost(h string) string {
	if strings.Contains(h, ":") && !strings.HasPrefix(h, "[") {
		return "[" + h + "]"
	}
	return h
}

func setIf(q url.Values, k, v string) {
	if strings.TrimSpace(v) != "" {
		q.Set(k, v)
	}
}

func mapStr(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func mapInt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	return anyToInt(m[key])
}

func mapBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	return anyToBool(m[key])
}

func mapCSV(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case []string:
		return strings.Join(x, ",")
	case []any:
		parts := make([]string, 0, len(x))
		for _, it := range x {
			if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
				parts = append(parts, strings.TrimSpace(s))
			}
		}
		return strings.Join(parts, ",")
	default:
		return ""
	}
}
