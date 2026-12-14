package engine

// Name is a stable reference for URLs and other objects. Title is editable.
type Source struct {
	Name    string         `yaml:"name" json:"name,omitempty" jsonschema:"新建时省略，编辑时填写已有 ID"`
	Title   string         `yaml:"title,omitempty" json:"title,omitempty"`
	Adapter string         `yaml:"adapter" json:"adapter"`
	Role    string         `yaml:"role" json:"role"`
	Label   string         `yaml:"label,omitempty" json:"label,omitempty"`
	Note    string         `yaml:"note,omitempty" json:"note,omitempty"`
	Include []string       `yaml:"include,omitempty" json:"include,omitempty"`
	Exclude []string       `yaml:"exclude,omitempty" json:"exclude,omitempty"`
	Params  map[string]any `yaml:"params" json:"params"`
}

type Subscription struct {
	Name     string    `yaml:"name" json:"name,omitempty" jsonschema:"新建时省略，编辑时填写已有 ID"`
	Title    string    `yaml:"title,omitempty" json:"title,omitempty"`
	Policy   string    `yaml:"policy" json:"policy"`
	Sources  []string  `yaml:"sources" json:"sources"`
	Groups   Selection `yaml:"groups" json:"groups,omitzero" jsonschema:"附加代理组，省略时包含所有组。规则和前置代理依赖自动加入"`
	Sections Selection `yaml:"sections" json:"sections,omitzero" jsonschema:"分流分组 ID，按全局顺序生成，省略时包含所有分组"`
}

// Field describes adapter-specific controls. Parameter validation stays in
// SourceURL, so the editor, document import and refresh use the same rules.
type Field struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Input   string `json:"input"`
	Initial any    `json:"initial"`
}
type Adapter struct {
	Name      string  `json:"name"`
	Title     string  `json:"title"`
	Kind      string  `json:"kind"`
	FixedRole string  `json:"fixedRole"`
	Fields    []Field `json:"fields"`
}

var adapters = func() []Adapter {
	defaults, _ := countries(Source{})
	catalog := []Field{
		{"username", "服务用户名", "text", ""},
		{"password", "服务密码", "password", ""},
		{"countries", "国家（英文，逗号分隔）", "list", defaults},
	}
	aliases, _ := lines(Source{})
	return []Adapter{
		{"clash", "订阅链接", "url", "", []Field{
			{"url", "订阅地址", "url", ""},
			{"preset", "处理预设", "preset", map[string]string{"justmysocks": "JustMySocks · 按线路编号重命名"}},
			{"names", "自定义线路名称", "pairs", aliases},
		}},
		{"nodes", "自定义节点", "nodes", "", []Field{{"text", "节点内容", "code", ""}}},
		{"surfshark", "Surfshark", "account", "exit", catalog},
		{"privatevpn", "PrivateVPN", "account", "exit", catalog},
	}
}()

func Adapters() []Adapter { return adapters }
