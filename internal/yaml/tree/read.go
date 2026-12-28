package tree

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// SyntaxError is why a text is no config at all: it is not YAML, or not one
// mapping.
type SyntaxError struct {
	// Line is where to look, or 0 when it is no single place.
	Line    int
	Message string
}

func (e *SyntaxError) Error() string {
	if e.Line == 0 {
		return "YAML 语法错误：" + e.Message
	}
	return fmt.Sprintf("YAML 语法错误（第 %d 行）：%s", e.Line, e.Message)
}

// Read reads the one document a config is.
func Read(text []byte) (*yaml.Node, error) {
	if Values(text) > MaxValues {
		return nil, &SyntaxError{0, ErrTooMuch.Error()}
	}
	doc, err := decodeYAML(text)
	if _, ok := errors.AsType[*SyntaxError](err); err == nil || ok {
		return doc, err
	}
	return nil, explain(text, err)
}

func decodeYAML(text []byte) (*yaml.Node, error) {
	var doc, next yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(text))
	if err := dec.Decode(&doc); err == io.EOF {
		// An empty text is an empty config.
		return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{NewMapping()}}, nil
	} else if err != nil {
		return nil, err
	}
	// Mihomo reads the first document and nothing after it.
	if err := dec.Decode(&next); err == nil {
		return nil, &SyntaxError{next.Line, "一份配置只能有一个 YAML 文档，请删除这里的“---”和之后的内容"}
	} else if err != io.EOF {
		return nil, err
	}
	return &doc, nil
}

const (
	openQuote   = "found unexpected end of stream"
	openBracket = "did not find expected ',' or ']'"
	openBrace   = "did not find expected ',' or '}'"
)

// What the parser says about the mistakes people make, in the panel's words.
var plainly = map[string]string{
	openQuote:   "引号未闭合",
	openBracket: "方括号未闭合，或其中的内容有误",
	openBrace:   "花括号未闭合，或其中的内容有误",
	"did not find expected alphabetic or numeric character":        "以 * 或 & 开头的内容请用引号包裹；锚点名称只能包含英文字母、数字、- 和 _",
	"mapping values are not allowed in this context":               "冒号的位置无效，请检查缩进，或用引号包裹含有冒号的值",
	"block sequence entries are not allowed in this context":       "列表的位置无效，请检查缩进",
	"could not find expected ':'":                                  "键的后面缺少冒号",
	"did not find expected key":                                    "缩进未对齐",
	"did not find expected '-' indicator":                          "缩进未对齐",
	"did not find expected node content":                           "有多余的内容",
	"found character that cannot start any token":                  "内容以特殊字符开头，请用引号包裹；缩进只能使用空格",
	"found a tab character that violates indentation":              "不能用 Tab 缩进，请改用空格",
	"found a tab character where an indentation space is expected": "不能用 Tab 缩进，请改用空格",
	"found unknown escape character":                               "双引号中的转义（\\）无效，请改用单引号",
	"control characters are not allowed":                           "有看不见的控制字符",
}

var parserSays = regexp.MustCompile(`(?s)^yaml: (?:line (\d+): )?(.*)$`)

// explain turns an error of the parser into plain words, and finds its line.
// The parser gives the one where what it was reading began, which may be the
// whole text, counts some lines from zero, and leaves the first one out.
func explain(text []byte, err error) *SyntaxError {
	says := func(err error) (line int, message string) {
		if err == nil {
			return 0, ""
		}
		m := parserSays.FindStringSubmatch(err.Error())
		if m == nil {
			return 0, err.Error()
		}
		line, _ = strconv.Atoi(m[1])
		return line, m[2]
	}
	line, message := says(err)
	lines := bytes.SplitAfter(text, []byte("\n"))
	// Whether the text up to a line has the mistake already.
	until := func(n int) bool {
		_, err := decodeYAML(bytes.Join(lines[:n], nil))
		_, m := says(err)
		return m == message
	}
	if slices.Contains([]string{openQuote, openBracket, openBrace}, message) {
		// Where it was opened. Only for what the first line opens, the
		// parser gives another one.
		if message != openQuote {
			line++
		}
		if line < 1 || line > len(lines) || until(line-1) {
			line = 1
		}
	} else {
		line = 1 + sort.Search(len(lines)-1, func(i int) bool { return until(i + 1) })
	}
	if said, ok := plainly[message]; ok {
		message = said
	} else if name, ok := strings.CutPrefix(message, "unknown anchor '"); ok {
		message = "锚点“" + strings.TrimSuffix(name, "' referenced") + "”未定义"
	}
	return &SyntaxError{line, message}
}
