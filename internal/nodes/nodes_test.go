package nodes

import (
	"encoding/base64"
	"fmt"
	"testing"
)

func TestParseVlessLinkVariants(t *testing.T) {
	link1 := "vless://b831381d-6324-4d53-ad4f-8cda48b30811@example.com:443?encryption=none&security=reality&type=tcp&flow=xtls-rprx-vision&sni=www.microsoft.com&pbk=abc123def&sid=012345&alpn=h2,http/1.1#JP-Reality"
	p, err := ParseVlessLink(link1)
	if err != nil {
		t.Fatalf("parse vless tcp reality failed: %v", err)
	}
	if p["type"] != "vless" || p["flow"] != "xtls-rprx-vision" || p["servername"] != "www.microsoft.com" || p["tls"] != true {
		t.Fatalf("unexpected fields: %#v", p)
	}

	link2 := "vless://b831381d-6324-4d53-ad4f-8cda48b30811@hk.example.com:8443?security=tls&type=http&path=/h2path&host=hk.example.com&sni=hk.example.com#HK-H2"
	p2, err := ParseVlessLink(link2)
	if err != nil {
		t.Fatalf("parse vless h2 failed: %v", err)
	}
	if p2["network"] != "h2" || p2["h2-opts"] == nil {
		t.Fatalf("expected h2 network with h2-opts, got %#v", p2)
	}
}

func TestParseMultiProtocolShareLinksAndUserinfo(t *testing.T) {
	vmessJSON := `{"v":"2","ps":"HK-VMess","add":"vm.example.com","port":"443","id":"11111111-1111-1111-1111-111111111111","aid":"0","net":"ws","tls":"tls","host":"vm.example.com","path":"/ws"}`
	vmessURL := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON))
	ssURL := "ss://" + base64.StdEncoding.EncodeToString([]byte("aes-256-gcm:mysecret@ss.example.com:8388")) + "#SG-SS"
	hy2URL := "hy2://pass123@hy.example.com:443?sni=hy.example.com&insecure=1#JP-Hy2"
	trojanURL := "trojan://pass456@tr.example.com:443?sni=tr.example.com&type=ws&path=/tr#TW-Trojan"

	subRaw := base64.StdEncoding.EncodeToString([]byte(vmessURL + "\n" + ssURL + "\n" + hy2URL + "\n" + trojanURL))
	list, err := ParseSubscription([]byte(subRaw), "text/plain")
	if err != nil {
		t.Fatalf("parse base64 subscription failed: %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("expected 4 proxies, got %d: %#v", len(list), list)
	}
	ui, ok := ParseSubscriptionUserinfo("upload=1024; download=2048; total=1048576; expire=1800000000")
	if !ok || ui.Upload != 1024 || ui.Download != 2048 || ui.Total != 1048576 || ui.Expire != 1800000000 {
		t.Fatalf("unexpected userinfo: %#v (ok=%v)", ui, ok)
	}
}

func TestAllAdditionalMihomoProtocols(t *testing.T) {
	links := []string{
		// SSR
		"ssr://" + base64.URLEncoding.EncodeToString([]byte("ssr.example.com:8388:auth_aes128_md5:chacha20-ietf:tls1.2_ticket_auth:" + base64.URLEncoding.EncodeToString([]byte("ssrpass")) + "/?remarks=" + base64.URLEncoding.EncodeToString([]byte("SSR-Node")))) + "#SSR-Node",
		// Hysteria v1
		"hysteria://hy1.example.com:443?protocol=udp&auth=secret123&upmbps=50&downmbps=200&sni=hy1.example.com#HY1",
		// AnyTLS
		"anytls://atpass@at.example.com:8443?sni=at.example.com&fp=chrome#AnyTLS",
		// Mieru
		"mieru://muser:mpass@mieru.example.com:8088?transport=UDP#Mieru",
		// Snell
		"snell://snellpsk123@snell.example.com:443?version=4&obfs=http#Snell",
		// SSH
		"ssh://root:sshpass@ssh.example.com:22#SSH-Node",
		// WireGuard
		"wireguard://cHJpdmF0ZWtleQ==@wg.example.com:51820?publickey=cHVibGlja2V5&address=10.0.0.2/32&mtu=1280#WG",
		// ShadowQUIC
		"shadowquic://squser:sqpass@sq.example.com:443?sni=sq.example.com#ShadowQUIC",
		// TrustTunnel
		"trusttunnel://ttuser:ttpass@tt.example.com:443?sni=tt.example.com#TrustTunnel",
		// SOCKS5
		"socks5://user:pass@127.0.0.1:1080#SOCKS5-Node",
	}
	expectedTypes := []string{"ssr", "hysteria", "anytls", "mieru", "snell", "ssh", "wireguard", "shadowquic", "trusttunnel", "socks5"}
	for i, raw := range links {
		p, err := ParseShareLink(raw)
		if err != nil {
			t.Fatalf("failed to parse %s:// link %d: %v", expectedTypes[i], i, err)
		}
		if p["type"] != expectedTypes[i] {
			t.Fatalf("link %d expected type %s, got %#v", i, expectedTypes[i], p["type"])
		}
	}

	// Also verify YAML Clash subscription keeps SSR, Hysteria, AnyTLS, Mieru, Snell, WireGuard.
	yamlDoc := []byte(`proxies:
  - {name: A, type: ssr, server: s.example.com, port: 443, cipher: aes-256-cfb, password: p, protocol: origin, obfs: plain}
  - {name: B, type: hysteria, server: h.example.com, port: 443, auth-str: a, up: 30 Mbps, down: 100 Mbps}
  - {name: C, type: anytls, server: a.example.com, port: 443, password: p}
  - {name: D, type: mieru, server: m.example.com, port: 443, username: u, password: p, transport: TCP}
  - {name: E, type: snell, server: s2.example.com, port: 443, psk: k, version: 4}
  - {name: F, type: wireguard, server: w.example.com, port: 51820, ip: 10.0.0.2, private-key: pk, public-key: pub}
`)
	list, err := ParseSubscription(yamlDoc, "text/yaml")
	if err != nil || len(list) != 6 {
		t.Fatalf("expected all 6 YAML protocol nodes, got %d err=%v", len(list), err)
	}
}

func TestHysteria2LinkVariantsAndPortHopping(t *testing.T) {
	cases := []struct {
		raw       string
		wantPort  int
		wantPorts string
		wantPass  string
	}{
		{"hy2://pass123@hy.example.com:20000-30000?sni=a.com&obfs=salamander&obfs-password=sec&hop-interval=20#Hop", 20000, "20000-30000", "pass123"},
		{"hysteria2://pass%40word@hy.example.com:443,8443,20000?sni=b.com&insecure=1#Multi", 443, "443,8443,20000", "pass@word"},
		{"hy2://hy.example.com:20000~30000?auth=tokenPass#AuthParam", 20000, "20000-30000", "tokenPass"},
		{"hy2://user:pass:word@hy.example.com:443?sni=c.com#ColonPass", 443, "", "user:pass:word"},
		{"hy2://my pass@hy.example.com:443#SpacePass", 443, "", "my pass"},
		{"hy2://[2001:db8::1]:20000-21000?sni=d.com&auth=tokenPass#IPv6Hop", 20000, "20000-21000", "tokenPass"},
	}
	for i, tc := range cases {
		p, err := ParseShareLink(tc.raw)
		if err != nil {
			t.Fatalf("case %d (%s) parse failed: %v", i, tc.raw, err)
		}
		if p["type"] != "hysteria2" || p["port"] != tc.wantPort || fmt.Sprint(p["password"]) != tc.wantPass {
			t.Fatalf("case %d unexpected proxy fields: %#v", i, p)
		}
		gotPorts := ""
		if v, ok := p["ports"]; ok {
			gotPorts = fmt.Sprint(v)
		}
		if gotPorts != tc.wantPorts {
			t.Fatalf("case %d expected ports %q, got %q (%#v)", i, tc.wantPorts, gotPorts, p)
		}
	}
}

func TestPlaceholderAndYAMLPortHopFilter(t *testing.T) {
	yamlDoc := []byte(`proxies:
  - {name: HY2-YAML-Hop, type: hy2, server: h.example.com, ports: "20000-30000", password: pw}
  - {name: Placeholder-1, type: socks5, server: 127.0.0.1, port: 9}
  - {name: yue.to 官网提示, type: socks5, server: 127.0.0.1, port: 1080}
  - {name: RealVless, type: vless, server: v.example.com, port: 443, uuid: u1}
`)
	list, err := ParseSubscription(yamlDoc, "text/yaml")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 valid nodes after filtering placeholders, got %d: %#v", len(list), list)
	}
	if list[0]["type"] != "hysteria2" || fmt.Sprint(list[0]["ports"]) != "20000-30000" {
		t.Fatalf("expected first node to be hy2 with ports preserved, got %#v", list[0])
	}
}

