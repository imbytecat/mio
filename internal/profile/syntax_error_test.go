package profile

import (
	"errors"
	"strings"
	"testing"
)

func TestSyntaxErrors(t *testing.T) {
	const anchor = "以 * 或 & 开头的内容请用引号包裹；锚点名称只能包含英文字母、数字、- 和 _"
	for _, tt := range []struct {
		text string
		line int
		want string
	}{
		{"x: &默认 {a: 1}\n", 1, anchor},
		{"x: &a.b {a: 1}\ny: *a.b\n", 1, anchor},
		{"x: *none\n", 1, "锚点「none」未定义"},
		{"x:\n  - *.lan\n", 2, anchor},
		{"x:\n  *.lan: 1\n", 2, anchor},
		{"x:\n  a: 1\n   b: 2\ny: 1\n", 3, "冒号的位置无效，请检查缩进，或用引号包裹含有冒号的值"},
		{"x: a: b\ny: 1\n", 1, "冒号的位置无效，请检查缩进，或用引号包裹含有冒号的值"},
		{"x:\n  a: 1\n b: 2\ny: 1\n", 3, "缩进未对齐"},
		{"x:\n  - a\n - b\ny: 1\n", 3, "缩进未对齐"},
		{"x: 1\nnonsense\ny: 1\n", 2, "键的后面缺少冒号"},
		{"x: 1\ny: - a\n", 2, "列表的位置无效，请检查缩进"},
		{"x:\n\ta: 1\n", 2, "内容以特殊字符开头，请用引号包裹；缩进只能使用空格"},
		{"x: 1\ny: @a\nz: 1\n", 2, "内容以特殊字符开头，请用引号包裹；缩进只能使用空格"},
		{"x: 1\ny: \"a\nz: 1\n\nw: 1\n", 2, "引号未闭合"},
		{"x: \"a\n  b\"\ny: 'a\nz: 1\n", 3, "引号未闭合"},
		{"x: 1\ny: [a, b\nz: 1\n", 2, "方括号未闭合，或其中的内容有误"},
		{"x: [a,\n  b]\ny: {a: 1\nz: 1\n", 3, "花括号未闭合，或其中的内容有误"},
		{"x: 1\ny: \"a\\/b\"\n", 2, "双引号中的转义（\\）无效，请改用单引号"},
		{"x: 1\ny: a\u0001b\n", 2, "存在不可见的控制字符"},
		{"x: 1\n---\ny: 1\n", 2, "一份配置只能有一个 YAML 文档，请删除这里的「---」和之后的内容"},
		{"x: 1\n---\n\ty: [\n", 3, "内容以特殊字符开头，请用引号包裹；缩进只能使用空格"},
		// What no one is likely to write is left as the parser says it.
		{"x: 1\ny: !<a b\nz: 1\n", 2, "did not find the expected '>'"},
	} {
		// It is found wherever in a config it is.
		for _, before := range []string{"", "# mine\n", "mode: rule\ndns:\n  enable: true\n  # x\n  nameserver: [1.1.1.1]\n"} {
			_, err := Parse([]byte(before + tt.text))
			e, ok := errors.AsType[*SyntaxError](err)
			if line := tt.line + strings.Count(before, "\n"); !ok || e.Line != line || e.Message != tt.want {
				t.Errorf("%q after %q: %v, want line %d: %s", tt.text, before, err, line, tt.want)
			}
		}
	}
	for text, want := range map[string]string{
		"# mine\n- a\n- b\n": "YAML 语法错误（第 2 行）：配置顶层必须为键值映射",
		"just words":         "YAML 语法错误（第 1 行）：配置顶层必须为键值映射",
	} {
		if _, err := Parse([]byte(text)); err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %s", text, err, want)
		}
	}
}
