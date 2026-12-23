package parser

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"v2pulse/internal/model"
)

var infoNodeRe = regexp.MustCompile(`(?i)(剩余流量|套餐到期|过期时间|距离下次重置|到期时间|重置剩余|官网地址|最新官网|流量已用|Traffic|Expire|Remaining)`)

// ParseSubscription auto-detects and parses Clash/Mihomo YAML, sing-box JSON,
// Surge/Surfboard configs, and Base64/plain-text v2rayNG/Shadowrocket URI lists.
func ParseSubscription(raw string, subID, subName string) ([]model.Node, int) {
	content := strings.TrimSpace(raw)
	if content == "" {
		return nil, 0
	}

	// 1. sing-box JSON profile
	if strings.HasPrefix(content, "{") && strings.Contains(content, `"outbounds"`) {
		if nodes, skipped := parseSingBoxJSON(content, subID, subName); len(nodes) > 0 {
			return nodes, skipped
		}
	}

	// 2. Clash / Mihomo YAML profile
	if strings.Contains(content, "proxies:") {
		if nodes, skipped := parseClashYAML(content, subID, subName); len(nodes) > 0 {
			return nodes, skipped
		}
	}

	// 3. Surge / Surfboard [Proxy] config
	if strings.Contains(content, "[Proxy]") {
		if nodes, skipped := parseSurgeConfig(content, subID, subName); len(nodes) > 0 {
			return nodes, skipped
		}
	}

	// 4. Base64-encoded URI list (v2rayNG / Shadowrocket / Quantumult / NekoBox)
	if !containsURIScheme(content) {
		if decoded, err := decodeBase64Flexible(content); err == nil {
			decTrim := strings.TrimSpace(decoded)
			if strings.HasPrefix(decTrim, "{") && strings.Contains(decTrim, `"outbounds"`) {
				if nodes, skipped := parseSingBoxJSON(decTrim, subID, subName); len(nodes) > 0 {
					return nodes, skipped
				}
			}
			if strings.Contains(decTrim, "proxies:") {
				if nodes, skipped := parseClashYAML(decTrim, subID, subName); len(nodes) > 0 {
					return nodes, skipped
				}
			}
			if containsURIScheme(decTrim) {
				content = decTrim
			}
		}
	}

	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var nodes []model.Node
	seen := make(map[string]bool)
	skipped := 0

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		node, err := ParseURI(line)
		if err != nil {
			skipped++
			continue
		}
		if isDummyInfoNode(node) {
			skipped++
			continue
		}
		node.SubscriptionID = subID
		node.SubName = subName
		if seen[node.ID] {
			continue
		}
		seen[node.ID] = true
		nodes = append(nodes, node)
	}
	if len(nodes) == 0 && strings.Contains(content, "=") {
		// Fallback for Surge proxy lines pasted without [Proxy] header
		if sNodes, sSkip := parseSurgeConfig(content, subID, subName); len(sNodes) > 0 {
			return sNodes, sSkip
		}
	}
	return nodes, skipped
}

func containsURIScheme(s string) bool {
	prefixes := []string{"vless://", "vmess://", "trojan://", "ss://", "hysteria2://", "hy2://", "tuic://", "socks://", "socks5://", "http://", "https://"}
	lower := strings.ToLower(s)
	for _, p := range prefixes {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

func isDummyInfoNode(n model.Node) bool {
	if !infoNodeRe.MatchString(n.Name) {
		return false
	}
	// If it looks like a traffic/expiration notice pointing to a dummy host/port, skip it
	if n.Server == "127.0.0.1" || n.Server == "0.0.0.0" || n.Port <= 1 || strings.HasSuffix(n.Server, ".invalid") {
		return true
	}
	// Many airport subscriptions use dummy traffic lines even on normal domains
	if strings.Contains(n.Name, "剩余流量") || strings.Contains(n.Name, "套餐到期") || strings.Contains(n.Name, "距离下次重置") {
		return true
	}
	return false
}

// ParseURI parses a single v2rayNG share URI into a normalized model.Node.
func ParseURI(raw string) (model.Node, error) {
	raw = strings.TrimSpace(raw)
	idx := strings.Index(raw, "://")
	if idx <= 0 {
		return model.Node{}, fmt.Errorf("invalid uri: missing scheme")
	}
	scheme := strings.ToLower(raw[:idx])

	var (
		node model.Node
		err  error
	)
	switch scheme {
	case "vless":
		node, err = parseVLESS(raw)
	case "vmess":
		node, err = parseVMess(raw)
	case "trojan":
		node, err = parseTrojan(raw)
	case "ss":
		node, err = parseShadowsocks(raw)
	case "hysteria2", "hy2":
		node, err = parseHysteria2(raw)
	case "tuic":
		node, err = parseTUIC(raw)
	case "socks", "socks5":
		node, err = parseSocks(raw)
	case "http", "https":
		node, err = parseHTTPProxy(raw, scheme == "https")
	default:
		return model.Node{}, fmt.Errorf("unsupported scheme: %s", scheme)
	}
	if err != nil {
		return model.Node{}, err
	}

	node.RawURI = raw
	finalizeNode(&node)
	return node, nil
}

func finalizeNode(node *model.Node) {
	if strings.TrimSpace(node.Name) == "" {
		node.Name = fmt.Sprintf("%s:%d", node.Server, node.Port)
	}
	node.Status = "unknown"
	node.LatencyMs = -1
	node.AvgLatencyMs = -1

	id := computeNodeID(*node)
	node.ID = id
	node.Tag = "n_" + id[:10]

	ci := DetectCountryFromRemark(node.Name)
	node.CountryCode = ci.Code
	node.CountryName = ci.Name
	node.CountryFlag = ci.Flag
	node.CountrySource = "remark"
}

func computeNodeID(n model.Node) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%d|%s|%s|%s|%s|%s",
		n.Protocol,
		strings.ToLower(n.Server),
		n.Port,
		n.Params["uuid"],
		n.Params["password"],
		n.Params["method"],
		n.Params["path"],
		n.Params["sni"],
	)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func parseVLESS(raw string) (model.Node, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return model.Node{}, err
	}
	host, port, err := splitHostPort(u.Host, 443)
	if err != nil {
		return model.Node{}, err
	}
	q := u.Query()
	name, _ := url.QueryUnescape(u.Fragment)
	params := map[string]string{
		"uuid":        u.User.Username(),
		"encryption":  defaultStr(q.Get("encryption"), "none"),
		"flow":        q.Get("flow"),
		"security":    defaultStr(q.Get("security"), "none"),
		"type":        defaultStr(q.Get("type"), "tcp"),
		"sni":         firstNonEmpty(q.Get("sni"), q.Get("peer")),
		"fp":          q.Get("fp"),
		"pbk":         q.Get("pbk"),
		"sid":         q.Get("sid"),
		"spx":         q.Get("spx"),
		"alpn":        q.Get("alpn"),
		"host":        q.Get("host"),
		"path":        q.Get("path"),
		"serviceName": q.Get("serviceName"),
		"mode":        q.Get("mode"),
		"headerType":  q.Get("headerType"),
		"allowInsecure": firstNonEmpty(q.Get("allowInsecure"), q.Get("insecure")),
	}
	if params["uuid"] == "" {
		return model.Node{}, fmt.Errorf("vless missing uuid")
	}
	return model.Node{
		Name:     strings.TrimSpace(name),
		Protocol: model.ProtoVLESS,
		Server:   host,
		Port:     port,
		Params:   params,
	}, nil
}

type vmessJSON struct {
	V    any    `json:"v"`
	PS   string `json:"ps"`
	Add  string `json:"add"`
	Port any    `json:"port"`
	ID   string `json:"id"`
	Aid  any    `json:"aid"`
	Scy  string `json:"scy"`
	Net  string `json:"net"`
	Type string `json:"type"`
	Host string `json:"host"`
	Path string `json:"path"`
	TLS  string `json:"tls"`
	SNI  string `json:"sni"`
	ALPN string `json:"alpn"`
	FP   string `json:"fp"`
	Skip any    `json:"skip-cert-verify"`
}

func parseVMess(raw string) (model.Node, error) {
	body := strings.TrimPrefix(raw, "vmess://")
	body = strings.TrimPrefix(body, "VMESS://")
	// Standard v2rayN Base64 JSON format
	decoded, err := decodeBase64Flexible(body)
	if err == nil && strings.HasPrefix(strings.TrimSpace(decoded), "{") {
		var vj vmessJSON
		if err := json.Unmarshal([]byte(decoded), &vj); err != nil {
			return model.Node{}, fmt.Errorf("vmess invalid json: %w", err)
		}
		port := anyToInt(vj.Port)
		if vj.Add == "" || port <= 0 || vj.ID == "" {
			return model.Node{}, fmt.Errorf("vmess missing required fields")
		}
		params := map[string]string{
			"uuid":       vj.ID,
			"alterId":    strconv.Itoa(anyToInt(vj.Aid)),
			"security":   defaultStr(vj.Scy, "auto"),
			"type":       defaultStr(vj.Net, "tcp"),
			"headerType": vj.Type,
			"host":       vj.Host,
			"path":       vj.Path,
			"tls":        vj.TLS,
			"sni":        vj.SNI,
			"alpn":       vj.ALPN,
			"fp":         vj.FP,
		}
		if anyToBool(vj.Skip) {
			params["allowInsecure"] = "1"
		}
		return model.Node{
			Name:     strings.TrimSpace(vj.PS),
			Protocol: model.ProtoVMess,
			Server:   strings.TrimSpace(vj.Add),
			Port:     port,
			Params:   params,
		}, nil
	}

	// Fallback: URL-style vmess://uuid@host:port?params#name
	u, err := url.Parse(raw)
	if err != nil {
		return model.Node{}, fmt.Errorf("invalid vmess uri")
	}
	host, port, err := splitHostPort(u.Host, 443)
	if err != nil {
		return model.Node{}, err
	}
	q := u.Query()
	name, _ := url.QueryUnescape(u.Fragment)
	params := map[string]string{
		"uuid":     u.User.Username(),
		"alterId":  defaultStr(q.Get("alterId"), "0"),
		"security": defaultStr(q.Get("encryption"), "auto"),
		"type":     defaultStr(q.Get("type"), "tcp"),
		"host":     q.Get("host"),
		"path":     q.Get("path"),
		"tls":      q.Get("security"),
		"sni":      q.Get("sni"),
		"fp":       q.Get("fp"),
		"alpn":     q.Get("alpn"),
	}
	if params["uuid"] == "" {
		return model.Node{}, fmt.Errorf("vmess missing uuid")
	}
	return model.Node{
		Name:     strings.TrimSpace(name),
		Protocol: model.ProtoVMess,
		Server:   host,
		Port:     port,
		Params:   params,
	}, nil
}

func parseTrojan(raw string) (model.Node, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return model.Node{}, err
	}
	host, port, err := splitHostPort(u.Host, 443)
	if err != nil {
		return model.Node{}, err
	}
	q := u.Query()
	name, _ := url.QueryUnescape(u.Fragment)
	pass := u.User.Username()
	if pass == "" {
		return model.Node{}, fmt.Errorf("trojan missing password")
	}
	params := map[string]string{
		"password":      pass,
		"security":      defaultStr(q.Get("security"), "tls"),
		"type":          defaultStr(q.Get("type"), "tcp"),
		"sni":           firstNonEmpty(q.Get("sni"), q.Get("peer")),
		"fp":            q.Get("fp"),
		"alpn":          q.Get("alpn"),
		"host":          q.Get("host"),
		"path":          q.Get("path"),
		"serviceName":   q.Get("serviceName"),
		"allowInsecure": firstNonEmpty(q.Get("allowInsecure"), q.Get("insecure")),
	}
	return model.Node{
		Name:     strings.TrimSpace(name),
		Protocol: model.ProtoTrojan,
		Server:   host,
		Port:     port,
		Params:   params,
	}, nil
}

func parseShadowsocks(raw string) (model.Node, error) {
	// Handles both SIP002 (ss://base64(method:pass)@host:port?plugin=...#name or ss://method:pass@host:port#name)
	// and legacy (ss://base64(method:pass@host:port)#name).
	rest := raw[5:] // strip "ss://"
	name := ""
	if hashIdx := strings.Index(rest, "#"); hashIdx >= 0 {
		name, _ = url.QueryUnescape(rest[hashIdx+1:])
		rest = rest[:hashIdx]
	}

	var pluginStr string
	if qIdx := strings.Index(rest, "?"); qIdx >= 0 {
		q, _ := url.ParseQuery(rest[qIdx+1:])
		pluginStr = q.Get("plugin")
		rest = rest[:qIdx]
	}

	var method, password, hostPort string
	if atIdx := strings.LastIndex(rest, "@"); atIdx >= 0 {
		userPart := rest[:atIdx]
		hostPort = rest[atIdx+1:]
		if strings.Contains(userPart, ":") {
			uUnesc, _ := url.QueryUnescape(userPart)
			parts := strings.SplitN(uUnesc, ":", 2)
			method, password = parts[0], parts[1]
		} else {
			dec, err := decodeBase64Flexible(userPart)
			if err != nil {
				return model.Node{}, fmt.Errorf("ss invalid userinfo base64: %w", err)
			}
			parts := strings.SplitN(dec, ":", 2)
			if len(parts) != 2 {
				return model.Node{}, fmt.Errorf("ss invalid userinfo")
			}
			method, password = parts[0], parts[1]
		}
	} else {
		dec, err := decodeBase64Flexible(rest)
		if err != nil {
			return model.Node{}, fmt.Errorf("ss invalid legacy base64: %w", err)
		}
		atIdx := strings.LastIndex(dec, "@")
		if atIdx < 0 {
			return model.Node{}, fmt.Errorf("ss invalid legacy format")
		}
		parts := strings.SplitN(dec[:atIdx], ":", 2)
		if len(parts) != 2 {
			return model.Node{}, fmt.Errorf("ss invalid legacy credentials")
		}
		method, password = parts[0], parts[1]
		hostPort = dec[atIdx+1:]
	}

	host, port, err := splitHostPort(hostPort, 8388)
	if err != nil {
		return model.Node{}, err
	}
	params := map[string]string{
		"method":   strings.TrimSpace(method),
		"password": password,
		"plugin":   pluginStr,
	}
	return model.Node{
		Name:     strings.TrimSpace(name),
		Protocol: model.ProtoSS,
		Server:   host,
		Port:     port,
		Params:   params,
	}, nil
}

func parseHysteria2(raw string) (model.Node, error) {
	norm := raw
	if strings.HasPrefix(strings.ToLower(norm), "hy2://") {
		norm = "hysteria2://" + norm[6:]
	}
	u, err := url.Parse(norm)
	if err != nil {
		return model.Node{}, err
	}
	host, port, err := splitHostPort(u.Host, 443)
	if err != nil {
		return model.Node{}, err
	}
	q := u.Query()
	name, _ := url.QueryUnescape(u.Fragment)
	pass := u.User.Username()
	if p, ok := u.User.Password(); ok && p != "" {
		pass = pass + ":" + p
	}
	params := map[string]string{
		"password":      pass,
		"sni":           firstNonEmpty(q.Get("sni"), q.Get("peer")),
		"obfs":          q.Get("obfs"),
		"obfsPassword":  q.Get("obfs-password"),
		"allowInsecure": firstNonEmpty(q.Get("insecure"), q.Get("allowInsecure")),
		"mport":         q.Get("mport"),
	}
	return model.Node{
		Name:     strings.TrimSpace(name),
		Protocol: model.ProtoHysteria2,
		Server:   host,
		Port:     port,
		Params:   params,
	}, nil
}

func parseTUIC(raw string) (model.Node, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return model.Node{}, err
	}
	host, port, err := splitHostPort(u.Host, 443)
	if err != nil {
		return model.Node{}, err
	}
	q := u.Query()
	name, _ := url.QueryUnescape(u.Fragment)
	pass, _ := u.User.Password()
	params := map[string]string{
		"uuid":               u.User.Username(),
		"password":           pass,
		"sni":                q.Get("sni"),
		"alpn":               q.Get("alpn"),
		"congestionControl":  defaultStr(q.Get("congestion_control"), "bbr"),
		"udpRelayMode":       defaultStr(q.Get("udp_relay_mode"), "native"),
		"allowInsecure":      firstNonEmpty(q.Get("allow_insecure"), q.Get("insecure")),
	}
	return model.Node{
		Name:     strings.TrimSpace(name),
		Protocol: model.ProtoTUIC,
		Server:   host,
		Port:     port,
		Params:   params,
	}, nil
}

func parseSocks(raw string) (model.Node, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return model.Node{}, err
	}
	host, port, err := splitHostPort(u.Host, 1080)
	if err != nil {
		return model.Node{}, err
	}
	name, _ := url.QueryUnescape(u.Fragment)
	user := u.User.Username()
	pass, _ := u.User.Password()
	// v2rayNG sometimes base64-encodes user:pass in socks://base64@host:port
	if user != "" && pass == "" {
		if dec, decErr := decodeBase64Flexible(user); decErr == nil && strings.Contains(dec, ":") {
			parts := strings.SplitN(dec, ":", 2)
			user, pass = parts[0], parts[1]
		}
	}
	return model.Node{
		Name:     strings.TrimSpace(name),
		Protocol: model.ProtoSocks,
		Server:   host,
		Port:     port,
		Params: map[string]string{
			"username": user,
			"password": pass,
		},
	}, nil
}

func parseHTTPProxy(raw string, tls bool) (model.Node, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return model.Node{}, err
	}
	defPort := 80
	if tls {
		defPort = 443
	}
	host, port, err := splitHostPort(u.Host, defPort)
	if err != nil {
		return model.Node{}, err
	}
	name, _ := url.QueryUnescape(u.Fragment)
	pass, _ := u.User.Password()
	params := map[string]string{
		"username": u.User.Username(),
		"password": pass,
	}
	if tls {
		params["tls"] = "1"
	}
	return model.Node{
		Name:     strings.TrimSpace(name),
		Protocol: model.ProtoHTTP,
		Server:   host,
		Port:     port,
		Params:   params,
	}, nil
}

// RenameURI returns a share URI with an updated remark/fragment for v2rayNG subscription export.
func RenameURI(n model.Node, newName string) string {
	raw := strings.TrimSpace(n.RawURI)
	if raw == "" {
		return ""
	}
	if n.Protocol == model.ProtoVMess && strings.HasPrefix(strings.ToLower(raw), "vmess://") {
		body := raw[8:]
		if dec, err := decodeBase64Flexible(body); err == nil && strings.HasPrefix(strings.TrimSpace(dec), "{") {
			var m map[string]any
			if json.Unmarshal([]byte(dec), &m) == nil {
				m["ps"] = newName
				if out, err := json.Marshal(m); err == nil {
					return "vmess://" + base64.StdEncoding.EncodeToString(out)
				}
			}
		}
	}
	base := raw
	if idx := strings.Index(base, "#"); idx >= 0 {
		base = base[:idx]
	}
	return base + "#" + url.PathEscape(newName)
}

func splitHostPort(hostPort string, defaultPort int) (string, int, error) {
	hostPort = strings.TrimSpace(hostPort)
	if hostPort == "" {
		return "", 0, fmt.Errorf("empty host")
	}
	h, pStr, err := net.SplitHostPort(hostPort)
	if err != nil {
		// Might not include a port
		h = strings.Trim(hostPort, "[]")
		return h, defaultPort, nil
	}
	p, err := strconv.Atoi(pStr)
	if err != nil || p <= 0 || p > 65535 {
		return "", 0, fmt.Errorf("invalid port: %s", pStr)
	}
	return h, p, nil
}

func decodeBase64Flexible(s string) (string, error) {
	clean := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	if clean == "" {
		return "", fmt.Errorf("empty base64")
	}
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		if b, err := enc.DecodeString(clean); err == nil {
			return string(b), nil
		}
	}
	// Pad and retry
	if pad := len(clean) % 4; pad != 0 {
		padded := clean + strings.Repeat("=", 4-pad)
		if b, err := base64.StdEncoding.DecodeString(padded); err == nil {
			return string(b), nil
		}
		if b, err := base64.URLEncoding.DecodeString(padded); err == nil {
			return string(b), nil
		}
	}
	return "", fmt.Errorf("base64 decode failed")
}

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func anyToInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		i, _ := strconv.Atoi(strings.TrimSpace(x))
		return i
	default:
		return 0
	}
}

func anyToBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "1" || s == "true" || s == "yes"
	default:
		return false
	}
}
