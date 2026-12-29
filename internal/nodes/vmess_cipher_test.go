package nodes

import (
	"encoding/base64"
	"testing"
)

func TestVMessCipherNormalizeAndSkipCertVerify(t *testing.T) {
	// vmess:// JSON with chacha20-ietf-poly1305 (SS naming mistakenly on vmess) and skip-cert-verify
	rawJSON := `{"v":"2","ps":"test-vmess","add":"example.test","port":443,"id":"11111111-2222-3333-4444-555555555555","aid":0,"scy":"chacha20-ietf-poly1305","net":"ws","tls":"tls","sni":"api.example.com","insecure":"1"}`
	b64 := base64.StdEncoding.EncodeToString([]byte(rawJSON))
	p, ok := parseVmessLink(b64)
	if !ok {
		t.Fatal("parseVmessLink failed")
	}
	if p["cipher"] != "chacha20-poly1305" {
		t.Fatalf("expected normalized cipher chacha20-poly1305, got %v", p["cipher"])
	}
	if p["skip-cert-verify"] != true {
		t.Fatalf("expected skip-cert-verify=true from insecure=1, got %v", p["skip-cert-verify"])
	}
	if p["servername"] != "api.example.com" {
		t.Fatalf("expected servername from sni, got %v", p["servername"])
	}

	// YAML subscription with skip-cert-verify: true and cipher: chacha20-ietf-poly1305
	yamlBody := []byte(`proxies:
  - name: "vmess-yaml"
    type: vmess
    server: example.test
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    alterId: 0
    cipher: chacha20-ietf-poly1305
    tls: true
    skip-cert-verify: true
    servername: api.example.com
`)
	list, err := ParseSubscription(yamlBody, "text/yaml")
	if err != nil || len(list) != 1 {
		t.Fatalf("ParseSubscription err=%v len=%d", err, len(list))
	}
	if list[0]["cipher"] != "chacha20-poly1305" || list[0]["skip-cert-verify"] != true {
		t.Fatalf("normalized sub proxy fields wrong: cipher=%v skip=%v", list[0]["cipher"], list[0]["skip-cert-verify"])
	}

	// YAML with `method:` mistakenly on vmess
	yamlBody2 := []byte(`proxies:
  - name: "vmess-method"
    type: vmess
    server: example.test
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    method: chacha20-ietf-poly1305
    tls: true
    skip-cert-verify: "true"
`)
	list2, err2 := ParseSubscription(yamlBody2, "text/yaml")
	if err2 != nil || len(list2) != 1 {
		t.Fatalf("ParseSubscription 2 err=%v", err2)
	}
	if list2[0]["cipher"] != "chacha20-poly1305" || list2[0]["skip-cert-verify"] != true {
		t.Fatalf("method->cipher / string-bool normalization failed: %#v", list2[0])
	}
}
