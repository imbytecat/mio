package engine

import (
	"cmp"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

type location struct {
	Country string `json:"country"`
	Code    string `json:"countryCode"`
	City    string `json:"location"`
	Host    string `json:"connectionName"`
	Port    int    `json:"-"`
}

func (l location) name() string { return l.Country + "・" + l.City }

var catalogHost = regexp.MustCompile(`(?i)^[a-z0-9-]+(\.[a-z0-9-]+)+$`)
var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

func flag(code string) string {
	region, err := language.ParseRegion(code)
	if err != nil || !region.IsCountry() || !countryCode.MatchString(code) {
		return ""
	}
	const offset = '🇦' - 'A'
	return string(rune(code[0])+offset) + string(rune(code[1])+offset)
}

// PrivateVPN provides country names rather than country codes.
var catalogCodes = func() map[string]string {
	names := map[string]string{"Hong Kong": "HK", "Taiwan": "TW", "South Korea": "KR", "United States": "US"}
	for _, region := range language.Supported.Regions() {
		if region.IsCountry() {
			names[display.English.Regions().Name(region)] = region.String()
		}
	}
	return names
}()

func countries(s Source) ([]string, error) {
	raw, ok := s.Params["countries"]
	if !ok {
		return []string{"France", "Germany", "Hong Kong", "Singapore", "Taiwan", "United States"}, nil
	}
	var list []string
	data, err := json.Marshal(raw)
	if err != nil || json.Unmarshal(data, &list) != nil || len(list) == 0 {
		return nil, errors.New("请至少选择一个国家")
	}
	for i, item := range list {
		list[i] = strings.TrimSpace(item)
		if list[i] == "" {
			return nil, errors.New("国家名称不能为空")
		}
	}
	return list, nil
}

func catalogNodes(s Source, body string) ([]Node, error) {
	selected, err := countries(s)
	if err != nil {
		return nil, err
	}
	surf := s.Adapter == "surfshark"
	var places []location
	if surf {
		places, err = surfsharkLocations(body)
	} else {
		places, err = privateVPNLocations(body)
	}
	if err != nil {
		return nil, err
	}
	places = slices.DeleteFunc(places, func(l location) bool {
		return !slices.Contains(selected, l.Country) || l.City == "" || !catalogHost.MatchString(l.Host) || l.Port <= 0 || l.Port > 65535
	})
	if len(places) == 0 {
		return nil, errors.New("所选国家没有可用的服务器，请检查国家的英文名称")
	}
	slices.SortFunc(places, func(a, b location) int {
		if surf {
			if order := cmp.Compare(a.Code, b.Code); order != 0 {
				return order
			}
		}
		return cmp.Or(cmp.Compare(a.Country, b.Country), cmp.Compare(a.City, b.City), cmp.Compare(a.Host, b.Host))
	})
	repeats := map[string]int{}
	for _, l := range places {
		repeats[l.name()]++
	}
	nodes := make([]Node, 0, len(places))
	for _, l := range places {
		name := l.name()
		if repeats[name] > 1 {
			first, _, _ := strings.Cut(l.Host, ".")
			name += "・" + first
		}
		if f := flag(l.Code); f != "" {
			name = f + " " + name
		}
		node := Node{
			"name": name, "type": "socks5", "server": l.Host, "port": l.Port,
			"username": param(s, "username"), "password": param(s, "password"),
		}
		if surf {
			node["type"] = "http"
			node["tls"] = true
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

func surfsharkLocations(body string) ([]location, error) {
	var records []json.RawMessage
	if json.Unmarshal([]byte(body), &records) != nil || records == nil {
		return nil, errors.New("Surfshark 的服务器目录应为 JSON 列表")
	}
	var places []location
	for _, data := range records {
		var l location
		if json.Unmarshal(data, &l) != nil {
			continue
		}
		l.Country = strings.TrimSpace(l.Country)
		l.Code = strings.TrimSpace(l.Code)
		l.City = strings.TrimSpace(l.City)
		l.Host = strings.TrimSpace(l.Host)
		l.Port = 443
		if countryCode.MatchString(l.Code) {
			places = append(places, l)
		}
	}
	return places, nil
}

// Match the table by its header, even when ports move between columns.
func privateVPNLocations(body string) ([]location, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
	if err != nil {
		return nil, errors.New("无法读取 PrivateVPN 服务器列表")
	}
	for _, table := range doc.Find("table").EachIter() {
		port, host, place := -1, -1, -1
		var places []location
		for _, row := range table.Find("tr").EachIter() {
			cells := goquery.Map(row.ChildrenFiltered("td, th"), func(_ int, cell *goquery.Selection) string {
				return strings.Join(strings.Fields(cell.Text()), " ")
			})
			if port < 0 {
				host = slices.Index(cells, "Hostname")
				place = slices.Index(cells, "Country / City")
				if host >= 0 && place >= 0 {
					port = slices.Index(cells, "Socks5 Proxy")
				}
				continue
			}
			if len(cells) <= max(host, place, port) {
				continue
			}
			country, city, ok := strings.Cut(cells[place], " - ")
			p, err := strconv.Atoi(cells[port])
			if !ok || err != nil {
				continue
			}
			places = append(places, location{Country: country, Code: catalogCodes[country], City: city, Host: cells[host], Port: p})
		}
		if port >= 0 {
			return places, nil
		}
	}
	return nil, errors.New("PrivateVPN 列表中没有找到包含位置、主机和 SOCKS5 端口的表格")
}
