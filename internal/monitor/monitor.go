package monitor

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"v2pulse/internal/core"
	"v2pulse/internal/gateway"
	"v2pulse/internal/model"
	"v2pulse/internal/parser"
	"v2pulse/internal/store"
)

const maxHistorySamples = 24

// Engine is the central coordinator for subscriptions, nodes, core lifecycle,
// real-time latency probing, ipx.al quality scoring, country grouping, and switching.
type Engine struct {
	mu            sync.RWMutex
	demoMode      bool
	store         *store.Store
	coreMgr       *core.Manager
	gw            *gateway.Gateway
	cfg           model.AppConfig
	subscriptions []model.Subscription
	nodes         []model.Node
	activeNodeID  string
	qualityCache  map[string]model.IPQuality
	startedAt     time.Time
	lastProbeAt   time.Time

	probingLatency  bool
	probingQuality  bool
	qualityProgress string

	stopCh chan struct{}

	subMu       sync.Mutex
	subscribers map[chan struct{}]struct{}
}

func NewEngine(st *store.Store, coreMgr *core.Manager, demoMode bool) (*Engine, error) {
	persisted, err := st.Load()
	if err != nil {
		return nil, err
	}

	e := &Engine{
		demoMode:      demoMode,
		store:         st,
		coreMgr:       coreMgr,
		cfg:           persisted.Config,
		subscriptions: persisted.Subscriptions,
		nodes:         persisted.Nodes,
		activeNodeID:  persisted.ActiveNodeID,
		qualityCache:  persisted.QualityCache,
		startedAt:     time.Now(),
		stopCh:        make(chan struct{}),
		subscribers:   make(map[chan struct{}]struct{}),
	}

	if demoMode && len(e.nodes) == 0 {
		subs, nodes := buildDemoDataset()
		e.subscriptions = subs
		e.nodes = nodes
		e.activeNodeID = nodes[0].ID
	}

	e.gw = gateway.New(func() string {
		return e.coreMgr.InternalAddr()
	}, e.resolveRoutingHint)

	if e.activeNodeID != "" {
		if n := e.findNodeLocked(e.activeNodeID); n != nil {
			e.gw.SetActiveTag(n.Tag)
		}
	}

	return e, nil
}

func (e *Engine) Start() error {
	e.mu.RLock()
	cfg := e.cfg
	nodes := append([]model.Node(nil), e.nodes...)
	e.mu.RUnlock()

	socksAddr := cfg.SocksAddr
	httpAddr := cfg.HTTPAddr
	if cfg.AllowLAN {
		socksAddr = replaceLoopbackWithAll(socksAddr)
		httpAddr = replaceLoopbackWithAll(httpAddr)
	}

	if err := e.gw.Start(socksAddr, httpAddr); err != nil {
		return err
	}

	if !e.demoMode {
		// Reload core (non-fatal if binary is not installed yet; UI shows install guidance)
		_ = e.coreMgr.Reload(nodes, cfg)
	}

	// Ensure an active node is chosen if nodes exist
	e.mu.Lock()
	if e.activeNodeID == "" && len(e.nodes) > 0 {
		e.activeNodeID = e.nodes[0].ID
		e.gw.SetActiveTag(e.nodes[0].Tag)
	}
	e.mu.Unlock()

	go e.backgroundLoop()
	return nil
}

func (e *Engine) Stop() {
	select {
	case <-e.stopCh:
	default:
		close(e.stopCh)
	}
	e.gw.Stop()
	e.coreMgr.Stop()
	e.persist()
}

func (e *Engine) Config() model.AppConfig {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cfg
}

func (e *Engine) Gateway() *gateway.Gateway {
	return e.gw
}

// Subscribe returns a notification channel signaled whenever state changes (used by SSE).
func (e *Engine) Subscribe() chan struct{} {
	ch := make(chan struct{}, 1)
	e.subMu.Lock()
	e.subscribers[ch] = struct{}{}
	e.subMu.Unlock()
	return ch
}

func (e *Engine) Unsubscribe(ch chan struct{}) {
	e.subMu.Lock()
	delete(e.subscribers, ch)
	e.subMu.Unlock()
}

func (e *Engine) notify() {
	e.subMu.Lock()
	for ch := range e.subscribers {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	e.subMu.Unlock()
}

func (e *Engine) persist() {
	if e.demoMode {
		return
	}
	e.mu.RLock()
	st := store.PersistedState{
		Config:        e.cfg,
		Subscriptions: append([]model.Subscription(nil), e.subscriptions...),
		Nodes:         append([]model.Node(nil), e.nodes...),
		ActiveNodeID:  e.activeNodeID,
		QualityCache:  copyQualityMap(e.qualityCache),
	}
	e.mu.RUnlock()
	_ = e.store.Save(st)
}

// Snapshot returns a full copy of the current runtime state for the API/UI.
func (e *Engine) Snapshot() model.Snapshot {
	e.mu.RLock()
	defer e.mu.RUnlock()

	eng, bin, running, coreErr := e.coreMgr.Status()
	if e.demoMode {
		eng, bin, running, coreErr = "demo", "内置演示模式", true, ""
	}
	activeConns, totalConns, up, down := e.gw.Stats()

	activeName := ""
	activeCountry := ""
	if n := e.findNodeLocked(e.activeNodeID); n != nil {
		activeName = n.Name
		activeCountry = n.CountryFlag + " " + n.CountryName
	}

	nodesCopy := make([]model.Node, len(e.nodes))
	copy(nodesCopy, e.nodes)

	subsCopy := make([]model.Subscription, len(e.subscriptions))
	copy(subsCopy, e.subscriptions)

	return model.Snapshot{
		Status: model.RuntimeStatus{
			DemoMode:          e.demoMode,
			CoreEngine:        eng,
			CoreBinary:        bin,
			CoreRunning:       running,
			CoreError:         coreErr,
			SocksAddr:         e.gw.SocksAddr(),
			HTTPAddr:          e.gw.HTTPAddr(),
			WebAddr:           e.cfg.WebAddr,
			ActiveNodeID:      e.activeNodeID,
			ActiveNodeName:    activeName,
			ActiveCountry:     activeCountry,
			ActiveConnections: activeConns,
			TotalConnections:  totalConns,
			TotalBytesUp:      up,
			TotalBytesDown:    down,
			LastProbeAt:       e.lastProbeAt,
			ProbingLatency:    e.probingLatency,
			ProbingQuality:    e.probingQuality,
			QualityProgress:   e.qualityProgress,
			StartedAt:         e.startedAt,
		},
		Config:        e.cfg,
		Subscriptions: subsCopy,
		Countries:     aggregateCountries(nodesCopy),
		Nodes:         nodesCopy,
	}
}

// AddSubscription adds a subscription URL (or raw node paste when url == "manual://paste") and immediately imports it.
func (e *Engine) AddSubscription(name, subURL, rawText string) (model.Subscription, int, error) {
	name = strings.TrimSpace(name)
	subURL = strings.TrimSpace(subURL)
	rawText = strings.TrimSpace(rawText)

	if subURL == "" && rawText == "" {
		return model.Subscription{}, 0, fmt.Errorf("请提供订阅链接或节点分享文本")
	}
	if name == "" {
		if subURL != "" {
			name = "v2rayNG 订阅"
		} else {
			name = "手动导入节点"
		}
	}

	sub := model.Subscription{
		ID:      "sub_" + randomHex(6),
		Name:    name,
		URL:     subURL,
		Enabled: true,
	}

	var parsed []model.Node
	if rawText != "" {
		parsed, _ = parser.ParseSubscription(rawText, sub.ID, sub.Name)
		if len(parsed) == 0 {
			return model.Subscription{}, 0, fmt.Errorf("未能从输入内容解析出有效节点（支持 vless/vmess/trojan/ss/hy2/tuic/Base64）")
		}
		sub.NodeCount = len(parsed)
		sub.LastUpdatedAt = time.Now()
	} else {
		body, err := fetchSubscriptionURL(subURL)
		if err != nil {
			return model.Subscription{}, 0, fmt.Errorf("拉取订阅失败: %w", err)
		}
		parsed, _ = parser.ParseSubscription(body, sub.ID, sub.Name)
		if len(parsed) == 0 {
			return model.Subscription{}, 0, fmt.Errorf("订阅内容中未解析到有效节点")
		}
		sub.NodeCount = len(parsed)
		sub.LastUpdatedAt = time.Now()
	}

	e.mu.Lock()
	e.subscriptions = append(e.subscriptions, sub)
	e.mergeNodesLocked(sub.ID, parsed)
	if e.activeNodeID == "" && len(e.nodes) > 0 {
		e.activeNodeID = e.nodes[0].ID
		e.gw.SetActiveTag(e.nodes[0].Tag)
	}
	nodesSnapshot := append([]model.Node(nil), e.nodes...)
	cfg := e.cfg
	e.mu.Unlock()

	if !e.demoMode {
		_ = e.coreMgr.Reload(nodesSnapshot, cfg)
	}
	e.persist()
	e.notify()

	// Kick off an immediate latency probe in the background
	go e.ProbeLatencyAll()

	return sub, len(parsed), nil
}

// RefreshSubscription re-fetches a URL-based subscription while preserving node history & quality cache.
func (e *Engine) RefreshSubscription(subID string) (int, error) {
	e.mu.RLock()
	var target *model.Subscription
	for i := range e.subscriptions {
		if e.subscriptions[i].ID == subID {
			cp := e.subscriptions[i]
			target = &cp
			break
		}
	}
	e.mu.RUnlock()

	if target == nil {
		return 0, fmt.Errorf("订阅不存在")
	}
	if target.URL == "" {
		return target.NodeCount, fmt.Errorf("手动导入分组不支持远程刷新")
	}

	body, err := fetchSubscriptionURL(target.URL)
	if err != nil {
		e.mu.Lock()
		for i := range e.subscriptions {
			if e.subscriptions[i].ID == subID {
				e.subscriptions[i].LastError = err.Error()
			}
		}
		e.mu.Unlock()
		e.notify()
		return 0, err
	}

	parsed, _ := parser.ParseSubscription(body, target.ID, target.Name)
	e.mu.Lock()
	for i := range e.subscriptions {
		if e.subscriptions[i].ID == subID {
			e.subscriptions[i].NodeCount = len(parsed)
			e.subscriptions[i].LastUpdatedAt = time.Now()
			e.subscriptions[i].LastError = ""
		}
	}
	e.mergeNodesLocked(subID, parsed)
	nodesSnapshot := append([]model.Node(nil), e.nodes...)
	cfg := e.cfg
	e.mu.Unlock()

	if !e.demoMode {
		_ = e.coreMgr.Reload(nodesSnapshot, cfg)
	}
	e.persist()
	e.notify()
	go e.ProbeLatencyAll()
	return len(parsed), nil
}

// DeleteSubscription removes a subscription and its nodes.
func (e *Engine) DeleteSubscription(subID string) error {
	e.mu.Lock()
	newSubs := make([]model.Subscription, 0, len(e.subscriptions))
	found := false
	for _, s := range e.subscriptions {
		if s.ID == subID {
			found = true
			continue
		}
		newSubs = append(newSubs, s)
	}
	if !found {
		e.mu.Unlock()
		return fmt.Errorf("订阅不存在")
	}
	e.subscriptions = newSubs

	newNodes := make([]model.Node, 0, len(e.nodes))
	for _, n := range e.nodes {
		if n.SubscriptionID != subID {
			newNodes = append(newNodes, n)
		}
	}
	e.nodes = newNodes
	if e.findNodeLocked(e.activeNodeID) == nil {
		if len(e.nodes) > 0 {
			e.activeNodeID = e.nodes[0].ID
			e.gw.SetActiveTag(e.nodes[0].Tag)
		} else {
			e.activeNodeID = ""
			e.gw.SetActiveTag("direct")
		}
	}
	nodesSnapshot := append([]model.Node(nil), e.nodes...)
	cfg := e.cfg
	e.mu.Unlock()

	if !e.demoMode {
		_ = e.coreMgr.Reload(nodesSnapshot, cfg)
	}
	e.persist()
	e.notify()
	return nil
}

func (e *Engine) mergeNodesLocked(subID string, incoming []model.Node) {
	existingByID := make(map[string]model.Node, len(e.nodes))
	kept := make([]model.Node, 0, len(e.nodes))
	for _, n := range e.nodes {
		existingByID[n.ID] = n
		if n.SubscriptionID != subID {
			kept = append(kept, n)
		}
	}

	for _, n := range incoming {
		if old, ok := existingByID[n.ID]; ok {
			// Preserve live telemetry & quality report across refreshes
			n.Status = old.Status
			n.LatencyMs = old.LatencyMs
			n.AvgLatencyMs = old.AvgLatencyMs
			n.JitterMs = old.JitterMs
			n.LossRate = old.LossRate
			n.LastLatencyAt = old.LastLatencyAt
			n.LatencyHistory = old.LatencyHistory
			n.Quality = old.Quality
			if old.CountrySource == "ipx" || old.CountrySource == "fallback-geo" {
				n.CountryCode = old.CountryCode
				n.CountryName = old.CountryName
				n.CountryFlag = old.CountryFlag
				n.CountrySource = old.CountrySource
			}
			n.CompositeScore = model.ComputeCompositeScore(&n)
		}
		kept = append(kept, n)
	}
	e.nodes = kept
}

// SwitchNode immediately switches the local gateway to the given node ID.
func (e *Engine) SwitchNode(nodeID string, pinManual bool) (*model.Node, error) {
	e.mu.Lock()
	n := e.findNodeLocked(nodeID)
	if n == nil {
		e.mu.Unlock()
		return nil, fmt.Errorf("节点不存在")
	}
	e.activeNodeID = n.ID
	if pinManual {
		e.cfg.Policy.Mode = "manual"
	}
	e.gw.SetActiveTag(n.Tag)
	cp := *n
	e.mu.Unlock()

	e.persist()
	e.notify()
	return &cp, nil
}

// SwitchCountryBest switches to the best node within a given country using the active strategy.
func (e *Engine) SwitchCountryBest(countryCode, strategy string, enableAuto bool) (*model.Node, error) {
	cc := strings.ToUpper(strings.TrimSpace(countryCode))
	e.mu.Lock()
	if strategy == "" {
		strategy = e.cfg.Policy.Strategy
	}
	best := e.pickBestNodeLocked(cc, strategy, e.cfg.Policy.MinScore)
	if best == nil {
		e.mu.Unlock()
		return nil, fmt.Errorf("国家 %s 下暂无可用节点", cc)
	}
	e.activeNodeID = best.ID
	e.gw.SetActiveTag(best.Tag)
	if enableAuto {
		e.cfg.Policy.Mode = "auto_country"
		e.cfg.Policy.TargetCountry = cc
		e.cfg.Policy.Strategy = strategy
	}
	cp := *best
	e.mu.Unlock()

	e.persist()
	e.notify()
	return &cp, nil
}

// UpdatePolicy updates auto-selection & failover preferences and evaluates immediately.
func (e *Engine) UpdatePolicy(p model.RoutingPolicy) model.RoutingPolicy {
	e.mu.Lock()
	if p.Mode == "" {
		p.Mode = "manual"
	}
	if p.Strategy == "" {
		p.Strategy = "composite"
	}
	p.TargetCountry = strings.ToUpper(strings.TrimSpace(p.TargetCountry))
	e.cfg.Policy = p
	e.evaluatePolicyLocked()
	out := e.cfg.Policy
	e.mu.Unlock()

	e.persist()
	e.notify()
	return out
}

// UpdateSettings updates probe intervals, test URL, core engine preference, etc.
func (e *Engine) UpdateSettings(patch model.AppConfig) (model.AppConfig, error) {
	e.mu.Lock()
	needCoreReload := patch.CoreEngine != "" && patch.CoreEngine != e.cfg.CoreEngine ||
		patch.CoreBinaryPath != e.cfg.CoreBinaryPath

	if patch.LatencyTestURL != "" {
		e.cfg.LatencyTestURL = strings.TrimSpace(patch.LatencyTestURL)
	}
	if patch.LatencyIntervalSec >= 10 && patch.LatencyIntervalSec <= 3600 {
		e.cfg.LatencyIntervalSec = patch.LatencyIntervalSec
	}
	if patch.LatencyTimeoutMs >= 1000 && patch.LatencyTimeoutMs <= 15000 {
		e.cfg.LatencyTimeoutMs = patch.LatencyTimeoutMs
	}
	if patch.LatencyConcurrency >= 1 && patch.LatencyConcurrency <= 50 {
		e.cfg.LatencyConcurrency = patch.LatencyConcurrency
	}
	if patch.QualityCacheHours >= 1 && patch.QualityCacheHours <= 72 {
		e.cfg.QualityCacheHours = patch.QualityCacheHours
	}
	if patch.QualityConcurrency >= 1 && patch.QualityConcurrency <= 6 {
		e.cfg.QualityConcurrency = patch.QualityConcurrency
	}
	if patch.CoreEngine != "" {
		e.cfg.CoreEngine = patch.CoreEngine
	}
	e.cfg.CoreBinaryPath = strings.TrimSpace(patch.CoreBinaryPath)
	e.cfg.AutoProbeEnabled = patch.AutoProbeEnabled
	e.cfg.AllowLAN = patch.AllowLAN

	cfg := e.cfg
	nodesSnapshot := append([]model.Node(nil), e.nodes...)
	e.mu.Unlock()

	if needCoreReload && !e.demoMode {
		_ = e.coreMgr.Reload(nodesSnapshot, cfg)
	}
	e.persist()
	e.notify()
	return cfg, nil
}

// ProbeLatencyAll tests real HTTP RTT for all nodes (or a filtered country/node).
func (e *Engine) ProbeLatencyAll() {
	e.ProbeLatencyFiltered("", "")
}

func (e *Engine) ProbeLatencyFiltered(countryCode, nodeID string) {
	e.mu.Lock()
	if e.probingLatency && nodeID == "" {
		e.mu.Unlock()
		return
	}
	e.probingLatency = true
	cfg := e.cfg
	var targets []model.Node
	for _, n := range e.nodes {
		if nodeID != "" && n.ID != nodeID {
			continue
		}
		if countryCode != "" && !strings.EqualFold(n.CountryCode, countryCode) {
			continue
		}
		targets = append(targets, n)
	}
	e.mu.Unlock()
	e.notify()

	defer func() {
		e.mu.Lock()
		e.probingLatency = false
		e.lastProbeAt = time.Now()
		e.evaluatePolicyLocked()
		e.mu.Unlock()
		e.persist()
		e.notify()
	}()

	if len(targets) == 0 {
		return
	}

	if e.demoMode {
		e.simulateDemoLatency(targets)
		return
	}

	conc := cfg.LatencyConcurrency
	if conc <= 0 {
		conc = 8
	}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup

	for _, node := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(n model.Node) {
			defer wg.Done()
			defer func() { <-sem }()

			ms, probeErr := e.probeSingleNodeLatency(n, cfg)
			e.recordLatencySample(n.ID, ms, probeErr)
		}(node)
	}
	wg.Wait()
}

func (e *Engine) probeSingleNodeLatency(n model.Node, cfg model.AppConfig) (int, error) {
	if !e.coreMgr.SupportsTag(n.Tag) {
		return -1, fmt.Errorf("当前内核不支持协议 %s", n.Protocol)
	}
	timeout := time.Duration(cfg.LatencyTimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	client := e.newNodeHTTPClient(n.Tag, timeout)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.LatencyTestURL, nil)
	if err != nil {
		return -1, err
	}
	req.Header.Set("User-Agent", "V2Pulse/1.0")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return -1, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	if resp.StatusCode >= 400 {
		return -1, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, nil
}

func (e *Engine) recordLatencySample(nodeID string, ms int, probeErr error) {
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()

	n := e.findNodeLocked(nodeID)
	if n == nil {
		return
	}

	ok := probeErr == nil && ms > 0
	sample := model.LatencySample{
		Timestamp: now.UnixMilli(),
		LatencyMs: ms,
		OK:        ok,
	}
	n.LatencyHistory = append(n.LatencyHistory, sample)
	if len(n.LatencyHistory) > maxHistorySamples {
		n.LatencyHistory = n.LatencyHistory[len(n.LatencyHistory)-maxHistorySamples:]
	}
	n.LastLatencyAt = now
	if ok {
		n.Status = "online"
		n.LatencyMs = ms
		n.LastLatencyErr = ""
	} else {
		n.Status = "offline"
		n.LatencyMs = -1
		if probeErr != nil {
			n.LastLatencyErr = probeErr.Error()
		}
	}

	// Recompute avg, jitter, loss over rolling window
	sum, okCnt, jitterSum, jitterCnt, prev := 0, 0, 0, 0, -1
	for _, s := range n.LatencyHistory {
		if s.OK && s.LatencyMs > 0 {
			sum += s.LatencyMs
			okCnt++
			if prev >= 0 {
				d := s.LatencyMs - prev
				if d < 0 {
					d = -d
				}
				jitterSum += d
				jitterCnt++
			}
			prev = s.LatencyMs
		}
	}
	if okCnt > 0 {
		n.AvgLatencyMs = sum / okCnt
	} else {
		n.AvgLatencyMs = -1
	}
	if jitterCnt > 0 {
		n.JitterMs = jitterSum / jitterCnt
	} else {
		n.JitterMs = 0
	}
	n.LossRate = float64(len(n.LatencyHistory)-okCnt) / float64(len(n.LatencyHistory))
	n.CompositeScore = model.ComputeCompositeScore(n)
}

func (e *Engine) simulateDemoLatency(targets []model.Node) {
	time.Sleep(350 * time.Millisecond)
	for _, n := range targets {
		if n.Status == "offline" && n.LatencyMs < 0 {
			e.recordLatencySample(n.ID, -1, fmt.Errorf("connection timeout"))
			continue
		}
		base := n.AvgLatencyMs
		if base <= 0 {
			base = 80
		}
		deltaBig, _ := rand.Int(rand.Reader, big.NewInt(19))
		ms := base + int(deltaBig.Int64()) - 9
		if ms < 12 {
			ms = 12
		}
		e.recordLatencySample(n.ID, ms, nil)
	}
}

// ProbeQuality runs ipx.al quality scoring on a single node, a country, or all online nodes.
func (e *Engine) ProbeQuality(countryCode, nodeID string, force bool) {
	e.mu.Lock()
	if e.probingQuality && nodeID == "" {
		e.mu.Unlock()
		return
	}
	e.probingQuality = true
	cfg := e.cfg
	cacheTTL := time.Duration(cfg.QualityCacheHours) * time.Hour

	var targets []model.Node
	for i := range e.nodes {
		n := &e.nodes[i]
		if nodeID != "" && n.ID != nodeID {
			continue
		}
		if countryCode != "" && !strings.EqualFold(n.CountryCode, countryCode) {
			continue
		}
		// For batch scans, skip nodes known to be offline
		if nodeID == "" && n.Status == "offline" {
			continue
		}
		if !force && n.Quality != nil && n.Quality.Error == "" && time.Since(n.Quality.CheckedAt) < cacheTTL {
			continue
		}
		n.QualityTesting = true
		targets = append(targets, *n)
	}
	total := len(targets)
	e.qualityProgress = fmt.Sprintf("0/%d", total)
	e.mu.Unlock()
	e.notify()

	defer func() {
		e.mu.Lock()
		for i := range e.nodes {
			e.nodes[i].QualityTesting = false
		}
		e.probingQuality = false
		e.qualityProgress = ""
		e.evaluatePolicyLocked()
		e.mu.Unlock()
		e.persist()
		e.notify()
	}()

	if total == 0 {
		return
	}

	if e.demoMode {
		for idx, n := range targets {
			time.Sleep(250 * time.Millisecond)
			e.mu.Lock()
			if cur := e.findNodeLocked(n.ID); cur != nil {
				cur.QualityTesting = false
				if cur.Quality != nil {
					cur.Quality.CheckedAt = time.Now()
				}
			}
			e.qualityProgress = fmt.Sprintf("%d/%d", idx+1, total)
			e.mu.Unlock()
			e.notify()
		}
		return
	}

	conc := cfg.QualityConcurrency
	if conc <= 0 {
		conc = 2
	}
	sem := make(chan struct{}, conc)
	var (
		wg   sync.WaitGroup
		done int
		dMu  sync.Mutex
	)

	for _, node := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(n model.Node) {
			defer wg.Done()
			defer func() { <-sem }()

			q := e.checkSingleNodeQuality(n, cacheTTL, force)

			dMu.Lock()
			done++
			progress := fmt.Sprintf("%d/%d", done, total)
			dMu.Unlock()

			e.applyQualityResult(n.ID, q, progress)
			// Polite pacing for ipx.al free API
			time.Sleep(300 * time.Millisecond)
		}(node)
	}
	wg.Wait()
}

func (e *Engine) checkSingleNodeQuality(n model.Node, cacheTTL time.Duration, force bool) *model.IPQuality {
	if !e.coreMgr.SupportsTag(n.Tag) {
		return &model.IPQuality{Error: fmt.Sprintf("当前内核不支持协议 %s", n.Protocol), CheckedAt: time.Now()}
	}

	client := e.newNodeHTTPClient(n.Tag, 14*time.Second)

	// Step 1: Cheap exit IP lookup to hit shared-exit-IP cache
	if !force {
		ipCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		exitIP, ipErr := FetchExitIP(ipCtx, client)
		cancel()
		if ipErr == nil && exitIP != "" {
			e.mu.RLock()
			cached, ok := e.qualityCache[exitIP]
			e.mu.RUnlock()
			if ok && cached.Error == "" && time.Since(cached.CheckedAt) < cacheTTL {
				cp := cached
				return &cp
			}
		}
	}

	// Step 2: Query ipx.al/json through this node
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	q, err := QueryIPXQuality(ctx, client)
	if err != nil {
		return &model.IPQuality{Error: err.Error(), CheckedAt: time.Now()}
	}
	if q.IP != "" {
		e.mu.Lock()
		e.qualityCache[q.IP] = *q
		e.mu.Unlock()
	}
	return q
}

func (e *Engine) applyQualityResult(nodeID string, q *model.IPQuality, progress string) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.qualityProgress = progress
	n := e.findNodeLocked(nodeID)
	if n == nil {
		return
	}
	n.QualityTesting = false
	n.Quality = q

	// Upgrade node's country group to real exit IP country!
	if q != nil && q.Error == "" && q.CountryCode != "" {
		ci := parser.CountryByCode(q.CountryCode)
		n.CountryCode = ci.Code
		n.CountryName = ci.Name
		n.CountryFlag = ci.Flag
		if q.Source == "ipx.al" {
			n.CountrySource = "ipx"
		} else {
			n.CountrySource = "fallback-geo"
		}
	}
	n.CompositeScore = model.ComputeCompositeScore(n)
	go e.notify()
}

func (e *Engine) newNodeHTTPClient(tag string, timeout time.Duration) *http.Client {
	internalAddr := e.coreMgr.InternalAddr()
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return gateway.DialSOCKS5(ctx, internalAddr, tag, core.InternalAuthPass, addr)
		},
		TLSClientConfig:       &tls.Config{RootCAs: RootCAs()},
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (e *Engine) backgroundLoop() {
	// Initial quick latency check after startup if nodes exist
	time.Sleep(2 * time.Second)
	e.mu.RLock()
	hasNodes := len(e.nodes) > 0
	auto := e.cfg.AutoProbeEnabled
	e.mu.RUnlock()
	if hasNodes && auto && !e.demoMode {
		go e.ProbeLatencyAll()
	}

	for {
		e.mu.RLock()
		sec := e.cfg.LatencyIntervalSec
		auto = e.cfg.AutoProbeEnabled
		e.mu.RUnlock()
		if sec < 15 {
			sec = 15
		}

		select {
		case <-e.stopCh:
			return
		case <-time.After(time.Duration(sec) * time.Second):
			if auto {
				e.ProbeLatencyAll()
			}
		}
	}
}

func (e *Engine) evaluatePolicyLocked() {
	p := e.cfg.Policy
	cur := e.findNodeLocked(e.activeNodeID)

	switch p.Mode {
	case "auto_country":
		if p.TargetCountry != "" {
			best := e.pickBestNodeLocked(p.TargetCountry, p.Strategy, p.MinScore)
			if best != nil && shouldSwitch(cur, best, p.Strategy) {
				e.activeNodeID = best.ID
				e.gw.SetActiveTag(best.Tag)
			}
		}
	case "auto_global":
		best := e.pickBestNodeLocked("", p.Strategy, p.MinScore)
		if best != nil && shouldSwitch(cur, best, p.Strategy) {
			e.activeNodeID = best.ID
			e.gw.SetActiveTag(best.Tag)
		}
	default: // manual
		if p.Failover && cur != nil && cur.Status == "offline" {
			// Failover within same country first, else global
			best := e.pickBestNodeLocked(cur.CountryCode, p.Strategy, 0)
			if best == nil {
				best = e.pickBestNodeLocked("", p.Strategy, 0)
			}
			if best != nil && best.ID != cur.ID {
				e.activeNodeID = best.ID
				e.gw.SetActiveTag(best.Tag)
			}
		}
	}
}

// shouldSwitch adds hysteresis so auto-select doesn't flap on minor 5ms jitter.
func shouldSwitch(cur, candidate *model.Node, strategy string) bool {
	if candidate == nil {
		return false
	}
	if cur == nil || cur.Status == "offline" {
		return true
	}
	if cur.ID == candidate.ID {
		return false
	}
	switch strategy {
	case "latency":
		return candidate.LatencyMs > 0 && cur.LatencyMs-candidate.LatencyMs >= 25
	case "quality":
		curQ := 0
		if cur.Quality != nil {
			curQ = cur.Quality.Score
		}
		candQ := 0
		if candidate.Quality != nil {
			candQ = candidate.Quality.Score
		}
		return candQ-curQ >= 5
	default: // composite
		return candidate.CompositeScore-cur.CompositeScore >= 6
	}
}

func (e *Engine) pickBestNodeLocked(countryCode, strategy string, minScore int) *model.Node {
	var candidates []*model.Node
	for i := range e.nodes {
		n := &e.nodes[i]
		if n.Status == "offline" {
			continue
		}
		if countryCode != "" && !strings.EqualFold(n.CountryCode, countryCode) {
			continue
		}
		candidates = append(candidates, n)
	}
	if len(candidates) == 0 {
		return nil
	}

	// Prefer nodes meeting minScore if any exist
	if minScore > 0 {
		var qualified []*model.Node
		for _, n := range candidates {
			if n.Quality != nil && n.Quality.Score >= minScore {
				qualified = append(qualified, n)
			}
		}
		if len(qualified) > 0 {
			candidates = qualified
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		switch strategy {
		case "latency":
			la, lb := positiveOrInf(a.LatencyMs), positiveOrInf(b.LatencyMs)
			if la != lb {
				return la < lb
			}
			return a.CompositeScore > b.CompositeScore
		case "quality":
			qa, qb := qualityOrZero(a), qualityOrZero(b)
			if qa != qb {
				return qa > qb
			}
			return positiveOrInf(a.LatencyMs) < positiveOrInf(b.LatencyMs)
		default: // composite
			if a.CompositeScore != b.CompositeScore {
				return a.CompositeScore > b.CompositeScore
			}
			return positiveOrInf(a.LatencyMs) < positiveOrInf(b.LatencyMs)
		}
	})
	return candidates[0]
}

// resolveRoutingHint allows per-connection SOCKS5 username overrides like "country:JP" or "node:<id>".
func (e *Engine) resolveRoutingHint(hint string) string {
	hint = strings.TrimSpace(hint)
	if hint == "" {
		return ""
	}
	e.mu.RLock()
	defer e.mu.RUnlock()

	lower := strings.ToLower(hint)
	if strings.HasPrefix(lower, "country:") || strings.HasPrefix(lower, "country-") {
		cc := strings.TrimSpace(hint[8:])
		if best := e.pickBestNodeLocked(cc, e.cfg.Policy.Strategy, e.cfg.Policy.MinScore); best != nil {
			return best.Tag
		}
	}
	if strings.HasPrefix(lower, "node:") || strings.HasPrefix(lower, "node-") {
		id := strings.TrimSpace(hint[5:])
		if n := e.findNodeLocked(id); n != nil {
			return n.Tag
		}
	}
	return ""
}

func (e *Engine) findNodeLocked(id string) *model.Node {
	for i := range e.nodes {
		if e.nodes[i].ID == id {
			return &e.nodes[i]
		}
	}
	return nil
}

func aggregateCountries(nodes []model.Node) []model.CountryGroup {
	byCode := make(map[string]*model.CountryGroup)
	scoreSums := make(map[string]int)
	scoreCounts := make(map[string]int)

	for _, n := range nodes {
		cc := n.CountryCode
		if cc == "" {
			cc = "UN"
		}
		g, ok := byCode[cc]
		if !ok {
			ci := parser.CountryByCode(cc)
			g = &model.CountryGroup{
				Code:        ci.Code,
				Name:        ci.Name,
				Flag:        ci.Flag,
				BestLatency: -1,
				BestScore:   -1,
			}
			byCode[cc] = g
		}
		g.TotalCount++
		if n.Status == "online" {
			g.OnlineCount++
			if n.LatencyMs > 0 && (g.BestLatency < 0 || n.LatencyMs < g.BestLatency) {
				g.BestLatency = n.LatencyMs
			}
		}
		if n.Quality != nil && n.Quality.Error == "" {
			if n.Quality.Score > g.BestScore {
				g.BestScore = n.Quality.Score
			}
			scoreSums[cc] += n.Quality.Score
			scoreCounts[cc]++
		}
	}

	groups := make([]model.CountryGroup, 0, len(byCode))
	for cc, g := range byCode {
		if c := scoreCounts[cc]; c > 0 {
			g.AvgScore = scoreSums[cc] / c
		}
		groups = append(groups, *g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Code == "UN" {
			return false
		}
		if groups[j].Code == "UN" {
			return true
		}
		if groups[i].OnlineCount != groups[j].OnlineCount {
			return groups[i].OnlineCount > groups[j].OnlineCount
		}
		if groups[i].BestScore != groups[j].BestScore {
			return groups[i].BestScore > groups[j].BestScore
		}
		return groups[i].Code < groups[j].Code
	})
	return groups
}

func fetchSubscriptionURL(subURL string) (string, error) {
	client := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{RootCAs: RootCAs()},
		},
	}
	// Prefer clash.meta UA first (richer metadata & Hysteria2/VLESS support from airports),
	// falling back to v2rayNG UA if the provider only serves V2Ray format or rejects clash UA.
	userAgents := []string{"clash.meta", "v2rayNG/1.9.16"}
	var lastErr error
	for _, ua := range userAgents {
		req, err := http.NewRequest(http.MethodGet, subURL, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", ua)
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		b, readErr := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode >= 400 {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		body := string(b)
		if nodes, _ := parser.ParseSubscription(body, "probe", "probe"); len(nodes) > 0 {
			return body, nil
		}
		lastErr = fmt.Errorf("未能解析返回内容")
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", fmt.Errorf("订阅内容为空")
}

func positiveOrInf(v int) int {
	if v <= 0 {
		return 1 << 30
	}
	return v
}

func qualityOrZero(n *model.Node) int {
	if n.Quality != nil && n.Quality.Error == "" {
		return n.Quality.Score
	}
	return -1
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func copyQualityMap(m map[string]model.IPQuality) map[string]model.IPQuality {
	out := make(map[string]model.IPQuality, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func replaceLoopbackWithAll(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "127.0.0.1" || host == "localhost" {
		return net.JoinHostPort("0.0.0.0", port)
	}
	return addr
}
