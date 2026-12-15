package node

import (
	"slices"
	"strings"
	"testing"

	"github.com/dlclark/regexp2"
)

func TestDetectRegion(t *testing.T) {
	for name, want := range map[string]string{
		"香港 01":                "HK",
		"🇭🇰 香港 IPLC":           "HK",
		"HK01":                 "HK",
		"Hong Kong 02":         "HK",
		"HONGKONG-BGP":         "HK",
		"广港 IEPL 01":           "HK",
		"中国香港 01":              "HK",
		"香港 中国移动 CMI":          "HK",
		"China Mobile HK":      "HK",
		"台湾 HiNet":             "TW",
		"TW-01":                "TW",
		"澳门 01":                "MO",
		"日本 东京 01":             "JP",
		"JP Tokyo":             "JP",
		"沪日 IEPL":              "JP",
		"新加坡 01":               "SG",
		"SG01":                 "SG",
		"美国 洛杉矶":               "US",
		"US-LA-01":             "US",
		"US-CA 洛杉矶":            "US",
		"美西 01":                "US",
		"United States 03":     "US",
		"韩国 首尔":                "KR",
		"英国 伦敦":                "GB",
		"UK 01":                "GB",
		"CA-01":                "CA",
		"澳洲 01":                "AU",
		"印度尼西亚 01":             "ID",
		"印度 孟买":                "IN",
		"Amsterdam NL":         "NL",
		"回国 01":                "CN",
		"美国 (香港中转)":            "US",
		"Germany Frankfurt 01": "DE",
		"CN2 GIA 美国 01":        "US",
		"China Telecom CN2 日本": "JP",
	} {
		r, ok := DetectRegion(name)
		if !ok || r.Code != want {
			t.Errorf("DetectRegion(%q) = %s, %v; want %s", name, r.Code, ok, want)
		}
	}
	// Notices and words that only look like codes.
	for _, name := range []string{"剩余流量：100 GB", "套餐到期：2026-12-31", "官网 example.com",
		"Expire in 30 days", "AUTO", "Indiana", "距离下次重置剩余：12 天", "IPLC 01"} {
		if r, ok := DetectRegion(name); ok {
			t.Errorf("DetectRegion(%q) = %s", name, r.Code)
		}
	}
}

func TestRegionPatterns(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range Regions {
		if seen[r.Code] {
			t.Errorf("%s listed twice", r.Code)
		}
		seen[r.Code] = true
		if r.Flag != FlagOf(r.Code) || !strings.HasPrefix(r.Pattern, r.Flag+"|") {
			t.Errorf("%s: flag %q, pattern %q", r.Code, r.Flag, r.Pattern)
		}
		// Browsers only understand inline options at the start.
		if strings.Contains(r.Pattern, "(?i") || strings.Contains(r.Pattern, `\`) {
			t.Errorf("%s: %s", r.Code, r.Pattern)
		}
		re := regexp2.MustCompile(r.Pattern, regexp2.None)
		if ok, _ := re.MatchString(r.Flag + " 01"); !ok {
			t.Errorf("%s does not match its flag", r.Code)
		}
	}
	if _, err := ParsePatterns(Notices); err != nil {
		t.Error(err)
	}
}

func TestStripFlags(t *testing.T) {
	for name, want := range map[string][2]string{
		"🇭🇰 香港 01":  {"香港 01", "🇭🇰"},
		"香港 01 🇭🇰":  {"香港 01", "🇭🇰"},
		"🇭🇰香港":      {"香港", "🇭🇰"},
		"香港🇭🇰01":    {"香港01", "🇭🇰"},
		"🇺🇸🇭🇰 中转":   {"中转", "🇺🇸"},
		"香港 01":     {"香港 01", ""},
		"🏳️‍🌈 剩余流量": {"🏳️‍🌈 剩余流量", ""},
	} {
		bare, first := StripFlags(name)
		if bare != want[0] || first != want[1] {
			t.Errorf("StripFlags(%q) = %q, %q; want %q, %q", name, bare, first, want[0], want[1])
		}
	}
}

func TestProcessFlags(t *testing.T) {
	nodes := []Node{
		{"name": "香港 01", "type": "ss"},
		{"name": "日本 02 🇯🇵", "type": "ss"},
		{"name": "🇸🇬 IPLC", "type": "ss"},
		{"name": "剩余流量 10GB", "type": "ss"},
		{"name": "🇺🇸", "type": "ss"},
		{"name": "🇨🇳 台湾Z01 | IEPL", "type": "ss"},
		{"name": "🌏 香港 03", "type": "ss"},
		{"name": "🔥🇯🇵 CN2 GIA", "type": "ss"},
		{"name": "🎮 游戏 01", "type": "ss"},
		{"name": "🏳️‍🌈 剩余流量", "type": "ss"},
	}
	names := func(mode string) []string {
		out, err := Process(nodes, Rules{Flag: mode, Override: map[string]any{"additional-prefix": "A | "}})
		if err != nil {
			t.Fatal(err)
		}
		var list []string
		for _, o := range out {
			list = append(list, Str(o.Node["name"]))
		}
		return list
	}
	if got, want := names(FlagAdd), []string{"🇭🇰 A | 香港 01", "🇯🇵 A | 日本 02", "🇸🇬 A | IPLC", "A | 剩余流量 10GB", "A | 🇺🇸",
		"🇹🇼 A | 台湾Z01 | IEPL", "🇭🇰 A | 香港 03", "🇯🇵 A | CN2 GIA", "A | 🎮 游戏 01", "A | 🏳️‍🌈 剩余流量"}; !slices.Equal(got, want) {
		t.Errorf("add:\n got %q\nwant %q", got, want)
	}
	if got, want := names(FlagRemove), []string{"A | 香港 01", "A | 日本 02", "A | IPLC", "A | 剩余流量 10GB", "A | 🇺🇸",
		"A | 台湾Z01 | IEPL", "A | 🌏 香港 03", "A | 🔥CN2 GIA", "A | 🎮 游戏 01", "A | 🏳️‍🌈 剩余流量"}; !slices.Equal(got, want) {
		t.Errorf("remove:\n got %q\nwant %q", got, want)
	}
	if got, want := names(""), []string{"A | 香港 01", "A | 日本 02 🇯🇵", "A | 🇸🇬 IPLC", "A | 剩余流量 10GB", "A | 🇺🇸",
		"A | 🇨🇳 台湾Z01 | IEPL", "A | 🌏 香港 03", "A | 🔥🇯🇵 CN2 GIA", "A | 🎮 游戏 01", "A | 🏳️‍🌈 剩余流量"}; !slices.Equal(got, want) {
		t.Errorf("keep:\n got %q\nwant %q", got, want)
	}
}
