package node

import (
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/dlclark/regexp2"
)

// Region is a country or area nodes are named after.
type Region struct {
	// Code is the ISO 3166-1 alpha-2 code.
	Code string
	Flag string
	Name string
	// Pattern matches the names of nodes in the region: the flag, Chinese
	// and English names (capitalized or in capitals), cities and the usual
	// codes. It is written for Mihomo's filters and works in browsers too,
	// so it has no inline options.
	Pattern string
}

// Upper-case codes only: lower-case "in" or "us" are words in notices
// like "expire in 3 days". GB is a size, ID and IT are words, so Britain,
// Indonesia and Italy go by UK, IDN and ITA; CA after US- is California,
// CN2 is a China Telecom line to anywhere, and AT&T a carrier.
var regionDefs = []struct{ code, name, zh, en, codes string }{
	{"HK", "香港", "香港|[广深沪京莞]港", "Hong ?[Kk]ong", "HK|HKG"},
	{"TW", "台湾", "台湾|台灣|臺灣|台北|臺北|新北|(?<!平)台中(?![转轉继繼])|高雄|彰化", "Taiwan|Taipei", "TW|TWN"},
	{"JP", "日本", "日本|东京|東京|大阪|埼玉|名古屋|[广深沪京]日", "Japan|Tokyo|Osaka", "JP|JPN"},
	{"KR", "韩国", "韩国|韓國|首尔|首爾|春川|[广深沪京]韩", "(?<!North ?)Korea|Seoul", "KR|KOR"},
	{"SG", "新加坡", "新加坡|狮城|獅城|[广深沪京莞]新(?![西疆])", "Singapore", "SG|SGP"},
	{"US", "美国", "美国|美國|美西|美东|美東|洛杉矶|洛杉磯|圣何塞|硅谷|西雅图|芝加哥|纽约|紐約|达拉斯|[广深沪京]美",
		"United ?States|(?<!(?:South|Latin|Central) ?)America|Los ?Angeles|San ?Jose|Silicon ?Valley|Seattle|Chicago|New ?York|Dallas", "US|USA"},
	{"GB", "英国", "英国|英國|伦敦|倫敦|曼彻斯特", "United ?Kingdom|Britain|England|London|Manchester", "UK|GBR"},
	{"DE", "德国", "德国|德國|法兰克福|法蘭克福|杜塞尔多夫|柏林", "Germany|Deutschland|Frankfurt|Berlin|Dusseldorf|Düsseldorf", "DE|DEU"},
	{"FR", "法国", "法国|法國|巴黎|马赛", "France|Paris|Marseille", "FR|FRA"},
	{"NL", "荷兰", "荷兰|荷蘭|阿姆斯特丹", "Netherlands|Holland|Amsterdam", "NL|NLD"},
	{"CA", "加拿大", "加拿大|多伦多|多倫多|温哥华|溫哥華|蒙特利尔|蒙特利爾|枫叶|楓葉", "Canada|Toronto|Vancouver|Montreal", "(?<!US[-_ ])CA|CAN"},
	{"AU", "澳大利亚", "澳大利亚|澳大利亞|澳洲|悉尼|雪梨|墨尔本|墨爾本", "Australia|Sydney|Melbourne", "AU|AUS"},
	{"RU", "俄罗斯", "(?<!白)俄(?:罗斯|羅斯)|莫斯科|圣彼得堡|伯力|新西伯利亚", "Russia|Moscow", "RU|RUS"},
	{"MO", "澳门", "澳门|澳門", "Maca[uo]", "MO"},
	{"NZ", "新西兰", "新西兰|新西蘭|紐西蘭|奥克兰", "New ?Zealand|Auckland", "NZ|NZL"},
	{"IN", "印度", "印度(?!尼西亚|尼西亞|洋)|孟买|孟買|班加罗尔", "India(?!na|n Ocean)|Mumbai|Bangalore", "IN|IND"},
	{"ID", "印度尼西亚", "印尼|印度尼西亚|印度尼西亞|雅加达|雅加達", "Indonesia|Jakarta", "IDN"},
	{"TH", "泰国", "泰国|泰國|曼谷", "Thailand|Bangkok", "TH|THA"},
	{"VN", "越南", "越南|胡志明|河内|河內", "Vietnam|Viet Nam|Hanoi", "VN|VNM"},
	{"PH", "菲律宾", "菲律宾|菲律賓|马尼拉|馬尼拉", "Philippines|Manila", "PH|PHL"},
	{"MY", "马来西亚", "马来西亚|馬來西亞|大马(?!士革)|吉隆坡", "Malaysia|Kuala ?Lumpur", "MY|MYS"},
	{"KH", "柬埔寨", "柬埔寨|金边", "Cambodia|Phnom ?Penh", "KH|KHM"},
	{"KZ", "哈萨克斯坦", "哈萨克斯坦|哈薩克", "Kazakhstan", "KZ|KAZ"},
	{"TR", "土耳其", "土耳其|伊斯坦布尔|伊斯坦堡", "Turkey|Türkiye|Turkiye|Istanbul", "TR|TUR"},
	{"AE", "阿联酋", "阿联酋|阿聯酋|迪拜|杜拜", "United ?Arab ?Emirates|Dubai", "UAE|ARE"},
	{"IL", "以色列", "以色列", "Israel", "ISR"},
	{"IT", "意大利", "意大利|義大利|米兰|米蘭|罗马(?!尼亚)|羅馬(?!尼亞)", "Italy|Milan", "ITA"},
	{"ES", "西班牙", "西班牙|马德里", "Spain|Madrid", "ES|ESP"},
	{"CH", "瑞士", "瑞士|苏黎世|蘇黎世", "Switzerland|Zurich", "CHE"},
	{"AT", "奥地利", "奥地利|奧地利|维也纳", "Austria|Vienna", "AT(?!&)|AUT"},
	{"SE", "瑞典", "瑞典|斯德哥尔摩", "Sweden|Stockholm", "SE|SWE"},
	{"NO", "挪威", "挪威|奥斯陆", "Norway|Oslo", "NOR"},
	{"FI", "芬兰", "芬兰|芬蘭|赫尔辛基", "Finland|Helsinki", "FI|FIN"},
	{"PL", "波兰", "波兰|波蘭|华沙", "Poland|Warsaw", "PL|POL"},
	{"UA", "乌克兰", "乌克兰|烏克蘭|基辅", "Ukraine|Kyiv|Kiev", "UA|UKR"},
	{"IE", "爱尔兰", "爱尔兰|愛爾蘭|都柏林", "Ireland|Dublin", "IRL"},
	{"BR", "巴西", "巴西|圣保罗|聖保羅", "Brazil|Sao ?Paulo|São ?Paulo", "BR|BRA"},
	{"AR", "阿根廷", "阿根廷", "Argentina", "AR|ARG"},
	{"MX", "墨西哥", "墨西哥", "Mexico", "MX|MEX"},
	{"CL", "智利", "智利", "Chile", "CHL"},
	{"ZA", "南非", "南非|约翰内斯堡", "South ?Africa|Johannesburg", "ZA|ZAF"},
	{"EG", "埃及", "埃及|开罗", "Egypt|Cairo", "EG|EGY"},
	{"NG", "尼日利亚", "尼日利亚|尼日利亞", "Nigeria", "NG|NGA"},
	// Back to China, not lines through Chinese carriers or to its south.
	{"CN", "中国", "回国|回國|中国(?![-_ (（]*(?:[香台澳]|移动|联通|电信))|中國(?![-_ (（]*(?:[香台臺澳]|移動|聯通|電信))",
		"China(?![-_ (（]*(?:Mobile|Unicom|Telecom|Hong|Taiwan|Taipei|Maca[uo]|HK|TW|MO))", "CN(?!2|[-_ (（]*(?:HK|TW|MO))|CHN"},
}

// Regions lists the regions Mio recognizes, the most used first.
var Regions = func() []Region {
	out := make([]Region, len(regionDefs))
	for i, d := range regionDefs {
		flag := flagOf(d.code)
		parts := []string{flag, d.zh}
		if d.code == "CN" {
			// Nodes in Hong Kong, Taiwan and Macau have it as well. What else
			// the name says may stand on either side.
			parts[0] += "(?<!^(?=.*(?:[香台臺澳]|Hong|HONG|Tai[wp]|TAI[WP]|Maca|MACA|(?:HK|TW|MO)(?![A-Za-z]))).*)"
		}
		// The classes for one letter in both cases are two of a kind then.
		for _, en := range []string{d.en, strings.ReplaceAll(strings.ToUpper(d.en), "[KK]", "K")} {
			if !slices.Contains(parts, en) {
				parts = append(parts, en)
			}
		}
		parts = append(parts, "(?<![A-Za-z])(?:"+d.codes+")(?![A-Za-z])")
		out[i] = Region{Code: d.code, Flag: flag, Name: d.name, Pattern: strings.Join(parts, "|")}
	}
	return out
}()

// Notices matches what subscription services put among nodes to tell
// traffic left, expiry or their website.
const Notices = "剩余|到期|过期|有效期|重置|官网|网址|网站|客服|频道|公告|TG群|电报群|交流群|[Ee]xpire|EXPIRE|[Tt]raffic|TRAFFIC"

var notice = sync.OnceValue(func() *regexp2.Regexp { return regexp2.MustCompile(Notices, regexp2.None) })

// IsNotice reports whether an entry with this name is news rather than a node.
func IsNotice(name string) bool { return match(notice(), name) }

// flagOf is the flag emoji of a region code.
func flagOf(code string) string {
	var b strings.Builder
	for _, c := range strings.ToUpper(code) {
		b.WriteRune(0x1F1E6 + c - 'A')
	}
	return b.String()
}

var regionPatterns = sync.OnceValue(func() []*regexp2.Regexp {
	out := make([]*regexp2.Regexp, len(Regions))
	for i, r := range Regions {
		out[i] = regexp2.MustCompile(r.Pattern, regexp2.None)
	}
	return out
})

// detectRegion finds the region a name says, the one mentioned first when
// it says several. With another one, China is where the line starts.
func detectRegion(name string) (Region, bool) {
	best, at := -1, 0
	for i, re := range regionPatterns() {
		if best >= 0 && Regions[i].Code == "CN" {
			continue
		}
		m, err := re.FindStringMatch(name)
		if err != nil || m == nil {
			continue
		}
		if best < 0 || m.Index < at {
			best, at = i, m.Index
		}
	}
	if best < 0 {
		return Region{}, false
	}
	return Regions[best], true
}

func regional(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }

// stripFlags removes country flags from a name, with the spaces that
// separated them, and returns the first one removed.
func stripFlags(name string) (bare, first string) {
	rs := []rune(name)
	var b strings.Builder
	for i := 0; i < len(rs); i++ {
		if !regional(rs[i]) {
			b.WriteRune(rs[i])
			continue
		}
		start := i
		for i+1 < len(rs) && regional(rs[i+1]) {
			i++
		}
		if first == "" && i > start {
			first = string(rs[start : start+2])
		}
		for i+1 < len(rs) && (unicode.IsSpace(rs[i+1]) || rs[i+1] == 0xFE0F) {
			i++
		}
	}
	return strings.TrimSpace(b.String()), first
}

// Flag modes of a Processing.
const (
	// FlagAdd puts the flag of the region a name says in front of it, in
	// place of the flag or emoji it came with, which services get wrong.
	// A name that says no region keeps its own flag, moved to the front.
	FlagAdd = "add"
	// FlagRemove takes flags out of names.
	FlagRemove = "remove"
)

// emojiPart reports whether r is part of an emoji: a symbol, or a character
// that joins, tags or varies one.
func emojiPart(r rune) bool {
	return unicode.Is(unicode.So, r) || r == 0x200D || r == 0x20E3 ||
		(r >= 0xFE00 && r <= 0xFE0F) || (r >= 0x1F3FB && r <= 0x1F3FF) ||
		(r >= 0xE0020 && r <= 0xE007F)
}

// flagged applies a flag mode to a name, returning the name without its
// flag and the flag to put in front.
func flagged(name, mode string) (string, string) {
	if mode != FlagAdd && mode != FlagRemove {
		return name, ""
	}
	bare, flag := stripFlags(name)
	if bare == "" {
		return name, ""
	}
	if mode == FlagRemove {
		return bare, ""
	}
	// The emoji a name starts with sit where the flag goes.
	text := strings.TrimLeftFunc(bare, func(r rune) bool { return emojiPart(r) || unicode.IsSpace(r) })
	if text == "" {
		text = bare
	}
	if r, ok := detectRegion(text); ok {
		return text, r.Flag
	}
	if flag == "" {
		return name, ""
	}
	return text, flag
}
