package core

import (
	"encoding/json"
	"strconv"
	"strings"

	"v2pulse/internal/model"
)

const InternalAuthPass = "v2p"

// GenerateXrayConfig builds a single-inbound password-multiplexed Xray-core config
// so every node is addressable concurrently via socks5://<node.Tag>:v2p@127.0.0.1:<port>.
func GenerateXrayConfig(nodes []model.Node, internalPort int) ([]byte, []string, error) {
	accounts := make([]map[string]string, 0, len(nodes)+1)
	outbounds := make([]map[string]any, 0, len(nodes)+1)
	rules := make([]map[string]any, 0, len(nodes))
	supportedTags := make([]string, 0, len(nodes))

	for _, n := range nodes {
		ob := buildXrayOutbound(n)
		if ob == nil {
			continue
		}
		accounts = append(accounts, map[string]string{
			"user": n.Tag,
			"pass": InternalAuthPass,
		})
		outbounds = append(outbounds, ob)
		rules = append(rules, map[string]any{
			"type":        "field",
			"user":        []string{n.Tag},
			"outboundTag": n.Tag,
		})
		supportedTags = append(supportedTags, n.Tag)
	}

	// Always include a direct fallback outbound & dummy account so Xray starts even with 0 nodes.
	accounts = append(accounts, map[string]string{
		"user": "direct",
		"pass": InternalAuthPass,
	})
	outbounds = append(outbounds, map[string]any{
		"tag":      "direct",
		"protocol": "freedom",
		"settings": map[string]any{},
	})
	rules = append(rules, map[string]any{
		"type":        "field",
		"user":        []string{"direct"},
		"outboundTag": "direct",
	})

	cfg := map[string]any{
		"log": map[string]any{
			"loglevel": "warning",
		},
		"inbounds": []map[string]any{
			{
				"tag":      "mux-socks",
				"listen":   "127.0.0.1",
				"port":     internalPort,
				"protocol": "socks",
				"settings": map[string]any{
					"auth":     "password",
					"accounts": accounts,
					"udp":      true,
				},
			},
		},
		"outbounds": outbounds,
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules":          rules,
		},
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	return data, supportedTags, err
}

func buildXrayOutbound(n model.Node) map[string]any {
	p := n.Params
	switch n.Protocol {
	case model.ProtoVLESS:
		user := map[string]any{
			"id":         p["uuid"],
			"encryption": defaultStr(p["encryption"], "none"),
		}
		if f := strings.TrimSpace(p["flow"]); f != "" && !strings.EqualFold(f, "none") {
			user["flow"] = f
		}
		return map[string]any{
			"tag":      n.Tag,
			"protocol": "vless",
			"settings": map[string]any{
				"vnext": []map[string]any{
					{
						"address": n.Server,
						"port":    n.Port,
						"users":   []map[string]any{user},
					},
				},
			},
			"streamSettings": buildXrayStream(n),
		}

	case model.ProtoVMess:
		aid, _ := strconv.Atoi(p["alterId"])
		return map[string]any{
			"tag":      n.Tag,
			"protocol": "vmess",
			"settings": map[string]any{
				"vnext": []map[string]any{
					{
						"address": n.Server,
						"port":    n.Port,
						"users": []map[string]any{
							{
								"id":       p["uuid"],
								"alterId":  aid,
								"security": defaultStr(p["security"], "auto"),
							},
						},
					},
				},
			},
			"streamSettings": buildXrayStream(n),
		}

	case model.ProtoTrojan:
		return map[string]any{
			"tag":      n.Tag,
			"protocol": "trojan",
			"settings": map[string]any{
				"servers": []map[string]any{
					{
						"address":  n.Server,
						"port":     n.Port,
						"password": p["password"],
					},
				},
			},
			"streamSettings": buildXrayStream(n),
		}

	case model.ProtoSS:
		return map[string]any{
			"tag":      n.Tag,
			"protocol": "shadowsocks",
			"settings": map[string]any{
				"servers": []map[string]any{
					{
						"address":  n.Server,
						"port":     n.Port,
						"method":   p["method"],
						"password": p["password"],
					},
				},
			},
		}

	case model.ProtoSocks:
		srv := map[string]any{
			"address": n.Server,
			"port":    n.Port,
		}
		if p["username"] != "" {
			srv["users"] = []map[string]any{
				{"user": p["username"], "pass": p["password"]},
			}
		}
		return map[string]any{
			"tag":      n.Tag,
			"protocol": "socks",
			"settings": map[string]any{
				"servers": []map[string]any{srv},
			},
		}

	case model.ProtoHTTP:
		srv := map[string]any{
			"address": n.Server,
			"port":    n.Port,
		}
		if p["username"] != "" {
			srv["users"] = []map[string]any{
				{"user": p["username"], "pass": p["password"]},
			}
		}
		return map[string]any{
			"tag":      n.Tag,
			"protocol": "http",
			"settings": map[string]any{
				"servers": []map[string]any{srv},
			},
		}
	default:
		// Hysteria2 / TUIC require sing-box
		return nil
	}
}

func buildXrayStream(n model.Node) map[string]any {
	p := n.Params
	netType := strings.ToLower(defaultStr(p["type"], "tcp"))
	if netType == "h2" {
		netType = "http"
	}

	sec := strings.ToLower(p["security"])
	if n.Protocol == model.ProtoVMess {
		if strings.ToLower(p["tls"]) == "tls" {
			sec = "tls"
		} else {
			sec = "none"
		}
	}
	if n.Protocol == model.ProtoTrojan && sec == "" {
		sec = "tls"
	}
	if sec == "" {
		sec = "none"
	}

	stream := map[string]any{
		"network":  netType,
		"security": sec,
	}

	sni := firstNonEmpty(p["sni"], p["host"], n.Server)
	switch sec {
	case "tls":
		tlsCfg := map[string]any{
			"serverName":    sni,
			"allowInsecure": isTruthy(p["allowInsecure"]),
		}
		if p["fp"] != "" {
			tlsCfg["fingerprint"] = p["fp"]
		}
		if p["alpn"] != "" {
			tlsCfg["alpn"] = splitCSV(p["alpn"])
		}
		stream["tlsSettings"] = tlsCfg
	case "reality":
		stream["realitySettings"] = map[string]any{
			"serverName":  sni,
			"fingerprint": defaultStr(p["fp"], "chrome"),
			"publicKey":   p["pbk"],
			"shortId":     p["sid"],
			"spiderX":     defaultStr(p["spx"], "/"),
		}
	}

	switch netType {
	case "ws":
		ws := map[string]any{
			"path": defaultStr(p["path"], "/"),
		}
		if p["host"] != "" {
			ws["headers"] = map[string]string{"Host": p["host"]}
		}
		stream["wsSettings"] = ws
	case "grpc":
		stream["grpcSettings"] = map[string]any{
			"serviceName": firstNonEmpty(p["serviceName"], p["path"]),
			"multiMode":   p["mode"] == "multi",
		}
	case "http":
		h2 := map[string]any{
			"path": defaultStr(p["path"], "/"),
		}
		if p["host"] != "" {
			h2["host"] = splitCSV(p["host"])
		}
		stream["httpSettings"] = h2
	case "httpupgrade":
		hu := map[string]any{
			"path": defaultStr(p["path"], "/"),
		}
		if p["host"] != "" {
			hu["host"] = p["host"]
		}
		stream["httpupgradeSettings"] = hu
	case "xhttp", "splithttp":
		stream["network"] = "xhttp"
		xh := map[string]any{
			"path": defaultStr(p["path"], "/"),
		}
		if p["host"] != "" {
			xh["host"] = p["host"]
		}
		if p["mode"] != "" {
			xh["mode"] = p["mode"]
		}
		stream["xhttpSettings"] = xh
	case "tcp":
		if p["headerType"] == "http" {
			hdr := map[string]any{
				"type": "http",
				"request": map[string]any{
					"path": []string{defaultStr(p["path"], "/")},
				},
			}
			if p["host"] != "" {
				hdr["request"].(map[string]any)["headers"] = map[string][]string{
					"Host": splitCSV(p["host"]),
				}
			}
			stream["tcpSettings"] = map[string]any{"header": hdr}
		}
	}

	return stream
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

func isTruthy(v string) bool {
	s := strings.ToLower(strings.TrimSpace(v))
	return s == "1" || s == "true" || s == "yes"
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	var out []string
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
