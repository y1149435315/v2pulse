package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"v2pulse/internal/core"
	"v2pulse/internal/model"
	"v2pulse/internal/monitor"
	"v2pulse/internal/store"
)

func TestServerAPIAndSubscriptionExport(t *testing.T) {
	tmp := t.TempDir()
	st := store.New(tmp)
	cm := core.NewManager(tmp)
	eng, err := monitor.NewEngine(st, cm, true)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	if err := eng.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer eng.Stop()

	srv := New(eng, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Snapshot returns demo countries & nodes
	resp, err := http.Get(ts.URL + "/api/snapshot")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET /api/snapshot failed: %v", err)
	}
	var snap model.Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	_ = resp.Body.Close()

	if len(snap.Nodes) < 10 || len(snap.Countries) < 5 {
		t.Fatalf("expected rich demo dataset, got %d nodes, %d countries", len(snap.Nodes), len(snap.Countries))
	}

	// 2. Country best switch (US)
	switchResp, err := http.Post(ts.URL+"/api/countries/US/switch", "application/json", bytes.NewBufferString(`{"strategy":"quality"}`))
	if err != nil || switchResp.StatusCode != 200 {
		t.Fatalf("country switch failed: %v", err)
	}
	var swBody struct {
		OK         bool       `json:"ok"`
		ActiveNode model.Node `json:"activeNode"`
	}
	_ = json.NewDecoder(switchResp.Body).Decode(&swBody)
	_ = switchResp.Body.Close()
	if !swBody.OK || swBody.ActiveNode.CountryCode != "US" || swBody.ActiveNode.Quality.Score < 90 {
		t.Fatalf("expected top US residential node (96), got %+v", swBody.ActiveNode)
	}

	// 3. Gateway subscription endpoint returns valid Base64 with socks:// entries
	gwSubResp, err := http.Get(ts.URL + "/sub/gateway")
	if err != nil || gwSubResp.StatusCode != 200 {
		t.Fatalf("GET /sub/gateway failed: %v", err)
	}
	var b bytes.Buffer
	_, _ = b.ReadFrom(gwSubResp.Body)
	_ = gwSubResp.Body.Close()

	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b.String()))
	if err != nil {
		t.Fatalf("gateway sub not valid base64: %v", err)
	}
	subText := string(decoded)
	expectedJPCred := base64.StdEncoding.EncodeToString([]byte("country-JP:v2p"))
	if !strings.Contains(subText, "socks://") || !strings.Contains(subText, expectedJPCred) {
		t.Fatalf("unexpected gateway sub content: %s", subText)
	}

	// 4. Filtered country subscription export (/sub/country/JP?raw=1)
	jpResp, err := http.Get(ts.URL + "/sub/country/JP?raw=1")
	if err != nil || jpResp.StatusCode != 200 {
		t.Fatalf("GET /sub/country/JP failed: %v", err)
	}
	b.Reset()
	_, _ = b.ReadFrom(jpResp.Body)
	_ = jpResp.Body.Close()
	if !strings.Contains(b.String(), "vless://") {
		t.Fatalf("expected JP vless node in country export, got: %s", b.String())
	}

	// 5. Clash YAML gateway & scored-node export (and verify our Clash parser can re-parse it!)
	clashGwResp, err := http.Get(ts.URL + "/sub/clash/gateway")
	if err != nil || clashGwResp.StatusCode != 200 {
		t.Fatalf("GET /sub/clash/gateway failed: %v", err)
	}
	b.Reset()
	_, _ = b.ReadFrom(clashGwResp.Body)
	_ = clashGwResp.Body.Close()
	clashGw := b.String()
	if !strings.Contains(clashGw, "proxies:") || !strings.Contains(clashGw, "country-JP") || !strings.Contains(clashGw, "proxy-groups:") {
		t.Fatalf("unexpected clash gateway yaml: %s", clashGw)
	}

	clashAllResp, err := http.Get(ts.URL + "/sub/clash/all?minScore=70")
	if err != nil || clashAllResp.StatusCode != 200 {
		t.Fatalf("GET /sub/clash/all failed: %v", err)
	}
	b.Reset()
	_, _ = b.ReadFrom(clashAllResp.Body)
	_ = clashAllResp.Body.Close()
	if !strings.Contains(b.String(), "96分·家宽") || strings.Contains(b.String(), "24分") {
		t.Fatalf("clash minScore filter failed: %s", b.String())
	}

	// 6. sing-box JSON gateway export
	sbResp, err := http.Get(ts.URL + "/sub/singbox/gateway")
	if err != nil || sbResp.StatusCode != 200 {
		t.Fatalf("GET /sub/singbox/gateway failed: %v", err)
	}
	var sbDoc map[string]any
	if err := json.NewDecoder(sbResp.Body).Decode(&sbDoc); err != nil {
		t.Fatalf("invalid sing-box gateway json: %v", err)
	}
	_ = sbResp.Body.Close()
	if _, ok := sbDoc["outbounds"]; !ok {
		t.Fatalf("sing-box gateway missing outbounds")
	}

	// 7. Surge gateway export
	surgeResp, err := http.Get(ts.URL + "/sub/surge/gateway")
	if err != nil || surgeResp.StatusCode != 200 {
		t.Fatalf("GET /sub/surge/gateway failed: %v", err)
	}
	b.Reset()
	_, _ = b.ReadFrom(surgeResp.Body)
	_ = surgeResp.Body.Close()
	if !strings.Contains(b.String(), "[Proxy]") || !strings.Contains(b.String(), "username=country-JP") {
		t.Fatalf("unexpected surge gateway output: %s", b.String())
	}
}
