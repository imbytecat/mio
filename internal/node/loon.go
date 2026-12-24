package node

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
)

// parseLoon reads one `Name = Type,server,port,…` line of Loon, where the
// secrets come in place and settings follow as key=value.
func parseLoon(pl proxyLine) (Node, error) {
	switch pl.typ {
	case "wireguard":
		return loonWireGuard(pl)
	case "http", "https", "socks5":
		return lineProxy(pl)
	}
	// How many arguments are written without a key.
	count := map[string]int{"shadowsocks": 4, "shadowsocksr": 4, "vmess": 4, "vless": 3, "trojan": 3,
		"hysteria2": 3, "anytls": 3}[pl.typ]
	if count == 0 {
		return nil, fmt.Errorf("无法识别的节点类型 %s", pl.typ)
	}
	n, more, f, err := pl.start(count)
	if err != nil {
		return nil, err
	}
	secret := more[len(more)-1]
	if secret == "" {
		return nil, errors.New("缺少密码")
	}
	switch pl.typ {
	case "shadowsocks":
		n["type"], n["cipher"], n["password"] = "ss", more[0], secret
		f.copy(n, "udp-over-tcp:bool udp-over-tcp-version:int")
		err = linePlugin(n, f, f.str("obfs-name"))
	case "shadowsocksr":
		n["type"], n["cipher"], n["password"], n["protocol"], n["obfs"] = "ssr", more[0], secret, "origin", "plain"
		f.copy(n, "protocol protocol-param obfs obfs-param")
	case "vmess":
		n["cipher"], n["uuid"] = more[0], secret
		f.copy(n, "alterid:int>alterId")
		err = loonStream(n, f, f.on("over-tls"))
	case "vless":
		// Some exports write the encryption in front, `none:uuid`.
		set(n, "uuid", secret[strings.LastIndex(secret, ":")+1:])
		f.copy(n, "flow")
		err = loonStream(n, f, f.on("over-tls"))
	case "trojan":
		n["password"] = secret
		err = loonStream(n, f, !f.off("over-tls"))
	case "hysteria2":
		err = lineHysteria2(n, f, secret, loonTLS(f, true))
	case "anytls":
		n["password"] = secret
		f.copy(n, "idle-session-timeout:int")
		err = loonTLS(f, true).apply(n)
	}
	return finishLine(n, f, err)
}

// loonTLS is lineTLS where a public key means REALITY, which needs TLS.
func loonTLS(f *fields, on bool) tlsSpec {
	t := lineTLS(f, on)
	t.on = t.on || t.publicKey != ""
	return t
}

// loonStream sets the transport and TLS of vmess, vless and trojan, which
// Loon writes alike.
func loonStream(n Node, f *fields, tls bool) error {
	t := transport{kind: strings.ToLower(f.str("transport")), path: f.str("path")}
	if host := f.str("host"); host != "" {
		t.hosts = []string{host}
	}
	t.service = cmp.Or(f.str("service-name", "grpc-service-name"), t.path)
	return finish(n, loonTLS(f, tls), t)
}

func loonWireGuard(pl proxyLine) (Node, error) {
	f, err := kvFields(pl.args)
	if err != nil {
		return nil, err
	}
	n := Node{"name": pl.name}
	f.copy(n, "private-key mtu:int keepalive:int>persistent-keepalive")
	peers, err := linePeers(n, f.str("peers"))
	if err != nil {
		return nil, err
	}
	return finishLine(n, f, wireguard(n, []string{f.str("interface-ip"), f.str("interface-ipv6")},
		append(f.list(",", "dns"), f.list(",", "dnsv6")...), peers))
}
