package target

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	armor "encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/kerneltest"
)

// Some nodes are networks. Here sing-box is on the other side of one, where
// inside.test is a name for it that no other server knows, and hands what
// comes for its address there to this machine.

func TestNetworksInMihomo(t *testing.T)  { joinNetworks(t, Mihomo) }
func TestNetworksInSingBox(t *testing.T) { joinNetworks(t, SingBox) }

func joinNetworks(t *testing.T, target *Target) {
	r := newReader(t, target)
	kerneltest.SingBox.Program(t)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "inside") }))
	t.Cleanup(web.Close)
	webPort := web.Listener.Addr().(*net.TCPAddr).Port
	echo, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { echo.Close() })
	go func() {
		packet := make([]byte, 1500)
		for {
			n, from, err := echo.ReadFrom(packet)
			if err != nil {
				return
			}
			echo.WriteTo(append([]byte("back "), packet[:n]...), from)
		}
	}()
	elsewhere := nameServer(t, near, func(string) string { return "unknown" })

	key := func(n byte) (private, public string) {
		k, err := ecdh.X25519().NewPrivateKey(bytes.Repeat([]byte{n}, 32))
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(k.Bytes()), base64.StdEncoding.EncodeToString(k.PublicKey().Bytes())
	}
	here, hereToOthers := key(8)
	there, thereToOthers := key(16)
	ca := newAuthority(t)
	server, serverKey := ca.issue(t, x509.ExtKeyUsageServerAuth)
	client, clientKey := ca.issue(t, x509.ExtKeyUsageClientAuth)
	static := "-----BEGIN OpenVPN Static key V1-----\n" + strings.Repeat("0123456789abcdef0123456789abcdef\n", 16) + "-----END OpenVPN Static key V1-----"

	for _, c := range []struct {
		name string
		// there is the endpoint on the other side, and node the way to it.
		there map[string]any
		node  map[string]any
	}{
		{"WireGuard", map[string]any{"type": "wireguard", "address": "10.7.0.1/24", "private_key": there,
			"peers": []any{map[string]any{"public_key": hereToOthers, "allowed_ips": "10.7.0.2/32"}}},
			map[string]any{"type": "wireguard", "ip": "10.7.0.2", "private-key": here, "public-key": thereToOthers}},
		{"OpenVPN with a password", map[string]any{"type": "openvpn-server", "network": "udp", "address": "10.7.0.1/24",
			"users": []any{map[string]any{"username": "me", "password": "p:w"}},
			"tls": map[string]any{"certificate": server, "key": serverKey, "verify_client_certificate": "none",
				"control_wrap": map[string]any{"type": "tls_crypt", "key": static}}},
			map[string]any{"type": "openvpn", "username": "me", "password": "p:w", "ca": ca.text, "tls-crypt": static}},
		// It has the older ways, as many servers do, and Mihomo's idea of how packets are signed.
		{"OpenVPN with a certificate", map[string]any{"type": "openvpn-server", "network": "tcp", "address": "10.7.0.1/24", "auth": "SHA256",
			"data_ciphers": []string{"AES-256-CBC"}, "tls": map[string]any{"certificate": server, "key": serverKey, "client_certificate": ca.text,
				"control_wrap": map[string]any{"type": "tls_auth", "key": static, "direction": "server"}}},
			map[string]any{"type": "openvpn", "proto": "tcp", "cipher": "AES-256-CBC", "ca": ca.text, "cert": client, "key": clientKey,
				"tls-auth": static, "key-direction": "1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			port, back, proxy := kerneltest.FreePort(t), kerneltest.FreePort(t), kerneltest.FreePort(t)
			c.there["tag"], c.there["listen_port"] = "net", port
			if c.there["type"] != "wireguard" {
				c.there["listen"] = "127.0.0.1"
			}
			other := inText(t, map[string]any{
				"dns": map[string]any{"servers": []any{map[string]any{"type": "hosts", "tag": "names", "predefined": map[string]any{"inside.test": "10.7.0.1"}}}},
				// What comes in here goes to the other end of the network.
				"inbounds":  []any{map[string]any{"type": "mixed", "tag": "back", "listen": "127.0.0.1", "listen_port": back}},
				"endpoints": []any{c.there},
				"outbounds": []any{map[string]any{"type": "direct", "tag": "machine"}},
				"route": map[string]any{"final": "net", "rules": []any{map[string]any{"inbound": "net", "port": 53, "action": "hijack-dns"},
					map[string]any{"inbound": "net", "outbound": "machine"}}},
			})
			listens := func(port int) func() bool {
				return func() bool {
					conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
					if err == nil {
						conn.Close()
					}
					return err == nil
				}
			}
			kerneltest.SingBox.Start(t, t.TempDir(), []byte(other), listens(back))

			for key, value := range map[string]any{"name": "net", "server": "127.0.0.1", "port": port, "udp": true, "remote-dns-resolve": true, "dns": []string{"10.7.0.1"}} {
				c.node[key] = value
			}
			out, _, err := target.Render(planned(t, fmt.Sprintf(`
mixed-port: %d
tun: {enable: false}
dns: {enable: true, nameserver: [%s]}
proxies: [%s]
rules: ["DOMAIN,inside.test,net", "MATCH,DIRECT"]
`, proxy, elsewhere, inText(t, c.node)), r.geoBase))
			if err != nil {
				t.Fatal(err)
			}
			r.kernel.Start(t, t.TempDir(), out, listens(proxy))

			// It may take a moment to get in.
			got := ""
			for deadline := time.Now().Add(15 * time.Second); got != "inside" && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
				got = getThrough(proxy, fmt.Sprintf("inside.test:%d", webPort))
			}
			if got != "inside" {
				t.Fatalf("the way in: %s", got)
			}
			if got := sendThrough(t, proxy, "inside.test", echo.LocalAddr().(*net.UDPAddr).Port, "hello"); got != "back hello" {
				t.Errorf("the way in over UDP: %q", got)
			}
			// Whoever is there must not get to what listens on the device.
			if got := getThrough(back, fmt.Sprintf("10.7.0.2:%d", webPort)); got == "inside" {
				t.Error("the way back is open")
			}
		})
	}
}

func inText(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// getThrough asks a host for its page through a proxy of this machine, and
// gives what is on it, or why there is none.
func getThrough(proxy int, host string) string {
	client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
		Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", proxy)})}}
	res, err := client.Get("http://" + host + "/")
	if err != nil {
		return err.Error()
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		return res.Status
	}
	return string(body)
}

// sendThrough sends a packet to a name through a SOCKS5 proxy of this machine,
// and gives the answer.
func sendThrough(t *testing.T, proxy int, name string, port int, text string) string {
	t.Helper()
	control, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", proxy))
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	control.SetDeadline(time.Now().Add(10 * time.Second))
	answer := make([]byte, 12)
	control.Write([]byte{5, 1, 0})
	if _, err := io.ReadFull(control, answer[:2]); err != nil {
		t.Fatal(err)
	}
	control.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0})
	if _, err := io.ReadFull(control, answer[:10]); err != nil || answer[1] != 0 || answer[3] != 1 {
		t.Fatal("no UDP", answer, err)
	}
	conn, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", binary.BigEndian.Uint16(answer[8:10])))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	packet := append([]byte{0, 0, 0, 3, byte(len(name))}, name...)
	packet = append(binary.BigEndian.AppendUint16(packet, uint16(port)), text...)
	back := make([]byte, 1500)
	// Packets get lost.
	for range 3 {
		conn.Write(packet)
		conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		if n, err := conn.Read(back); err == nil {
			_, body, _ := bytes.Cut(back[:n], []byte("back "))
			return "back " + string(body)
		}
	}
	return ""
}

// authority signs certificates that programs trust when they are told to.
type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	text string
}

func newAuthority(t *testing.T) authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	if cert, err = x509.ParseCertificate(der); err != nil {
		t.Fatal(err)
	}
	return authority{cert, key, string(armor.EncodeToMemory(&armor.Block{Type: "CERTIFICATE", Bytes: der}))}
}

func (a authority) issue(t *testing.T, usage x509.ExtKeyUsage) (cert, key string) {
	t.Helper()
	own, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "one"},
		NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage}}, a.cert, own.Public(), a.key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(own)
	if err != nil {
		t.Fatal(err)
	}
	return string(armor.EncodeToMemory(&armor.Block{Type: "CERTIFICATE", Bytes: der})), string(armor.EncodeToMemory(&armor.Block{Type: "PRIVATE KEY", Bytes: private}))
}
