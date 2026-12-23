package parser

import (
	"encoding/base64"
	"strings"
	"testing"

	"v2pulse/internal/model"
)

func TestParseSubscriptionAllProtocols(t *testing.T) {
	vmessJSON := `{"v":"2","ps":"🇺🇸 洛杉矶 GIA 01","add":"us.example.com","port":"443","id":"11111111-2222-3333-4444-555555555555","aid":"0","scy":"auto","net":"ws","type":"none","host":"ws.example.com","path":"/ws","tls":"tls","sni":"ws.example.com"}`
	vmessURI := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON))
	ssCreds := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:secretpass"))

	lines := []string{
		"vless://aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee@jp.example.com:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.microsoft.com&fp=chrome&pbk=pubkey123&sid=abcd&type=tcp#%F0%9F%87%AF%F0%9F%87%B5%20Tokyo%20NTT",
		vmessURI,
		"trojan://mypass@hk.example.com:443?sni=hk.example.com&type=grpc&serviceName=tr#%E9%A6%99%E6%B8%AF%20HKT",
		"ss://" + ssCreds + "@sg.example.com:8388#Singapore%2001",
		"hy2://hy2pass@uk.example.com:8443?sni=uk.example.com&insecure=1#%E8%8B%B1%E5%9B%BD%20London",
		"vless://11111111-1111-1111-1111-111111111111@127.0.0.1:443#%E5%89%A9%E4%BD%99%E6%B5%81%E9%87%8F%EF%BC%9A50GB",
	}

	b64Sub := base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n")))
	nodes, skipped := ParseSubscription(b64Sub, "sub_1", "TestSub")

	if skipped != 1 {
		t.Fatalf("expected 1 skipped info node, got %d", skipped)
	}
	if len(nodes) != 5 {
		t.Fatalf("expected 5 parsed nodes, got %d", len(nodes))
	}

	// Verify VLESS Reality + JP flag
	if nodes[0].Protocol != model.ProtoVLESS || nodes[0].CountryCode != "JP" || nodes[0].Params["pbk"] != "pubkey123" {
		t.Errorf("unexpected VLESS node: %+v", nodes[0])
	}
	// Verify VMess + US flag
	if nodes[1].Protocol != model.ProtoVMess || nodes[1].CountryCode != "US" || nodes[1].Params["path"] != "/ws" {
		t.Errorf("unexpected VMess node: %+v", nodes[1])
	}
	// Verify Trojan + HK Chinese keyword
	if nodes[2].Protocol != model.ProtoTrojan || nodes[2].CountryCode != "HK" || nodes[2].Params["serviceName"] != "tr" {
		t.Errorf("unexpected Trojan node: %+v", nodes[2])
	}
	// Verify Shadowsocks + SG English keyword
	if nodes[3].Protocol != model.ProtoSS || nodes[3].CountryCode != "SG" || nodes[3].Params["method"] != "aes-256-gcm" {
		t.Errorf("unexpected SS node: %+v", nodes[3])
	}
	// Verify Hysteria2 + GB
	if nodes[4].Protocol != model.ProtoHysteria2 || nodes[4].CountryCode != "GB" || nodes[4].Port != 8443 {
		t.Errorf("unexpected HY2 node: %+v", nodes[4])
	}

	// Verify RenameURI for VMess & VLESS
	renamedVless := RenameURI(nodes[0], "🇯🇵 [95分|50ms] Tokyo")
	if !strings.Contains(renamedVless, "#") {
		t.Errorf("expected fragment in renamed VLESS: %s", renamedVless)
	}
	renamedVmess := RenameURI(nodes[1], "🇺🇸 [90分|140ms] LA")
	if !strings.HasPrefix(renamedVmess, "vmess://") {
		t.Errorf("expected vmess:// prefix: %s", renamedVmess)
	}
	reparsed, err := ParseURI(renamedVmess)
	if err != nil || reparsed.Name != "🇺🇸 [90分|140ms] LA" {
		t.Errorf("renamed vmess failed reparse: err=%v name=%q", err, reparsed.Name)
	}
}

func TestParseClashYAMLBlockAndFlow(t *testing.T) {
	clashYAML := `
mixed-port: 7890
proxies:
  - name: "🇯🇵 Tokyo Reality"
    type: vless
    server: jp.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    tls: true
    network: tcp
    servername: www.apple.com
    client-fingerprint: chrome
    reality-opts:
      public-key: mypbk123
      short-id: abcd
  - {name: "🇺🇸 LA WS", type: vmess, server: us.example.com, port: 443, uuid: 22222222-3333-4444-5555-666666666666, alterId: 0, cipher: auto, tls: true, network: ws, ws-opts: {path: "/ws", headers: {Host: "cdn.example.com"}}}
  - {name: "🇭🇰 HK HY2", type: hysteria2, server: hk.example.com, port: 8443, password: "secret", sni: "hk.example.com", skip-cert-verify: true}
  - {name: "剩余流量：120GB", type: ss, server: 127.0.0.1, port: 80, cipher: aes-128-gcm, password: x}
proxy-groups:
  - name: Proxy
    type: select
`
	nodes, skipped := ParseSubscription(clashYAML, "sub_clash", "ClashSub")
	if skipped != 1 {
		t.Fatalf("expected 1 skipped info node, got %d", skipped)
	}
	if len(nodes) != 3 {
		t.Fatalf("expected 3 Clash nodes, got %d", len(nodes))
	}
	if nodes[0].Protocol != model.ProtoVLESS || nodes[0].Params["security"] != "reality" || nodes[0].Params["pbk"] != "mypbk123" || nodes[0].CountryCode != "JP" {
		t.Errorf("unexpected Clash VLESS node: %+v", nodes[0])
	}
	if nodes[1].Protocol != model.ProtoVMess || nodes[1].Params["path"] != "/ws" || nodes[1].Params["host"] != "cdn.example.com" || nodes[1].CountryCode != "US" {
		t.Errorf("unexpected Clash VMess flow node: %+v", nodes[1])
	}
	if nodes[2].Protocol != model.ProtoHysteria2 || nodes[2].Params["allowInsecure"] != "1" || nodes[2].CountryCode != "HK" {
		t.Errorf("unexpected Clash Hysteria2 node: %+v", nodes[2])
	}
	// Synthesized RawURI must be re-parseable as standard v2rayNG URI
	for _, n := range nodes {
		if _, err := ParseURI(n.RawURI); err != nil {
			t.Errorf("synthesized RawURI invalid for %s (%s): %v", n.Name, n.RawURI, err)
		}
	}
}

func TestParseSingBoxJSONAndSurge(t *testing.T) {
	sbJSON := `{
		"outbounds": [
			{"type": "selector", "tag": "proxy", "outbounds": ["🇸🇬 SG 01"]},
			{"type": "trojan", "tag": "🇸🇬 SG 01", "server": "sg.example.com", "server_port": 443, "password": "pw", "tls": {"enabled": true, "server_name": "sg.example.com"}},
			{"type": "direct", "tag": "direct"}
		]
	}`
	sbNodes, _ := ParseSubscription(sbJSON, "sub_sb", "SingBox")
	if len(sbNodes) != 1 || sbNodes[0].Protocol != model.ProtoTrojan || sbNodes[0].CountryCode != "SG" {
		t.Fatalf("unexpected sing-box parsed nodes: %+v", sbNodes)
	}

	surgeCfg := `
[Proxy]
🇯🇵 JP Trojan = trojan, jp.example.com, 443, password=abc, sni=jp.example.com
🇺🇸 US SS = ss, us.example.com, 8388, encrypt-method=aes-256-gcm, password=xyz
[Proxy Group]
Proxy = select, 🇯🇵 JP Trojan
`
	surgeNodes, _ := ParseSubscription(surgeCfg, "sub_surge", "Surge")
	if len(surgeNodes) != 2 || surgeNodes[0].CountryCode != "JP" || surgeNodes[1].Protocol != model.ProtoSS {
		t.Fatalf("unexpected Surge parsed nodes: %+v", surgeNodes)
	}
}

