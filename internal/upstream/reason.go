package upstream

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"syscall"

	"github.com/imbytecat/mio/internal/download"
)

// The numbers systems have for what may become of a connection. Those of
// Windows are its own.
var (
	refused     = []syscall.Errno{syscall.ECONNREFUSED, 10061}
	interrupted = []syscall.Errno{syscall.ECONNRESET, syscall.ECONNABORTED, syscall.EPIPE, 10053, 10054}
	unreachable = []syscall.Errno{syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.ENETDOWN, syscall.EHOSTDOWN, 10050, 10051, 10064, 10065}
)

// saying has the causes that are nothing but a text.
var saying = []struct{ text, reason string }{
	{"server gave HTTP response to HTTPS client", "服务器未使用 HTTPS，请检查地址是否应以 http:// 开头"},
	{"malformed HTTP response", "服务器的响应不是 HTTP"},
	{"Proxy Authentication Required", "代理需要用户名和密码"},
	{"username/password authentication failed", "代理的用户名或密码不正确"},
}

// proxyOf is the proxy a client sends a request through, if any.
func proxyOf(client *http.Client, r *http.Request) *url.URL {
	if t, ok := client.Transport.(*transport); ok && t.Proxy != nil {
		proxy, _ := t.Proxy(r)
		return proxy
	}
	return nil
}

// unanswered says why there is no answer to a request, and who gave none: the
// server or the proxy. That one is either the download's own or the one the
// environment names, where nobody may think of it.
func unanswered(r *http.Request, proxy *url.URL, own bool, err error) string {
	name, through := "代理", ""
	if !own {
		name = "环境变量指定的代理"
	}
	if proxy != nil {
		through = "通过" + name
	}
	var step *net.OpError
	switch {
	case errors.Is(err, download.ErrInside):
		// Nobody has been asked.
		return download.ErrInside.Error()
	case errors.Is(err, context.DeadlineExceeded), errors.Is(r.Context().Err(), context.DeadlineExceeded):
		return through + "连接超时"
	case errors.As(err, &step) && step.Op == "proxyconnect":
		return "无法连接" + name + "：" + reason(step.Err)
	}
	return through + "无法连接：" + reason(err)
}

// tryProxy is what may help when a server cannot be reached, or does not answer
// those who come from here. Only the sources of nodes can have a proxy of their
// own.
const tryProxy = "设置下载代理"

// apart reports whether it is the way to a server that is broken, so that
// another one may get there.
func apart(err error) bool {
	return os.IsTimeout(err) || errors.Is(err, io.EOF) || errors.As(err, new(syscall.Errno)) || errors.As(err, new(*net.DNSError))
}

// answered says what came instead of the content. direct is for a download that
// could go through a proxy, but does not.
func answered(status int, direct bool) string {
	text := fmt.Sprintf("服务器返回 HTTP %d", status)
	switch {
	case status == http.StatusForbidden && direct:
		return text + "，请检查链接或" + tryProxy
	case status == http.StatusForbidden:
		return text + "，请检查链接"
	case status == http.StatusUnauthorized, status == http.StatusNotFound, status == http.StatusGone:
		return text + "，链接可能已失效"
	case status >= http.StatusInternalServerError:
		return text + "，服务暂时不可用"
	}
	return text
}

// reason says why there is no answer from an address. The error itself has
// the address in it, which may hold a token.
func reason(err error) string {
	var number syscall.Errno
	errors.As(err, &number)
	var lookup *net.DNSError
	var certificate *tls.CertificateVerificationError
	var alert tls.AlertError
	switch {
	case errors.As(err, &lookup) && lookup.IsNotFound:
		return "域名不存在"
	case errors.As(err, &lookup):
		return "域名解析失败"
	case errors.Is(err, context.DeadlineExceeded), os.IsTimeout(err):
		return "超时"
	case slices.Contains(refused, number):
		return "连接被拒绝"
	case slices.Contains(unreachable, number):
		return "网络不可达"
	case slices.Contains(interrupted, number), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "连接被中断"
	case errors.As(err, &certificate):
		return distrust(certificate)
	case errors.As(err, &alert):
		return "TLS 握手失败"
	}
	for _, s := range saying {
		if strings.Contains(err.Error(), s.text) {
			return s.reason
		}
	}
	return lastPart(err.Error())
}

// distrust says what is wrong with a certificate.
func distrust(err error) string {
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, new(x509.HostnameError)):
		return "证书与域名不匹配"
	case errors.As(err, new(x509.UnknownAuthorityError)):
		return "证书不受信任"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "证书已过期或尚未生效"
	}
	return "证书无效"
}

// lastPart keeps the cause of an error and drops what it is wrapped in.
func lastPart(message string) string {
	if i := strings.LastIndex(message, ": "); i >= 0 {
		message = message[i+2:]
	}
	if runes := []rune(message); len(runes) > 100 {
		message = string(runes[:100]) + "…"
	}
	return message
}
