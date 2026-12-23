package model

import "time"

// Protocol represents supported proxy outbound protocols.
type Protocol string

const (
	ProtoVLESS     Protocol = "vless"
	ProtoVMess     Protocol = "vmess"
	ProtoTrojan    Protocol = "trojan"
	ProtoSS        Protocol = "shadowsocks"
	ProtoHysteria2 Protocol = "hysteria2"
	ProtoTUIC      Protocol = "tuic"
	ProtoSocks     Protocol = "socks"
	ProtoHTTP      Protocol = "http"
)

// Subscription holds a user-configured v2rayNG / Clash subscription source.
type Subscription struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	URL           string    `json:"url"`
	Enabled       bool      `json:"enabled"`
	NodeCount     int       `json:"nodeCount"`
	LastUpdatedAt time.Time `json:"lastUpdatedAt"`
	LastError     string    `json:"lastError,omitempty"`
}

// Node represents a single parsed proxy node plus its live telemetry and IP quality report.
type Node struct {
	ID             string            `json:"id"`
	Tag            string            `json:"tag"` // Stable core outbound tag (e.g. "n_a1b2c3d4")
	Name           string            `json:"name"`
	Protocol       Protocol          `json:"protocol"`
	Server         string            `json:"server"`
	Port           int               `json:"port"`
	RawURI         string            `json:"rawUri"`
	SubscriptionID string            `json:"subscriptionId"`
	SubName        string            `json:"subName,omitempty"`
	Params         map[string]string `json:"params,omitempty"` // Protocol-specific normalized parameters

	// Country grouping (prefer real exit IP country from ipx.al, fallback to remark heuristic)
	CountryCode   string `json:"countryCode"`   // ISO-3166 alpha-2 e.g. "JP", "US", "HK", "UN"
	CountryName   string `json:"countryName"`   // Chinese display name e.g. "日本"
	CountryFlag   string `json:"countryFlag"`   // Emoji flag e.g. "🇯🇵"
	CountrySource string `json:"countrySource"` // "ipx" | "fallback-geo" | "remark"

	// Real-time latency telemetry
	Status          string          `json:"status"`          // "online" | "offline" | "testing" | "unknown"
	LatencyMs       int             `json:"latencyMs"`       // Latest RTT in ms (-1 if offline/untested)
	AvgLatencyMs    int             `json:"avgLatencyMs"`    // Rolling average ms
	JitterMs        int             `json:"jitterMs"`        // Mean delta between consecutive successful samples
	LossRate        float64         `json:"lossRate"`        // 0.0 - 1.0 over rolling window
	LastLatencyAt   time.Time       `json:"lastLatencyAt"`
	LastLatencyErr  string          `json:"lastLatencyErr,omitempty"`
	LatencyHistory  []LatencySample `json:"latencyHistory"`

	// ipx.al style IP quality report
	Quality        *IPQuality `json:"quality,omitempty"`
	QualityTesting bool       `json:"qualityTesting,omitempty"`

	// Computed composite recommendation score (0-100)
	CompositeScore int `json:"compositeScore"`
}

// LatencySample is one point in a node's rolling latency sparkline.
type LatencySample struct {
	Timestamp int64 `json:"ts"` // Unix milliseconds
	LatencyMs int   `json:"ms"` // -1 means timeout/failed
	OK        bool  `json:"ok"`
}

// IPQuality mirrors ipx.al's health score, native/broadcast, IP type, and risk breakdown.
type IPQuality struct {
	Source         string            `json:"source"` // "ipx.al" | "fallback"
	IP             string            `json:"ip"`
	Version        int               `json:"version"`
	ASN            int               `json:"asn"`
	Org            string            `json:"org"`
	Hostname       string            `json:"hostname,omitempty"`
	CountryCode    string            `json:"countryCode"`
	City           string            `json:"city,omitempty"`
	Timezone       string            `json:"timezone,omitempty"`
	Score          int               `json:"score"`          // 0 - 100
	Grade          string            `json:"grade"`          // "A+" | "A" | "B" | "C" | "D"
	GradeLabel     string            `json:"gradeLabel"`     // "极佳" | "良好" | "一般" | "较差" | "高风险"
	Ceiling        int               `json:"ceiling"`        // Max score by IP type (100/95/90/80/60/55)
	IPType         string            `json:"ipType"`         // "isp" | "mobile" | "edu" | "business" | "pseudo" | "hosting"
	IPTypeLabel    string            `json:"ipTypeLabel"`    // "家宽" | "移动" | "教育网" | "企业" | "疑似伪家宽" | "机房"
	NativeVerdict  string            `json:"nativeVerdict"`  // "native" | "broadcast" | "unknown"
	NativeLabel    string            `json:"nativeLabel"`    // "原生 IP" | "广播 IP" | "未知"
	RegCountry     string            `json:"regCountry,omitempty"`
	UseCountry     string            `json:"useCountry,omitempty"`
	HumanPct       *float64          `json:"humanPct,omitempty"`
	DNSBLHits      int               `json:"dnsblHits"`
	DNSBLTotal     int               `json:"dnsblTotal"`
	RiskFlags      []string          `json:"riskFlags,omitempty"` // Quick tags: "代理", "VPN", "Tor", "滥用", "黑名单"
	Items          []QualityItem     `json:"items,omitempty"`
	Categories     []QualityCategory `json:"categories,omitempty"`
	CheckedAt      time.Time         `json:"checkedAt"`
	Error          string            `json:"error,omitempty"`
}

// QualityItem is an individual deduction or check item from ipx.al.
type QualityItem struct {
	Label string `json:"label"`
	Pts   int    `json:"pts"`
	Src   string `json:"src,omitempty"`
	Tag   string `json:"tag,omitempty"`
	Note  string `json:"note,omitempty"`
}

// QualityCategory groups checks (匿名 / 滥用 / 黑名单 / 暴露面 / 网络).
type QualityCategory struct {
	Key    string         `json:"key"`
	Label  string         `json:"label"`
	Hits   int            `json:"hits"`
	Checks []QualityCheck `json:"checks,omitempty"`
}

// QualityCheck is a single check inside a category.
type QualityCheck struct {
	Label string `json:"label"`
	Hit   *bool  `json:"hit"`
}

// RoutingPolicy controls how the gateway picks or switches nodes.
type RoutingPolicy struct {
	Mode          string `json:"mode"`          // "manual" | "auto_country" | "auto_global"
	Strategy      string `json:"strategy"`      // "composite" | "quality" | "latency"
	TargetCountry string `json:"targetCountry"` // Country code when mode == "auto_country"
	Failover      bool   `json:"failover"`      // Auto-switch if active node goes offline
	MinScore      int    `json:"minScore"`      // Preferred minimum quality score for auto-select
}

// AppConfig holds user-editable runtime settings persisted to disk.
type AppConfig struct {
	WebAddr              string        `json:"webAddr"`              // Default "127.0.0.1:8787" (or "0.0.0.0:8787" for LAN)
	SocksAddr            string        `json:"socksAddr"`            // Default "127.0.0.1:10808"
	HTTPAddr             string        `json:"httpAddr"`             // Default "127.0.0.1:10809"
	CoreInternalPort     int           `json:"coreInternalPort"`     // Default 10818
	CoreEngine           string        `json:"coreEngine"`           // "auto" | "sing-box" | "xray"
	CoreBinaryPath       string        `json:"coreBinaryPath"`       // Optional explicit path
	LatencyTestURL       string        `json:"latencyTestURL"`       // Default "https://cp.cloudflare.com/generate_204"
	LatencyIntervalSec   int           `json:"latencyIntervalSec"`   // Default 45
	LatencyTimeoutMs     int           `json:"latencyTimeoutMs"`     // Default 4000
	LatencyConcurrency   int           `json:"latencyConcurrency"`   // Default 10
	QualityCacheHours    int           `json:"qualityCacheHours"`    // Default 6
	QualityConcurrency   int           `json:"qualityConcurrency"`   // Default 2
	AutoProbeEnabled     bool          `json:"autoProbeEnabled"`     // Default true
	Policy               RoutingPolicy `json:"policy"`
	AllowLAN             bool          `json:"allowLAN"`
}

// DefaultConfig returns sensible Termux-friendly defaults that avoid colliding
// with v2rayNG (10808/10809), Clash (7890), and sing-box/NekoBox (2080).
func DefaultConfig() AppConfig {
	return AppConfig{
		WebAddr:            "127.0.0.1:8787",
		SocksAddr:          "127.0.0.1:18080",
		HTTPAddr:           "127.0.0.1:18081",
		CoreInternalPort:   18088,
		CoreEngine:         "auto",
		LatencyTestURL:     "https://cp.cloudflare.com/generate_204",
		LatencyIntervalSec: 45,
		LatencyTimeoutMs:   4000,
		LatencyConcurrency: 10,
		QualityCacheHours:  6,
		QualityConcurrency: 2,
		AutoProbeEnabled:   true,
		Policy: RoutingPolicy{
			Mode:     "manual",
			Strategy: "composite",
			Failover: true,
			MinScore: 0,
		},
		AllowLAN: false,
	}
}

// CountryGroup summarizes a country group for the UI and API.
type CountryGroup struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Flag        string `json:"flag"`
	TotalCount  int    `json:"totalCount"`
	OnlineCount int    `json:"onlineCount"`
	BestLatency int    `json:"bestLatency"` // -1 if none online
	BestScore   int    `json:"bestScore"`   // -1 if none scored
	AvgScore    int    `json:"avgScore"`
}

// RuntimeStatus reports live gateway & core status to the frontend.
type RuntimeStatus struct {
	DemoMode          bool      `json:"demoMode"`
	CoreEngine        string    `json:"coreEngine"`        // "sing-box" | "xray" | "demo" | "missing"
	CoreBinary        string    `json:"coreBinary"`
	CoreRunning       bool      `json:"coreRunning"`
	CoreError         string    `json:"coreError,omitempty"`
	SocksAddr         string    `json:"socksAddr"`
	HTTPAddr          string    `json:"httpAddr"`
	WebAddr           string    `json:"webAddr"`
	ActiveNodeID      string    `json:"activeNodeId"`
	ActiveNodeName    string    `json:"activeNodeName"`
	ActiveCountry     string    `json:"activeCountry"`
	ActiveConnections int64     `json:"activeConnections"`
	TotalConnections  int64     `json:"totalConnections"`
	TotalBytesUp      int64     `json:"totalBytesUp"`
	TotalBytesDown    int64     `json:"totalBytesDown"`
	LastProbeAt       time.Time `json:"lastProbeAt"`
	ProbingLatency    bool      `json:"probingLatency"`
	ProbingQuality    bool      `json:"probingQuality"`
	QualityProgress   string    `json:"qualityProgress,omitempty"`
	StartedAt         time.Time `json:"startedAt"`
}

// Snapshot is the complete state sent to the Web UI on load and SSE refresh.
type Snapshot struct {
	Status        RuntimeStatus  `json:"status"`
	Config        AppConfig      `json:"config"`
	Subscriptions []Subscription `json:"subscriptions"`
	Countries     []CountryGroup `json:"countries"`
	Nodes         []Node         `json:"nodes"`
}

// ComputeGrade maps a 0-100 health score to ipx.al's exact grade tiers.
func ComputeGrade(score int) (grade string, label string) {
	switch {
	case score >= 85:
		return "A+", "极佳"
	case score >= 70:
		return "A", "良好"
	case score >= 50:
		return "B", "一般"
	case score >= 30:
		return "C", "较差"
	default:
		return "D", "高风险"
	}
}

// IPTypeChinese maps ipx.al's type.verdict to Chinese labels.
func IPTypeChinese(verdict string) (label string, ceiling int) {
	switch verdict {
	case "isp", "residential":
		return "家宽", 100
	case "mobile":
		return "移动", 95
	case "edu", "education":
		return "教育网", 90
	case "business", "company":
		return "企业", 80
	case "pseudo", "pseudo_residential":
		return "疑似伪家宽", 60
	case "hosting", "datacenter":
		return "机房", 55
	default:
		return "未知", 70
	}
}

// ComputeCompositeScore combines IP quality (0-100), latency (ms), and stability (loss 0-1).
func ComputeCompositeScore(n *Node) int {
	if n.Status == "offline" || (n.LatencyMs <= 0 && n.Quality == nil) {
		return 0
	}
	latencyScore := 50.0
	if n.LatencyMs > 0 {
		switch {
		case n.LatencyMs <= 60:
			latencyScore = 100
		case n.LatencyMs <= 150:
			latencyScore = 100 - float64(n.LatencyMs-60)*0.22 // ~80 at 150ms
		case n.LatencyMs <= 350:
			latencyScore = 80 - float64(n.LatencyMs-150)*0.18 // ~44 at 350ms
		case n.LatencyMs <= 800:
			latencyScore = 44 - float64(n.LatencyMs-350)*0.07 // ~12 at 800ms
		default:
			latencyScore = 10
		}
	}
	stabilityScore := (1.0 - n.LossRate) * 100.0
	if stabilityScore < 0 {
		stabilityScore = 0
	}

	if n.Quality != nil && n.Quality.Error == "" {
		score := float64(n.Quality.Score)*0.55 + latencyScore*0.35 + stabilityScore*0.10
		if score < 0 {
			return 0
		}
		if score > 100 {
			return 100
		}
		return int(score + 0.5)
	}
	// If IP quality hasn't been checked yet, rank by latency + stability (capped at 75 so scored nodes shine)
	score := latencyScore*0.75 + stabilityScore*0.25
	if score > 75 {
		score = 75
	}
	return int(score + 0.5)
}
