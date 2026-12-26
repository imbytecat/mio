package pattern

import (
	"strings"
	"testing"
	"time"

	"github.com/dlclark/regexp2"
)

func TestCompile(t *testing.T) {
	for expr, want := range map[string]string{
		`香港(`:         "正则表达式「香港(」有误：括号未闭合",
		`a)`:          "有多余的右括号",
		`[a`:          "方括号未闭合",
		`\x{41`:       "花括号未闭合",
		`(?#a`:        "注释未闭合",
		`*a`:          "* + ? 前面缺少内容",
		`a**`:         "* + ? {} 不能连用",
		`a{3,1}`:      "重复次数的范围颠倒",
		`(?P<a>b)`:    "不支持 (?P 开头的括号",
		`(?<1a>b)`:    "分组的名称无效",
		`(a)\2`:       "没有第 2 个分组",
		`\k<b>`:       "没有名为 b 的分组",
		`a\`:          `末尾的 \ 后面缺少内容`,
		`\y`:          `不支持 \y`,
		`\x4`:         `\x 或 \u 后面的十六进制数字不够`,
		`\p`:          `\p 后面需要写 {类别}`,
		`\p{Chinese}`: `\p{} 中的类别不存在`,
		`[z-a]`:       "字符范围 z-a 的先后颠倒",
		`[a-\d]`:      `字符范围中不能使用 \d`,
	} {
		_, err := Compile(expr, regexp2.None)
		if err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: %v, want %s", expr, err, want)
		}
	}
	for _, expr := range []string{`香港|HK`, `^(?!.*(?:IPv6|过期))`, `(?<=IEPL )\d+`, `(?i)hk`} {
		if _, err := Compile(expr, regexp2.None); err != nil {
			t.Errorf("%s: %v", expr, err)
		}
	}
}

func TestPatience(t *testing.T) {
	re, err := Compile(`^(\w+\s?)*$`, regexp2.None)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if ok, _ := re.MatchString(strings.Repeat("a", 64) + "!"); ok || time.Since(start) > 5*time.Second {
		t.Errorf("matches: %v, after %v", ok, time.Since(start))
	}
}
