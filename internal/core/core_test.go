package core

import (
	"encoding/json"
	"testing"

	"v2pulse/internal/parser"
)

func TestGenerateXrayAndSingBoxConfigs(t *testing.T) {
	raw := `
vless://aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee@jp.example.com:443?flow=none&security=reality&sni=www.apple.com&fp=none&pbk=abc&sid=01&type=tcp#JP
trojan://pass123@hk.example.com:443?sni=hk.example.com&type=ws&path=/t#HK
hy2://secret@us.example.com:8443?sni=us.example.com#US
`
	nodes, _ := parser.ParseSubscription(raw, "s1", "Test")
	if len(nodes) != 3 {
		t.Fatalf("expected 3 nodes, got %d", len(nodes))
	}

	// Xray supports VLESS + Trojan (2), skips Hysteria2
	xrayBytes, xrayTags, err := GenerateXrayConfig(nodes, 10818)
	if err != nil {
		t.Fatalf("GenerateXrayConfig error: %v", err)
	}
	if len(xrayTags) != 2 {
		t.Fatalf("expected 2 xray tags, got %d", len(xrayTags))
	}
	var xrayObj map[string]any
	if err := json.Unmarshal(xrayBytes, &xrayObj); err != nil {
		t.Fatalf("invalid xray json: %v", err)
	}

	// sing-box supports all 3 (VLESS + Trojan + Hysteria2)
	sbBytes, sbTags, err := GenerateSingBoxConfig(nodes, 10818)
	if err != nil {
		t.Fatalf("GenerateSingBoxConfig error: %v", err)
	}
	if len(sbTags) != 3 {
		t.Fatalf("expected 3 sing-box tags, got %d", len(sbTags))
	}
	var sbObj map[string]any
	if err := json.Unmarshal(sbBytes, &sbObj); err != nil {
		t.Fatalf("invalid sing-box json: %v", err)
	}
}
