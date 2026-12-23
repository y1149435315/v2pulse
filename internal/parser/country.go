package parser

import (
	"regexp"
	"strings"
)

type CountryInfo struct {
	Code string
	Name string
	Flag string
}

var countryTable = map[string]CountryInfo{
	"HK": {Code: "HK", Name: "香港", Flag: "🇭🇰"},
	"TW": {Code: "TW", Name: "台湾", Flag: "🇹🇼"},
	"MO": {Code: "MO", Name: "澳门", Flag: "🇲🇴"},
	"JP": {Code: "JP", Name: "日本", Flag: "🇯🇵"},
	"SG": {Code: "SG", Name: "新加坡", Flag: "🇸🇬"},
	"US": {Code: "US", Name: "美国", Flag: "🇺🇸"},
	"KR": {Code: "KR", Name: "韩国", Flag: "🇰🇷"},
	"GB": {Code: "GB", Name: "英国", Flag: "🇬🇧"},
	"DE": {Code: "DE", Name: "德国", Flag: "🇩🇪"},
	"FR": {Code: "FR", Name: "法国", Flag: "🇫🇷"},
	"NL": {Code: "NL", Name: "荷兰", Flag: "🇳🇱"},
	"CA": {Code: "CA", Name: "加拿大", Flag: "🇨🇦"},
	"AU": {Code: "AU", Name: "澳大利亚", Flag: "🇦🇺"},
	"NZ": {Code: "NZ", Name: "新西兰", Flag: "🇳🇿"},
	"IN": {Code: "IN", Name: "印度", Flag: "🇮🇳"},
	"MY": {Code: "MY", Name: "马来西亚", Flag: "🇲🇾"},
	"TH": {Code: "TH", Name: "泰国", Flag: "🇹🇭"},
	"VN": {Code: "VN", Name: "越南", Flag: "🇻🇳"},
	"PH": {Code: "PH", Name: "菲律宾", Flag: "🇵🇭"},
	"ID": {Code: "ID", Name: "印度尼西亚", Flag: "🇮🇩"},
	"TR": {Code: "TR", Name: "土耳其", Flag: "🇹🇷"},
	"RU": {Code: "RU", Name: "俄罗斯", Flag: "🇷🇺"},
	"UA": {Code: "UA", Name: "乌克兰", Flag: "🇺🇦"},
	"CH": {Code: "CH", Name: "瑞士", Flag: "🇨🇭"},
	"SE": {Code: "SE", Name: "瑞典", Flag: "🇸🇪"},
	"NO": {Code: "NO", Name: "挪威", Flag: "🇳🇴"},
	"FI": {Code: "FI", Name: "芬兰", Flag: "🇫🇮"},
	"DK": {Code: "DK", Name: "丹麦", Flag: "🇩🇰"},
	"IT": {Code: "IT", Name: "意大利", Flag: "🇮🇹"},
	"ES": {Code: "ES", Name: "西班牙", Flag: "🇪🇸"},
	"PT": {Code: "PT", Name: "葡萄牙", Flag: "🇵🇹"},
	"PL": {Code: "PL", Name: "波兰", Flag: "🇵🇱"},
	"IE": {Code: "IE", Name: "爱尔兰", Flag: "🇮🇪"},
	"AT": {Code: "AT", Name: "奥地利", Flag: "🇦🇹"},
	"BE": {Code: "BE", Name: "比利时", Flag: "🇧🇪"},
	"CZ": {Code: "CZ", Name: "捷克", Flag: "🇨🇿"},
	"LU": {Code: "LU", Name: "卢森堡", Flag: "🇱🇺"},
	"RO": {Code: "RO", Name: "罗马尼亚", Flag: "🇷🇴"},
	"BR": {Code: "BR", Name: "巴西", Flag: "🇧🇷"},
	"AR": {Code: "AR", Name: "阿根廷", Flag: "🇦🇷"},
	"CL": {Code: "CL", Name: "智利", Flag: "🇨🇱"},
	"MX": {Code: "MX", Name: "墨西哥", Flag: "🇲🇽"},
	"CO": {Code: "CO", Name: "哥伦比亚", Flag: "🇨🇴"},
	"AE": {Code: "AE", Name: "阿联酋", Flag: "🇦🇪"},
	"IL": {Code: "IL", Name: "以色列", Flag: "🇮🇱"},
	"ZA": {Code: "ZA", Name: "南非", Flag: "🇿🇦"},
	"NG": {Code: "NG", Name: "尼日利亚", Flag: "🇳🇬"},
	"EG": {Code: "EG", Name: "埃及", Flag: "🇪🇬"},
	"CN": {Code: "CN", Name: "中国", Flag: "🇨🇳"},
	"IS": {Code: "IS", Name: "冰岛", Flag: "🇮🇸"},
	"EE": {Code: "EE", Name: "爱沙尼亚", Flag: "🇪🇪"},
	"LV": {Code: "LV", Name: "拉脱维亚", Flag: "🇱🇻"},
	"LT": {Code: "LT", Name: "立陶宛", Flag: "🇱🇹"},
	"GR": {Code: "GR", Name: "希腊", Flag: "🇬🇷"},
	"HU": {Code: "HU", Name: "匈牙利", Flag: "🇭🇺"},
	"BG": {Code: "BG", Name: "保加利亚", Flag: "🇧🇬"},
	"KZ": {Code: "KZ", Name: "哈萨克斯坦", Flag: "🇰🇿"},
	"PK": {Code: "PK", Name: "巴基斯坦", Flag: "🇵🇰"},
	"KH": {Code: "KH", Name: "柬埔寨", Flag: "🇰🇭"},
	"AQ": {Code: "AQ", Name: "南极", Flag: "🇦🇶"},
}

// CountryByCode normalizes an ISO-3166 alpha-2 code into CountryInfo.
func CountryByCode(code string) CountryInfo {
	c := strings.ToUpper(strings.TrimSpace(code))
	if c == "UK" {
		c = "GB"
	}
	if info, ok := countryTable[c]; ok {
		return info
	}
	if len(c) == 2 && c[0] >= 'A' && c[0] <= 'Z' && c[1] >= 'A' && c[1] <= 'Z' {
		return CountryInfo{
			Code: c,
			Name: c,
			Flag: flagFromCode(c),
		}
	}
	return CountryInfo{Code: "UN", Name: "未知地区", Flag: "🌐"}
}

func flagFromCode(code string) string {
	if len(code) != 2 {
		return "🌐"
	}
	r1 := rune(0x1F1E6) + rune(code[0]-'A')
	r2 := rune(0x1F1E6) + rune(code[1]-'A')
	return string([]rune{r1, r2})
}

type countryPattern struct {
	code string
	re   *regexp.Regexp
}

var remarkPatterns = []countryPattern{
	{code: "HK", re: regexp.MustCompile(`(?i)香港|港|hong\s*kong|\bhk\b|\bhkg\b`)},
	{code: "TW", re: regexp.MustCompile(`(?i)台湾|台灣|台北|高雄|台中|taiwan|taipei|\btw\b|\btpe\b`)},
	{code: "JP", re: regexp.MustCompile(`(?i)日本|东京|東京|大阪|埼玉|福冈|名古屋|japan|tokyo|osaka|\bjp\b|\btyo\b|\bnrt\b|\bkix\b`)},
	{code: "SG", re: regexp.MustCompile(`(?i)新加坡|狮城|獅城|坡县|singapore|\bsg\b|\bsin\b`)},
	{code: "US", re: regexp.MustCompile(`(?i)美国|美國|美西|美东|洛杉矶|圣何塞|硅谷|西雅图|纽约|芝加哥|达拉斯|迈阿密|凤凰城|波特兰|united\s*states|america|los\s*angeles|san\s*jose|seattle|new\s*york|dallas|silicon|chicago|miami|ashburn|virginia|oregon|california|\bus\b|\busa\b|\blax\b|\bsjc\b|\bsea\b|\bnyc\b|\bord\b`)},
	{code: "KR", re: regexp.MustCompile(`(?i)韩国|韓國|首尔|首爾|春川|korea|seoul|\bkr\b|\bicn\b`)},
	{code: "GB", re: regexp.MustCompile(`(?i)英国|英國|伦敦|倫敦|曼彻斯特|britain|england|london|united\s*kingdom|\buk\b|\bgb\b|\blhr\b`)},
	{code: "DE", re: regexp.MustCompile(`(?i)德国|德國|法兰克福|法蘭克福|柏林|慕尼黑|germany|frankfurt|berlin|\bde\b|\bfra\b`)},
	{code: "FR", re: regexp.MustCompile(`(?i)法国|法國|巴黎|马赛|france|paris|\bfr\b|\bcdg\b`)},
	{code: "NL", re: regexp.MustCompile(`(?i)荷兰|荷蘭|阿姆斯特丹|netherlands|holland|amsterdam|\bnl\b|\bams\b`)},
	{code: "CA", re: regexp.MustCompile(`(?i)加拿大|多伦多|温哥华|蒙特利尔|canada|toronto|vancouver|montreal|\bca\b|\byyz\b|\byvr\b`)},
	{code: "AU", re: regexp.MustCompile(`(?i)澳大利亚|澳洲|悉尼|墨尔本|australia|sydney|melbourne|\bau\b|\bsyd\b`)},
	{code: "IN", re: regexp.MustCompile(`(?i)印度|孟买|班加罗尔|新德里|india|mumbai|bangalore|\bin\b|\bbom\b`)},
	{code: "MY", re: regexp.MustCompile(`(?i)马来西亚|馬來西亞|吉隆坡|malaysia|kuala\s*lumpur|\bmy\b|\bkul\b`)},
	{code: "TH", re: regexp.MustCompile(`(?i)泰国|泰國|曼谷|thailand|bangkok|\bth\b|\bbkk\b`)},
	{code: "VN", re: regexp.MustCompile(`(?i)越南|河内|胡志明|vietnam|hanoi|\bvn\b`)},
	{code: "PH", re: regexp.MustCompile(`(?i)菲律宾|菲律賓|马尼拉|philippines|manila|\bph\b`)},
	{code: "ID", re: regexp.MustCompile(`(?i)印尼|印度尼西亚|雅加达|indonesia|jakarta|\bid\b`)},
	{code: "TR", re: regexp.MustCompile(`(?i)土耳其|伊斯坦布尔|turkey|istanbul|\btr\b`)},
	{code: "RU", re: regexp.MustCompile(`(?i)俄罗斯|俄羅斯|莫斯科|圣彼得堡|russia|moscow|\bru\b`)},
	{code: "CH", re: regexp.MustCompile(`(?i)瑞士|苏黎世|日内瓦|switzerland|zurich|\bch\b`)},
	{code: "SE", re: regexp.MustCompile(`(?i)瑞典|斯德哥尔摩|sweden|stockholm|\bse\b`)},
	{code: "IT", re: regexp.MustCompile(`(?i)意大利|米兰|罗马|italy|milan|rome|\bit\b`)},
	{code: "ES", re: regexp.MustCompile(`(?i)西班牙|马德里|spain|madrid|\bes\b`)},
	{code: "PL", re: regexp.MustCompile(`(?i)波兰|华沙|poland|warsaw|\bpl\b`)},
	{code: "IE", re: regexp.MustCompile(`(?i)爱尔兰|都柏林|ireland|dublin|\bie\b`)},
	{code: "BR", re: regexp.MustCompile(`(?i)巴西|圣保罗|brazil|sao\s*paulo|\bbr\b`)},
	{code: "AR", re: regexp.MustCompile(`(?i)阿根廷|布宜诺斯艾利斯|argentina|\bar\b`)},
	{code: "MX", re: regexp.MustCompile(`(?i)墨西哥|mexico|\bmx\b`)},
	{code: "AE", re: regexp.MustCompile(`(?i)阿联酋|迪拜|dubai|uae|\bae\b`)},
	{code: "IL", re: regexp.MustCompile(`(?i)以色列|特拉维夫|israel|\bil\b`)},
	{code: "ZA", re: regexp.MustCompile(`(?i)南非|约翰内斯堡|south\s*africa|\bza\b`)},
	{code: "NZ", re: regexp.MustCompile(`(?i)新西兰|奥克兰|new\s*zealand|auckland|\bnz\b`)},
	{code: "MO", re: regexp.MustCompile(`(?i)澳门|澳門|macau|macao|\bmo\b`)},
	{code: "FI", re: regexp.MustCompile(`(?i)芬兰|赫尔辛基|finland|helsinki|\bfi\b`)},
	{code: "NO", re: regexp.MustCompile(`(?i)挪威|奥斯陆|norway|oslo|\bno\b`)},
	{code: "AT", re: regexp.MustCompile(`(?i)奥地利|维也纳|austria|vienna|\bat\b`)},
	{code: "UA", re: regexp.MustCompile(`(?i)乌克兰|基辅|ukraine|kyiv|\bua\b`)},
	{code: "LU", re: regexp.MustCompile(`(?i)卢森堡|luxembourg|\blu\b`)},
	{code: "NG", re: regexp.MustCompile(`(?i)尼日利亚|拉各斯|nigeria|\bng\b`)},
}

// DetectCountryFromRemark infers country from flag emojis or node name keywords.
func DetectCountryFromRemark(name string) CountryInfo {
	// 1. Check Regional Indicator flag emoji pair (U+1F1E6..U+1F1FF)
	runes := []rune(name)
	for i := 0; i < len(runes)-1; i++ {
		if runes[i] >= 0x1F1E6 && runes[i] <= 0x1F1FF && runes[i+1] >= 0x1F1E6 && runes[i+1] <= 0x1F1FF {
			c1 := byte('A' + (runes[i] - 0x1F1E6))
			c2 := byte('A' + (runes[i+1] - 0x1F1E6))
			code := string([]byte{c1, c2})
			return CountryByCode(code)
		}
	}

	// 2. Match Chinese / English / IATA patterns
	for _, p := range remarkPatterns {
		if p.re.MatchString(name) {
			return CountryByCode(p.code)
		}
	}
	return CountryByCode("UN")
}
