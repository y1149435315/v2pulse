package core

import (
	"encoding/json"
	"strconv"
	"strings"

	"v2pulse/internal/model"
)

// GenerateSingBoxConfig builds a single-inbound auth_user-multiplexed sing-box config
// supporting VLESS/REALITY, VMess, Trojan, Shadowsocks, Hysteria2, TUIC, SOCKS, and HTTP.
func GenerateSingBoxConfig(nodes []model.Node, internalPort int) ([]byte, []string, error) {
	users := make([]map[string]string, 0, len(nodes)+1)
	outbounds := make([]map[string]any, 0, len(nodes)+1)
	rules := make([]map[string]any, 0, len(nodes)+1)
	supportedTags := make([]string, 0, len(nodes))

	for _, n := range nodes {
		ob := buildSingBoxOutbound(n)
		if ob == nil {
			continue
		}
		users = append(users, map[string]string{
			"username": n.Tag,
			"password": InternalAuthPass,
		})
		outbounds = append(outbounds, ob)
		rules = append(rules, map[string]any{
			"auth_user": []string{n.Tag},
			"outbound":  n.Tag,
		})
		supportedTags = append(supportedTags, n.Tag)
	}

	users = append(users, map[string]string{
		"username": "direct",
		"password": InternalAuthPass,
	})
	outbounds = append(outbounds, map[string]any{
		"type": "direct",
		"tag":  "direct",
	})
	rules = append(rules, map[string]any{
		"auth_user": []string{"direct"},
		"outbound":  "direct",
	})

	cfg := map[string]any{
		"log": map[string]any{
			"level":     "warn",
			"timestamp": true,
		},
		"inbounds": []map[string]any{
			{
				"type":        "socks",
				"tag":         "mux-socks",
				"listen":      "127.0.0.1",
				"listen_port": internalPort,
				"users":       users,
			},
		},
		"outbounds": outbounds,
		"route": map[string]any{
			"rules": rules,
			"final": "direct",
		},
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	return data, supportedTags, err
}

func buildSingBoxOutbound(n model.Node) map[string]any {
	p := n.Params
	switch n.Protocol {
	case model.ProtoVLESS:
		if strings.TrimSpace(p["uuid"]) == "" {
			return nil
		}
		ob := map[string]any{
			"type":        "vless",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.Port,
			"uuid":        p["uuid"],
		}
		if flow := normalizeSingBoxFlow(p["flow"]); flow != "" {
			ob["flow"] = flow
		}
		if tlsObj := buildSingBoxTLS(n, strings.ToLower(p["security"])); tlsObj != nil {
			ob["tls"] = tlsObj
		}
		if tr := buildSingBoxTransport(n); tr != nil {
			ob["transport"] = tr
		}
		return ob

	case model.ProtoVMess:
		if strings.TrimSpace(p["uuid"]) == "" {
			return nil
		}
		aid, _ := strconv.Atoi(p["alterId"])
		ob := map[string]any{
			"type":        "vmess",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.Port,
			"uuid":        p["uuid"],
			"alter_id":    aid,
			"security":    normalizeVMessSecurity(p["security"]),
		}
		if strings.ToLower(p["tls"]) == "tls" {
			if tlsObj := buildSingBoxTLS(n, "tls"); tlsObj != nil {
				ob["tls"] = tlsObj
			}
		}
		if tr := buildSingBoxTransport(n); tr != nil {
			ob["transport"] = tr
		}
		return ob

	case model.ProtoTrojan:
		if strings.TrimSpace(p["password"]) == "" {
			return nil
		}
		ob := map[string]any{
			"type":        "trojan",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.Port,
			"password":    p["password"],
		}
		sec := strings.ToLower(defaultStr(p["security"], "tls"))
		if tlsObj := buildSingBoxTLS(n, sec); tlsObj != nil {
			ob["tls"] = tlsObj
		}
		if tr := buildSingBoxTransport(n); tr != nil {
			ob["transport"] = tr
		}
		return ob

	case model.ProtoSS:
		if strings.TrimSpace(p["method"]) == "" {
			return nil
		}
		ob := map[string]any{
			"type":        "shadowsocks",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.Port,
			"method":      p["method"],
			"password":    p["password"],
		}
		return ob

	case model.ProtoHysteria2:
		ob := map[string]any{
			"type":        "hysteria2",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.Port,
			"password":    p["password"],
			"tls": map[string]any{
				"enabled":     true,
				"server_name": firstNonEmpty(p["sni"], n.Server),
				"insecure":    isTruthy(p["allowInsecure"]),
			},
		}
		if p["obfs"] != "" && !strings.EqualFold(p["obfs"], "none") {
			ob["obfs"] = map[string]any{
				"type":     p["obfs"],
				"password": p["obfsPassword"],
			}
		}
		return ob

	case model.ProtoTUIC:
		if strings.TrimSpace(p["uuid"]) == "" {
			return nil
		}
		tlsObj := map[string]any{
			"enabled":     true,
			"server_name": firstNonEmpty(p["sni"], n.Server),
			"insecure":    isTruthy(p["allowInsecure"]),
		}
		if p["alpn"] != "" {
			tlsObj["alpn"] = splitCSV(p["alpn"])
		}
		return map[string]any{
			"type":               "tuic",
			"tag":                n.Tag,
			"server":             n.Server,
			"server_port":        n.Port,
			"uuid":               p["uuid"],
			"password":           p["password"],
			"congestion_control": defaultStr(p["congestionControl"], "bbr"),
			"udp_relay_mode":     defaultStr(p["udpRelayMode"], "native"),
			"tls":                tlsObj,
		}

	case model.ProtoSocks:
		ob := map[string]any{
			"type":        "socks",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.Port,
			"version":     "5",
		}
		if p["username"] != "" {
			ob["username"] = p["username"]
			ob["password"] = p["password"]
		}
		return ob

	case model.ProtoHTTP:
		ob := map[string]any{
			"type":        "http",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.Port,
		}
		if p["username"] != "" {
			ob["username"] = p["username"]
			ob["password"] = p["password"]
		}
		if isTruthy(p["tls"]) {
			ob["tls"] = map[string]any{"enabled": true}
		}
		return ob

	default:
		return nil
	}
}

func normalizeSingBoxFlow(flow string) string {
	f := strings.ToLower(strings.TrimSpace(flow))
	switch f {
	case "xtls-rprx-vision", "xtls-rprx-vision-udp443":
		return "xtls-rprx-vision"
	default:
		// Ignore "none" or unsupported legacy xtls flows so sing-box doesn't fatal
		return ""
	}
}

func normalizeVMessSecurity(sec string) string {
	s := strings.ToLower(strings.TrimSpace(sec))
	switch s {
	case "auto", "none", "zero", "aes-128-gcm", "aes-128-cfb", "chacha20-poly1305":
		return s
	default:
		return "auto"
	}
}

func normalizeUTLSFingerprint(fp string) string {
	f := strings.ToLower(strings.TrimSpace(fp))
	switch f {
	case "", "none":
		return ""
	case "random":
		return "randomized"
	case "chrome", "firefox", "edge", "safari", "360", "qq", "ios", "android", "randomized":
		return f
	default:
		return "chrome"
	}
}

func buildSingBoxTLS(n model.Node, sec string) map[string]any {
	p := n.Params
	sni := firstNonEmpty(p["sni"], p["host"], n.Server)
	switch sec {
	case "tls":
		tlsObj := map[string]any{
			"enabled":     true,
			"server_name": sni,
			"insecure":    isTruthy(p["allowInsecure"]),
		}
		if p["alpn"] != "" {
			tlsObj["alpn"] = splitCSV(p["alpn"])
		}
		if fp := normalizeUTLSFingerprint(p["fp"]); fp != "" {
			tlsObj["utls"] = map[string]any{
				"enabled":     true,
				"fingerprint": fp,
			}
		}
		return tlsObj
	case "reality":
		if strings.TrimSpace(p["pbk"]) == "" {
			return nil
		}
		fp := normalizeUTLSFingerprint(p["fp"])
		if fp == "" {
			fp = "chrome"
		}
		return map[string]any{
			"enabled":     true,
			"server_name": sni,
			"utls": map[string]any{
				"enabled":     true,
				"fingerprint": fp,
			},
			"reality": map[string]any{
				"enabled":    true,
				"public_key": p["pbk"],
				"short_id":   p["sid"],
			},
		}
	default:
		return nil
	}
}

func buildSingBoxTransport(n model.Node) map[string]any {
	p := n.Params
	netType := strings.ToLower(defaultStr(p["type"], "tcp"))
	switch netType {
	case "ws":
		tr := map[string]any{
			"type": "ws",
			"path": defaultStr(p["path"], "/"),
		}
		if p["host"] != "" {
			tr["headers"] = map[string]string{"Host": p["host"]}
		}
		return tr
	case "grpc":
		return map[string]any{
			"type":         "grpc",
			"service_name": firstNonEmpty(p["serviceName"], p["path"]),
		}
	case "http", "h2":
		tr := map[string]any{
			"type": "http",
			"path": defaultStr(p["path"], "/"),
		}
		if p["host"] != "" {
			tr["host"] = splitCSV(p["host"])
		}
		return tr
	case "httpupgrade":
		tr := map[string]any{
			"type": "httpupgrade",
			"path": defaultStr(p["path"], "/"),
		}
		if p["host"] != "" {
			tr["host"] = p["host"]
		}
		return tr
	default:
		return nil
	}
}
