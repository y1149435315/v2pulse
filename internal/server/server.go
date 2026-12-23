package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"v2pulse/internal/model"
	"v2pulse/internal/monitor"
	"v2pulse/internal/parser"
)

type Server struct {
	engine *monitor.Engine
	webFS  fs.FS
	mux    *http.ServeMux
}

func New(engine *monitor.Engine, webFS fs.FS) *Server {
	s := &Server{
		engine: engine,
		webFS:  webFS,
		mux:    http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) routes() {
	s.mux.HandleFunc("/api/snapshot", s.handleSnapshot)
	s.mux.HandleFunc("/api/events", s.handleSSE)
	s.mux.HandleFunc("/api/subscriptions", s.handleSubscriptions)
	s.mux.HandleFunc("/api/subscriptions/", s.handleSubscriptionAction)
	s.mux.HandleFunc("/api/nodes/", s.handleNodeAction)
	s.mux.HandleFunc("/api/countries/", s.handleCountryAction)
	s.mux.HandleFunc("/api/probe/latency", s.handleProbeLatency)
	s.mux.HandleFunc("/api/probe/quality", s.handleProbeQuality)
	s.mux.HandleFunc("/api/policy", s.handlePolicy)
	s.mux.HandleFunc("/api/settings", s.handleSettings)

	// Multi-client subscription export endpoints:
	// 1. v2rayNG / v2rayN / Shadowrocket / Quantumult X / Karing / NekoBox (Base64 URI)
	s.mux.HandleFunc("/sub/gateway", s.handleSubGateway)
	s.mux.HandleFunc("/sub/all", s.handleSubNodes)
	s.mux.HandleFunc("/sub/country/", s.handleSubCountry)

	// 2. Clash / Mihomo / FlClash / ClashMetaForAndroid / Clash Verge Rev (YAML)
	s.mux.HandleFunc("/sub/clash/gateway", s.handleSubClashGateway)
	s.mux.HandleFunc("/sub/clash/all", s.handleSubClashAll)
	s.mux.HandleFunc("/sub/clash/country/", s.handleSubClashCountry)

	// 3. sing-box / NekoBox / Hiddify / SFI (JSON)
	s.mux.HandleFunc("/sub/singbox/gateway", s.handleSubSingBoxGateway)
	s.mux.HandleFunc("/sub/singbox/all", s.handleSubSingBoxAll)
	s.mux.HandleFunc("/sub/singbox/country/", s.handleSubSingBoxCountry)

	// 4. Surge / Surfboard / Loon ([Proxy] format)
	s.mux.HandleFunc("/sub/surge/gateway", s.handleSubSurgeGateway)
	s.mux.HandleFunc("/sub/surge/all", s.handleSubSurgeAll)

	if s.webFS != nil {
		fileServer := http.FileServer(http.FS(s.webFS))
		s.mux.Handle("/", fileServer)
	}
}

func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, s.engine.Snapshot())
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	send := func() bool {
		b, err := json.Marshal(s.engine.Snapshot())
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !send() {
		return
	}

	ch := s.engine.Subscribe()
	defer s.engine.Unsubscribe(ch)

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			if !send() {
				return
			}
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleSubscriptions(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.engine.Snapshot().Subscriptions)
	case http.MethodPost:
		var req struct {
			Name    string `json:"name"`
			URL     string `json:"url"`
			RawText string `json:"rawText"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "无效的 JSON 请求")
			return
		}
		sub, count, err := s.engine.AddSubscription(req.Name, req.URL, req.RawText)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"subscription": sub,
			"imported":     count,
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleSubscriptionAction(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/subscriptions/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeErr(w, http.StatusBadRequest, "missing subscription id")
		return
	}
	subID := parts[0]

	if len(parts) == 1 && r.Method == http.MethodDelete {
		if err := s.engine.DeleteSubscription(subID); err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	if len(parts) == 2 && parts[1] == "refresh" && r.Method == http.MethodPost {
		count, err := s.engine.RefreshSubscription(subID)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "imported": count})
		return
	}

	writeErr(w, http.StatusNotFound, "unknown endpoint")
}

func (s *Server) handleNodeAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/nodes/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) != 2 {
		writeErr(w, http.StatusBadRequest, "invalid path")
		return
	}
	nodeID, action := parts[0], parts[1]

	switch action {
	case "switch":
		n, err := s.engine.SwitchNode(nodeID, true)
		if err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "activeNode": n})
	case "latency":
		go s.engine.ProbeLatencyFiltered("", nodeID)
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
	case "quality":
		go s.engine.ProbeQuality("", nodeID, true)
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
	default:
		writeErr(w, http.StatusNotFound, "unknown node action")
	}
}

func (s *Server) handleCountryAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/countries/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) != 2 {
		writeErr(w, http.StatusBadRequest, "invalid path")
		return
	}
	code, action := parts[0], parts[1]

	switch action {
	case "switch":
		var req struct {
			Strategy   string `json:"strategy"`
			EnableAuto bool   `json:"enableAuto"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		n, err := s.engine.SwitchCountryBest(code, req.Strategy, req.EnableAuto)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "activeNode": n})
	case "latency":
		go s.engine.ProbeLatencyFiltered(code, "")
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
	case "quality":
		go s.engine.ProbeQuality(code, "", false)
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
	default:
		writeErr(w, http.StatusNotFound, "unknown country action")
	}
}

func (s *Server) handleProbeLatency(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Country string `json:"country"`
		NodeID  string `json:"nodeId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	go s.engine.ProbeLatencyFiltered(req.Country, req.NodeID)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *Server) handleProbeQuality(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Country string `json:"country"`
		NodeID  string `json:"nodeId"`
		Force   bool   `json:"force"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	go s.engine.ProbeQuality(req.Country, req.NodeID, req.Force)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *Server) handlePolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var p model.RoutingPolicy
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	updated := s.engine.UpdatePolicy(p)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var cfg model.AppConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	updated, err := s.engine.UpdateSettings(cfg)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// handleSubGateway serves a ready-to-import v2rayNG subscription pointing to V2Pulse's local SOCKS5 gateway:
// 1 global active gateway + 1 auto-best virtual gateway per country group.
func (s *Server) handleSubGateway(w http.ResponseWriter, r *http.Request) {
	snap := s.engine.Snapshot()
	host := "127.0.0.1"
	port := "18080"
	if h, p, err := net.SplitHostPort(snap.Status.SocksAddr); err == nil {
		if h != "" && h != "0.0.0.0" && h != "::" {
			host = h
		}
		port = p
	}
	if reqHost, _, err := net.SplitHostPort(r.Host); err == nil && reqHost != "" && reqHost != "127.0.0.1" && reqHost != "localhost" {
		host = reqHost
	}

	lines := []string{
		fmt.Sprintf("socks://%s:%s#%s", host, port, url.PathEscape("⚡ V2Pulse 智能网关（随面板实时切换）")),
	}
	for _, c := range snap.Countries {
		if c.Code == "UN" {
			continue
		}
		creds := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("country-%s:v2p", c.Code)))
		label := fmt.Sprintf("%s %s · 自动优选", c.Flag, c.Name)
		lines = append(lines, fmt.Sprintf("socks://%s@%s:%s#%s", creds, host, port, url.PathEscape(label)))
	}

	writeSubscriptionText(w, r, lines)
}

func (s *Server) handleSubNodes(w http.ResponseWriter, r *http.Request) {
	s.serveFilteredNodesSub(w, r, "")
}

func (s *Server) handleSubCountry(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(strings.Trim(strings.TrimPrefix(r.URL.Path, "/sub/country/"), "/"))
	s.serveFilteredNodesSub(w, r, code)
}

func (s *Server) serveFilteredNodesSub(w http.ResponseWriter, r *http.Request, countryCode string) {
	snap := s.engine.Snapshot()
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
		return filtered[i].CompositeScore > filtered[j].CompositeScore
	})

	lines := make([]string, 0, len(filtered))
	for _, n := range filtered {
		tagParts := []string{}
		if n.Quality != nil && n.Quality.Error == "" {
			tagParts = append(tagParts, fmt.Sprintf("%d分·%s", n.Quality.Score, n.Quality.IPTypeLabel))
		}
		if n.LatencyMs > 0 {
			tagParts = append(tagParts, fmt.Sprintf("%dms", n.LatencyMs))
		}
		displayName := n.Name
		if len(tagParts) > 0 {
			displayName = fmt.Sprintf("%s [%s] %s", n.CountryFlag, strings.Join(tagParts, "|"), stripLeadingFlag(n.Name))
		}
		if uri := parser.RenameURI(n, displayName); uri != "" {
			lines = append(lines, uri)
		}
	}

	writeSubscriptionText(w, r, lines)
}

func stripLeadingFlag(name string) string {
	runes := []rune(strings.TrimSpace(name))
	if len(runes) >= 2 && runes[0] >= 0x1F1E6 && runes[0] <= 0x1F1FF && runes[1] >= 0x1F1E6 && runes[1] <= 0x1F1FF {
		return strings.TrimSpace(string(runes[2:]))
	}
	return strings.TrimSpace(name)
}

func writeSubscriptionText(w http.ResponseWriter, r *http.Request, lines []string) {
	raw := strings.Join(lines, "\n")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Profile-Update-Interval", "1")
	if r.URL.Query().Get("raw") == "1" {
		_, _ = w.Write([]byte(raw))
		return
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(raw))
	_, _ = w.Write([]byte(encoded))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
