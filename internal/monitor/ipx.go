package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"v2pulse/internal/model"
)

// ipxReport mirrors the live JSON schema from https://ipx.al/json and /api/report/{ip}.
type ipxReport struct {
	IP       string `json:"ip"`
	Version  int    `json:"version"`
	ASN      int    `json:"asn"`
	Org      string `json:"org"`
	Hostname string `json:"hostname"`
	Location struct {
		Country  string `json:"country"`
		City     string `json:"city"`
		Timezone string `json:"timezone"`
	} `json:"location"`
	Health struct {
		Score   int    `json:"score"`
		Grade   string `json:"grade"`
		Ceiling int    `json:"ceiling"`
		IPType  string `json:"ipType"`
		Items   []struct {
			Label string `json:"label"`
			Pts   int    `json:"pts"`
			Src   string `json:"src"`
			Note  string `json:"note"`
			Tag   string `json:"tag"`
		} `json:"items"`
	} `json:"health"`
	Native struct {
		Verdict    string `json:"verdict"`
		UseCountry string `json:"useCountry"`
		RegCountry string `json:"regCountry"`
	} `json:"native"`
	Type struct {
		Verdict    string `json:"verdict"`
		PseudoResi bool   `json:"pseudoResi"`
	} `json:"type"`
	Network struct {
		HumanPct *float64 `json:"humanPct"`
	} `json:"network"`
	DNSBL struct {
		List []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"list"`
	} `json:"dnsbl"`
	Categories []struct {
		Key    string `json:"key"`
		Label  string `json:"label"`
		Hits   int    `json:"hits"`
		Checks []struct {
			Label string `json:"label"`
			Hit   *bool  `json:"hit"`
		} `json:"checks"`
	} `json:"categories"`
}

// FetchExitIP retrieves the node's exit IP cheaply via ipx.al/ip (fallback api.ipify.org)
// so shared exit IPs can reuse cached quality reports without re-querying ipx.al/json.
func FetchExitIP(ctx context.Context, client *http.Client) (string, error) {
	endpoints := []string{
		"https://ipx.al/ip",
		"https://api.ipify.org",
	}
	var lastErr error
	for _, ep := range endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "V2Pulse/1.0")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		b, readErr := io.ReadAll(io.LimitReader(resp.Body, 256))
		_ = resp.Body.Close()
		if readErr == nil && resp.StatusCode == http.StatusOK {
			ip := strings.TrimSpace(string(b))
			if ip != "" && !strings.ContainsAny(ip, " \t\n<>") {
				return ip, nil
			}
		}
		lastErr = fmt.Errorf("%s status %d", ep, resp.StatusCode)
	}
	return "", lastErr
}

// QueryIPXQuality queries https://ipx.al/json directly through the proxy node,
// falling back gracefully to ip-api.com if ipx.al is temporarily unreachable.
func QueryIPXQuality(ctx context.Context, client *http.Client) (*model.IPQuality, error) {
	q, err := queryIPXDirect(ctx, client)
	if err == nil {
		return q, nil
	}
	// Fallback to ip-api.com so the user always gets country + baseline quality score
	fb, fbErr := queryIPAPIFallback(ctx, client)
	if fbErr == nil {
		return fb, nil
	}
	return nil, fmt.Errorf("ipx.al: %v; fallback: %v", err, fbErr)
}

func queryIPXDirect(ctx context.Context, client *http.Client) (*model.IPQuality, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://ipx.al/json", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "V2Pulse/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil, err
	}

	var r ipxReport
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("decode ipx.al json: %w", err)
	}
	if r.IP == "" {
		return nil, fmt.Errorf("empty ipx.al response")
	}

	grade, gradeLabel := model.ComputeGrade(r.Health.Score)
	ipType := r.Type.Verdict
	if ipType == "" {
		ipType = r.Health.IPType
	}
	if r.Type.PseudoResi {
		ipType = "pseudo"
	}
	typeLabel, defaultCeil := model.IPTypeChinese(ipType)
	ceiling := r.Health.Ceiling
	if ceiling <= 0 {
		ceiling = defaultCeil
	}

	nativeLabel := "未知"
	switch strings.ToLower(r.Native.Verdict) {
	case "native":
		nativeLabel = "原生 IP"
	case "broadcast":
		nativeLabel = "广播 IP"
	}

	dnsblHits := 0
	for _, entry := range r.DNSBL.List {
		if strings.EqualFold(entry.Status, "listed") {
			dnsblHits++
		}
	}

	items := make([]model.QualityItem, 0, len(r.Health.Items))
	for _, it := range r.Health.Items {
		items = append(items, model.QualityItem{
			Label: it.Label,
			Pts:   it.Pts,
			Src:   it.Src,
			Tag:   it.Tag,
			Note:  it.Note,
		})
	}

	cats := make([]model.QualityCategory, 0, len(r.Categories))
	riskFlags := make([]string, 0, 4)
	flagSet := make(map[string]bool)
	addFlag := func(f string) {
		if !flagSet[f] {
			flagSet[f] = true
			riskFlags = append(riskFlags, f)
		}
	}

	for _, c := range r.Categories {
		qc := model.QualityCategory{
			Key:    c.Key,
			Label:  c.Label,
			Hits:   c.Hits,
			Checks: make([]model.QualityCheck, 0, len(c.Checks)),
		}
		for _, ch := range c.Checks {
			qc.Checks = append(qc.Checks, model.QualityCheck{
				Label: ch.Label,
				Hit:   ch.Hit,
			})
			if ch.Hit != nil && *ch.Hit {
				switch ch.Label {
				case "代理", "VPN", "Tor", "滥用标记", "威胁情报名单", "伪家宽", "广播 IP", "广播IP", "邮件DNSBL":
					addFlag(strings.ReplaceAll(ch.Label, " ", ""))
				}
			}
		}
		cats = append(cats, qc)
	}
	if dnsblHits > 0 {
		addFlag(fmt.Sprintf("DNSBL %d/%d", dnsblHits, len(r.DNSBL.List)))
	}

	cc := strings.ToUpper(strings.TrimSpace(r.Location.Country))
	if cc == "" {
		cc = strings.ToUpper(strings.TrimSpace(r.Native.UseCountry))
	}

	return &model.IPQuality{
		Source:        "ipx.al",
		IP:            r.IP,
		Version:       r.Version,
		ASN:           r.ASN,
		Org:           r.Org,
		Hostname:      r.Hostname,
		CountryCode:   cc,
		City:          r.Location.City,
		Timezone:      r.Location.Timezone,
		Score:         r.Health.Score,
		Grade:         grade,
		GradeLabel:    gradeLabel,
		Ceiling:       ceiling,
		IPType:        ipType,
		IPTypeLabel:   typeLabel,
		NativeVerdict: strings.ToLower(r.Native.Verdict),
		NativeLabel:   nativeLabel,
		RegCountry:    strings.ToUpper(r.Native.RegCountry),
		UseCountry:    strings.ToUpper(r.Native.UseCountry),
		HumanPct:      r.Network.HumanPct,
		DNSBLHits:     dnsblHits,
		DNSBLTotal:    len(r.DNSBL.List),
		RiskFlags:     riskFlags,
		Items:         items,
		Categories:    cats,
		CheckedAt:     time.Now(),
	}, nil
}

type ipAPIResp struct {
	Status      string `json:"status"`
	CountryCode string `json:"countryCode"`
	City        string `json:"city"`
	Timezone    string `json:"timezone"`
	ISP         string `json:"isp"`
	Org         string `json:"org"`
	AS          string `json:"as"`
	Hosting     bool   `json:"hosting"`
	Proxy       bool   `json:"proxy"`
	Mobile      bool   `json:"mobile"`
	Query       string `json:"query"`
}

func queryIPAPIFallback(ctx context.Context, client *http.Client) (*model.IPQuality, error) {
	url := "http://ip-api.com/json/?fields=status,countryCode,city,timezone,isp,org,as,hosting,proxy,mobile,query"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "V2Pulse/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var r ipAPIResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&r); err != nil {
		return nil, err
	}
	if r.Status != "success" || r.Query == "" {
		return nil, fmt.Errorf("ip-api failed")
	}

	asn := 0
	if strings.HasPrefix(r.AS, "AS") {
		parts := strings.Fields(r.AS)
		if len(parts) > 0 {
			asn, _ = strconv.Atoi(strings.TrimPrefix(parts[0], "AS"))
		}
	}

	ipType := "isp"
	if r.Hosting {
		ipType = "hosting"
	} else if r.Mobile {
		ipType = "mobile"
	}
	typeLabel, ceiling := model.IPTypeChinese(ipType)
	score := ceiling
	items := []model.QualityItem{
		{Label: fmt.Sprintf("%s类型上限（备用源）", typeLabel), Pts: ceiling, Src: "ip-api.com"},
	}
	var flags []string
	if r.Proxy {
		score -= 8
		items = append(items, model.QualityItem{Label: "被标记为代理/VPN", Pts: -8, Src: "ip-api.com"})
		flags = append(flags, "代理")
	}
	if score < 0 {
		score = 0
	}
	grade, gradeLabel := model.ComputeGrade(score)

	org := r.Org
	if org == "" {
		org = r.ISP
	}

	return &model.IPQuality{
		Source:        "fallback",
		IP:            r.Query,
		Version:       4,
		ASN:           asn,
		Org:           org,
		CountryCode:   strings.ToUpper(r.CountryCode),
		City:          r.City,
		Timezone:      r.Timezone,
		Score:         score,
		Grade:         grade,
		GradeLabel:    gradeLabel,
		Ceiling:       ceiling,
		IPType:        ipType,
		IPTypeLabel:   typeLabel,
		NativeVerdict: "unknown",
		NativeLabel:   "需 ipx.al 核验",
		RiskFlags:     flags,
		Items:         items,
		CheckedAt:     time.Now(),
	}, nil
}
