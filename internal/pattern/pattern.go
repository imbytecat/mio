// Package pattern reads the regular expressions of configs: .NET's, with
// lookarounds and the like, which is what Mihomo takes.
package pattern

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
	"github.com/dlclark/regexp2/syntax"
)

// patience is how long an expression may look at one text. Some take for
// ever to find that they do not match.
const patience = 100 * time.Millisecond

// Compile reads an expression. The error names it and says what is wrong.
func Compile(expr string, options regexp2.RegexOptions) (*regexp2.Regexp, error) {
	re, err := regexp2.Compile(expr, options)
	if err != nil {
		return nil, fmt.Errorf("正则表达式「%s」有误：%s", expr, explain(err))
	}
	re.MatchTimeout = patience
	return re, nil
}

// What the package says about the mistakes people make, in the panel's words.
var plainly = map[syntax.ErrorCode]string{
	syntax.ErrMissingParen:          "括号未闭合",
	syntax.ErrUnexpectedParen:       "有多余的右括号",
	syntax.ErrUnterminatedBracket:   "方括号未闭合",
	syntax.ErrMissingBrace:          "花括号未闭合",
	syntax.ErrUnterminatedComment:   "注释未闭合",
	syntax.ErrMissingRepeatArgument: "* + ? 前面缺少内容",
	syntax.ErrInvalidRepeatOp:       "* + ? {} 不能连用",
	syntax.ErrInvalidRepeatSize:     "重复次数的范围颠倒",
	syntax.ErrUnrecognizedGrouping:  "不支持 (%s 开头的括号",
	syntax.ErrInvalidGroupName:      "分组的名称无效",
	syntax.ErrUndefinedBackRef:      "没有第 %v 个分组",
	syntax.ErrUndefinedNameRef:      "没有名为 %v 的分组",
	syntax.ErrIllegalEndEscape:      `末尾的 \ 后面缺少内容`,
	syntax.ErrUnrecognizedEscape:    `不支持 \%s`,
	syntax.ErrTooFewHex:             `\x 或 \u 后面的十六进制数字不够`,
	syntax.ErrIncompleteSlashP:      `\p 后面需要写 {类别}`,
	syntax.ErrMalformedSlashP:       `\p 后面需要写 {类别}`,
	syntax.ErrUnknownSlashP:         `\p{} 中的类别不存在`,
	syntax.ErrReversedCharRange:     "字符范围 %c-%c 的先后颠倒",
	syntax.ErrBadClassInCharRange:   `字符范围中不能使用 \%c`,
}

func explain(err error) string {
	wrong, ok := errors.AsType[*syntax.Error](err)
	if !ok {
		return err.Error()
	}
	text := plainly[wrong.Code]
	if text == "" {
		text = wrong.Code.String()
	}
	if strings.Contains(text, "%") {
		text = fmt.Sprintf(text, wrong.Args...)
	}
	return text
}
