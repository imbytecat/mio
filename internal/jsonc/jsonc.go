// Package jsonc reads JSON as people write it for sing-box: with comments, and
// with a comma behind the last entry.
package jsonc

import (
	"encoding/json"
	"regexp"
)

var (
	// lead is all that can stand in front of JSON.
	lead = regexp.MustCompile(`^(?:\s+|(?://|#).*(?:\n|$)|/\*(?s:.*?)\*/)*`)
	// These find texts too, to pass over what is in them.
	comments = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|//.*|#.*|/\*(?s:.*?)\*/`)
	commas   = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|,\s*[\]}]`)
)

// Body is what a text has behind the blanks and comments it begins with.
func Body(text []byte) []byte { return text[len(lead.Find(text)):] }

// Strict is an object or a list without what JSON does not have, or nil when a
// text is neither.
func Strict(text []byte) []byte {
	if body := Body(text); len(body) == 0 || body[0] != '{' && body[0] != '[' {
		return nil
	}
	for _, extra := range []*regexp.Regexp{comments, commas} {
		if json.Valid(text) {
			return text
		}
		text = extra.ReplaceAllFunc(text, func(found []byte) []byte {
			switch found[0] {
			case '"':
				return found
			case ',':
				return found[len(found)-1:]
			}
			return []byte(" ")
		})
	}
	if !json.Valid(text) {
		return nil
	}
	return text
}
