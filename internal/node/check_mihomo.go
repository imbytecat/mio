package node

import (
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"math"
	"slices"
	"strings"
)

// What the settings of the types only Mihomo has may say. Mihomo builds all of
// its nodes when it starts, these too, so one that is incomplete keeps it from
// starting like any other.

func checkShadowQUIC(n Node) error {
	list, _ := n["quic-versions"].([]any)
	for _, v := range list {
		if !oneOf("v1 1 rfc9000 rfc-9000 v2 2 rfc9369 rfc-9369", settingKey(Str(v))) {
			return about("quic-versions", unsupported("QUIC 版本 "+Str(v)))
		}
	}
	return nil
}

func checkSudoku(n Node) error {
	if err := lacks(n, "", "key"); err != nil {
		return err
	}
	if rate, _ := n["padding-rate"].(float64); rate < 0 || rate > 1 {
		return about("padding-rate", errors.New("padding-rate 需要在 0 到 1 之间"))
	}
	if Str(n["server-key"]) != "" {
		return checkSudoku2(n)
	}
	for _, key := range []string{"udp-mode", "conns"} {
		if v := Str(n[key]); v != "" && (v != "0" || key == "udp-mode") {
			return about(key, errors.New(key+" 只用于 Sudoku v2，需要同时填写 server-key"))
		}
	}
	if v := lower(n, "aead-method"); v != "" && !oneOf("aes-128-gcm chacha20-poly1305 none", v) {
		return about("aead-method", unsupported("加密方式 "+v))
	}
	laidOut, ok := sudokuTable(lower(n, "table-type"))
	if !ok {
		return about("table-type", unsupported("table-type "+Str(n["table-type"])))
	}
	layouts, _ := n["custom-tables"].([]any)
	if len(layouts) == 0 {
		layouts = []any{n["custom-table"]}
	}
	for _, v := range layouts {
		s := strings.ToLower(strings.ReplaceAll(Str(v), " ", ""))
		if laidOut && s != "" && (len(s) != 8 || strings.Count(s, "x") != 2 || strings.Count(s, "p") != 2 || strings.Count(s, "v") != 4) {
			return about("custom-table", invalid("custom-table", Str(v)))
		}
	}
	// What the mapping has wins over the settings beside it.
	mask, _ := n["httpmask"].(map[string]any)
	said := func(within string, beside ...string) string {
		s := Str(mask[within])
		for _, key := range beside {
			if s == "" {
				s = Str(n[key])
			}
		}
		return s
	}
	if v := strings.ToLower(said("mode", "http-mask-mode")); v != "" && !oneOf("legacy stream poll auto ws", v) {
		return about("http-mask-mode", unsupported("HTTP 伪装模式 "+v))
	}
	if v := strings.ToLower(said("multiplex", "http-mask-multiplex", "multiplex")); v != "" && !oneOf("off auto on", v) {
		return about("multiplex", unsupported("多路复用 "+v))
	}
	if v := said("path-root", "path-root"); v != "" && !isSegment(strings.Trim(v, "/")) {
		return about("path-root", invalid("path-root", v))
	}
	return nil
}

// checkSudoku2 checks the second version, where the server and each of its
// users have a pair of keys. It has HTTP only as a mapping, with less in it.
func checkSudoku2(n Node) error {
	var pair [2][]byte
	for i, key := range []string{"key", "server-key"} {
		b, ok := key32(strings.TrimSpace(Str(n[key])))
		if !ok {
			return about(key, errors.New("Sudoku v2 的 "+key+" 无效，需要是 32 字节的 Base64"))
		}
		pair[i], n[key] = b, base64.RawURLEncoding.EncodeToString(b)
	}
	own, notKey := ecdh.X25519().NewPrivateKey(pair[0])
	server, notKey2 := ecdh.X25519().NewPublicKey(pair[1])
	if err := errors.Join(notKey, notKey2); err != nil {
		return about("server-key", err)
	}
	// Some keys lead to the same secret with any other one.
	if _, err := own.ECDH(server); err != nil {
		return about("server-key", errors.New("Sudoku v2 的 server-key 无效"))
	}
	if v := lower(n, "table-type"); v != "" && !oneOf("ascii prefer_ascii entropy prefer_entropy", v) {
		return about("table-type", unsupported("Sudoku v2 的 table-type "+v))
	}
	mode := lower(n, "udp-mode")
	if mode != "" && !oneOf("on off force", mode) {
		return about("udp-mode", unsupported("udp-mode "+mode))
	}
	if mask, ok := n["httpmask"].(map[string]any); ok && !Bool(mask["disable"]) {
		for _, key := range []string{"mode", "path-root", "multiplex"} {
			if Str(mask[key]) != "" {
				return about("httpmask."+key, unsupported("Sudoku v2 的 httpmask."+key))
			}
		}
		if host := Str(mask["host"]); strings.Contains(host, "/") {
			return about("httpmask.host", invalid("httpmask.host", host, "域名"))
		}
		if mode == "force" && !Bool(mask["tls"]) {
			return about("httpmask.tls", errors.New("udp-mode 为 force 时，httpmask 需要开启 tls"))
		}
	}
	return within(n, limit{"conns", 1, math.MaxInt16})
}

// sudokuTable reads what the bytes look like: one way for both directions, or
// one for each. laidOut tells whether a layout of one's own counts, which
// text in ASCII has no room for.
func sudokuTable(s string) (laidOut, ok bool) {
	up, down := s, s
	if ways, each := strings.CutPrefix(s, "up_"); each {
		if up, down, ok = strings.Cut(ways, "_down_"); !ok {
			return false, false
		}
	}
	for _, way := range []string{up, down} {
		switch way {
		case "", "entropy", "prefer_entropy":
			laidOut = true
		case "ascii", "prefer_ascii":
		default:
			return false, false
		}
	}
	return laidOut, true
}

// isSegment tells whether text is one part of a path, of plain letters.
func isSegment(s string) bool {
	return s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") == ""
}

func checkTrustTunnel(n Node) error {
	need := "h2"
	if Bool(n["quic"]) {
		need = "h3"
	}
	if list, _ := n["alpn"].([]any); len(list) > 0 && !slices.Contains(list, any(need)) {
		return about("alpn", errors.New("alpn 需要有 "+need))
	}
	return checkTLS(n, true, nil)
}
