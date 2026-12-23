package monitor

import (
	"fmt"
	"math/rand"
	"time"

	"v2pulse/internal/model"
	"v2pulse/internal/parser"
)

func boolPtr(b bool) *bool { return &b }
func floatPtr(f float64) *float64 { return &f }

// buildDemoDataset returns a realistic multi-country node set with ipx.al-grade reports
// so users can explore the UI and switching workflow immediately with --demo.
func buildDemoDataset() ([]model.Subscription, []model.Node) {
	now := time.Now()
	subs := []model.Subscription{
		{
			ID:            "sub_demo_1",
			Name:          "高速专线主力订阅（演示）",
			URL:           "https://example.com/sub/v2rayng-demo",
			Enabled:       true,
			NodeCount:     12,
			LastUpdatedAt: now.Add(-12 * time.Minute),
		},
	}

	type seed struct {
		name      string
		proto     model.Protocol
		server    string
		port      int
		cc        string
		city      string
		ip        string
		asn       int
		org       string
		score     int
		ipType    string
		native    string
		regCC     string
		humanPct  float64
		dnsblHits int
		flags     []string
		baseMs    int
		offline   bool
	}

	seeds := []seed{
		{"🇯🇵 东京 NTT 原生家宽 01", model.ProtoVLESS, "jp-tyo1.demo.net", 443, "JP", "Tokyo", "153.246.88.14", 4713, "NTT Communications", 94, "isp", "native", "JP", 92.4, 0, nil, 58, false},
		{"🇯🇵 大阪 SoftBank 专线 02", model.ProtoVLESS, "jp-kix2.demo.net", 443, "JP", "Osaka", "126.182.44.91", 17676, "SoftBank BB Corp.", 88, "isp", "native", "JP", 89.1, 0, nil, 64, false},
		{"🇯🇵 东京 Vultr 机房 03", model.ProtoTrojan, "jp-tyo3.demo.net", 443, "JP", "Tokyo", "45.76.199.21", 20473, "The Constant Company", 55, "hosting", "native", "JP", 14.2, 0, nil, 72, false},
		{"🇸🇬 新加坡 Singtel 家宽 01", model.ProtoVLESS, "sg-sin1.demo.net", 443, "SG", "Singapore", "116.14.92.103", 3758, "SingNet Pte Ltd", 91, "isp", "native", "SG", 90.6, 0, nil, 86, false},
		{"🇸🇬 新加坡 BGP 中转 02", model.ProtoHysteria2, "sg-sin2.demo.net", 8443, "SG", "Singapore", "103.114.160.38", 136907, "Huawei Cloud SG", 47, "hosting", "broadcast", "CN", 9.8, 1, []string{"广播IP", "DNSBL 1/13"}, 79, false},
		{"🇭🇰 香港 HKT 原生商宽 01", model.ProtoTrojan, "hk-hkg1.demo.net", 443, "HK", "Hong Kong", "218.102.54.17", 4760, "HKT Limited", 80, "business", "native", "HK", 84.5, 0, nil, 36, false},
		{"🇭🇰 香港 IEPL 极速 02", model.ProtoSS, "hk-hkg2.demo.net", 10443, "HK", "Hong Kong", "43.132.180.52", 132203, "Tencent Building", 50, "hosting", "native", "HK", 18.0, 1, []string{"DNSBL 1/13"}, 29, false},
		{"🇺🇸 洛杉矶 AT&T 原生家宽", model.ProtoVLESS, "us-lax1.demo.net", 443, "US", "Los Angeles", "107.184.62.210", 7018, "AT&T Services, Inc.", 96, "isp", "native", "US", 95.3, 0, nil, 148, false},
		{"🇺🇸 圣何塞 CN2 GIA 企业", model.ProtoVMess, "us-sjc2.demo.net", 443, "US", "San Jose", "23.224.140.88", 25820, "IT7 Networks", 74, "business", "native", "US", 67.8, 0, nil, 134, false},
		{"🇺🇸 纽约 廉价机房 03", model.ProtoVMess, "us-nyc3.demo.net", 8443, "US", "New York", "198.55.111.77", 36352, "ColoCrossing", 24, "hosting", "broadcast", "CA", 3.1, 4, []string{"代理", "滥用标记", "DNSBL 4/13"}, 245, false},
		{"🇹🇼 台北 HiNet 静态家宽", model.ProtoVLESS, "tw-tpe1.demo.net", 443, "TW", "Taipei", "114.32.78.120", 3462, "Chunghwa Telecom", 92, "isp", "native", "TW", 91.2, 0, nil, 48, false},
		{"🇬🇧 伦敦 住宅出口（离线）", model.ProtoTrojan, "uk-lhr1.demo.net", 443, "GB", "London", "81.130.14.9", 2856, "British Telecom", 82, "isp", "native", "GB", 86.0, 0, nil, -1, true},
	}

	rng := rand.New(rand.NewSource(42))
	nodes := make([]model.Node, 0, len(seeds))

	for i, s := range seeds {
		ci := parser.CountryByCode(s.cc)
		grade, gradeLabel := model.ComputeGrade(s.score)
		typeLabel, ceil := model.IPTypeChinese(s.ipType)
		nativeLabel := "原生 IP"
		if s.native == "broadcast" {
			nativeLabel = "广播 IP"
		}

		items := []model.QualityItem{
			{Label: fmt.Sprintf("%s类型上限", typeLabel), Pts: ceil, Src: "多源投票"},
		}
		if s.dnsblHits > 0 {
			items = append(items, model.QualityItem{
				Label: fmt.Sprintf("DNSBL 命中 %d/13", s.dnsblHits),
				Pts:   -5 * s.dnsblHits,
				Src:   "DNSBL",
			})
		} else {
			items = append(items, model.QualityItem{Label: "DNSBL 命中 0/13", Pts: 0, Src: "DNSBL", Note: "pass"})
		}
		if s.score < 35 {
			items = append(items, model.QualityItem{Label: "被标记为代理（≥2 源）", Pts: -8, Src: "情报源"})
			items = append(items, model.QualityItem{Label: "滥用与威胁记录", Pts: -10, Src: "风险库"})
		} else {
			items = append(items, model.QualityItem{Label: "未发现 Tor / 代理标记", Pts: 0, Src: "3 个情报源", Note: "pass"})
		}

		isProxy := s.score < 35
		isHosting := s.ipType == "hosting"
		isBroadcast := s.native == "broadcast"
		isBL := s.dnsblHits > 0

		cats := []model.QualityCategory{
			{
				Key: "anon", Label: "匿名", Hits: boolInt(isProxy),
				Checks: []model.QualityCheck{
					{Label: "代理", Hit: boolPtr(isProxy)},
					{Label: "VPN", Hit: boolPtr(false)},
					{Label: "Tor", Hit: boolPtr(false)},
				},
			},
			{
				Key: "abuse", Label: "滥用", Hits: boolInt(isProxy),
				Checks: []model.QualityCheck{
					{Label: "滥用标记", Hit: boolPtr(isProxy)},
					{Label: "威胁情报名单", Hit: boolPtr(false)},
					{Label: "恶意扫描", Hit: boolPtr(false)},
				},
			},
			{
				Key: "bl", Label: "黑名单", Hits: boolInt(isBL),
				Checks: []model.QualityCheck{
					{Label: "邮件 DNSBL", Hit: boolPtr(isBL)},
				},
			},
			{
				Key: "net", Label: "网络", Hits: boolInt(isHosting) + boolInt(isBroadcast),
				Checks: []model.QualityCheck{
					{Label: "机房 IP", Hit: boolPtr(isHosting)},
					{Label: "广播 IP", Hit: boolPtr(isBroadcast)},
					{Label: "人类流量 <50%", Hit: boolPtr(s.humanPct < 50)},
				},
			},
		}

		// Generate 16 historical latency samples
		hist := make([]model.LatencySample, 0, 16)
		sum, okCount, jitterSum, prevMs := 0, 0, 0, -1
		for j := 15; j >= 0; j-- {
			ts := now.Add(-time.Duration(j*45) * time.Second).UnixMilli()
			if s.offline {
				hist = append(hist, model.LatencySample{Timestamp: ts, LatencyMs: -1, OK: false})
				continue
			}
			ms := s.baseMs + rng.Intn(17) - 8
			if ms < 10 {
				ms = 10
			}
			hist = append(hist, model.LatencySample{Timestamp: ts, LatencyMs: ms, OK: true})
			sum += ms
			okCount++
			if prevMs >= 0 {
				d := ms - prevMs
				if d < 0 {
					d = -d
				}
				jitterSum += d
			}
			prevMs = ms
		}

		status := "online"
		lat, avg, jit := s.baseMs, s.baseMs, 4
		loss := 0.0
		if s.offline {
			status = "offline"
			lat, avg, jit = -1, -1, 0
			loss = 1.0
		} else if okCount > 0 {
			lat = hist[len(hist)-1].LatencyMs
			avg = sum / okCount
			if okCount > 1 {
				jit = jitterSum / (okCount - 1)
			}
		}

		id := fmt.Sprintf("demo_node_%02d", i+1)
		n := model.Node{
			ID:             id,
			Tag:            "n_" + id,
			Name:           s.name,
			Protocol:       s.proto,
			Server:         s.server,
			Port:           s.port,
			RawURI:         fmt.Sprintf("vless://00000000-0000-0000-0000-0000000000%02d@%s:%d?security=reality&type=tcp#%s", i+1, s.server, s.port, s.name),
			SubscriptionID: "sub_demo_1",
			SubName:        subs[0].Name,
			CountryCode:    ci.Code,
			CountryName:    ci.Name,
			CountryFlag:    ci.Flag,
			CountrySource:  "ipx",
			Status:         status,
			LatencyMs:      lat,
			AvgLatencyMs:   avg,
			JitterMs:       jit,
			LossRate:       loss,
			LastLatencyAt:  now,
			LatencyHistory: hist,
			Quality: &model.IPQuality{
				Source:        "ipx.al",
				IP:            s.ip,
				Version:       4,
				ASN:           s.asn,
				Org:           s.org,
				CountryCode:   s.cc,
				City:          s.city,
				Score:         s.score,
				Grade:         grade,
				GradeLabel:    gradeLabel,
				Ceiling:       ceil,
				IPType:        s.ipType,
				IPTypeLabel:   typeLabel,
				NativeVerdict: s.native,
				NativeLabel:   nativeLabel,
				RegCountry:    s.regCC,
				UseCountry:    s.cc,
				HumanPct:      floatPtr(s.humanPct),
				DNSBLHits:     s.dnsblHits,
				DNSBLTotal:    13,
				RiskFlags:     s.flags,
				Items:         items,
				Categories:    cats,
				CheckedAt:     now.Add(-20 * time.Minute),
			},
		}
		n.CompositeScore = model.ComputeCompositeScore(&n)
		nodes = append(nodes, n)
	}
	return subs, nodes
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
