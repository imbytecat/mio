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
	Name    string   `yaml:"name" json:"name,omitempty" jsonschema:"新建时省略，编辑时填写已有 ID"`
	Title   string   `yaml:"title,omitempty" json:"title,omitempty"`
	Policy  string   `yaml:"policy" json:"policy"`
	Sources []string `yaml:"sources" json:"sources"`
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
		{"clash", "订阅地址", "", []Field{{"url", "订阅地址", "password", ""}}},
		{"nodes", "分享链接 / YAML / Base64", "", []Field{{"text", "节点内容", "code", ""}}},
		{"justmysocks", "JustMySocks", "", []Field{{"serviceId", "服务 ID", "text", ""}, {"subscriptionId", "订阅 ID", "password", ""}, {"names", "线路名称", "pairs", aliases}}},
		{"surfshark", "Surfshark", "exit", catalog},
		{"privatevpn", "PrivateVPN", "exit", catalog},
	}
}()

func Adapters() []Adapter { return adapters }
