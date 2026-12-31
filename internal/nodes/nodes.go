package nodes

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Proxy is a mihomo outbound proxy represented as a YAML/JSON-serializable map.
type Proxy map[string]any

// ClashDoc is the subset of a Clash YAML subscription we care about.
type ClashDoc struct {
	Proxies []map[string]any `yaml:"proxies"`
}

// SubUserinfo holds parsed Subscription-Userinfo header fields.
type SubUserinfo struct {
	Upload   int64
	Download int64
	Total    int64
	Expire   int64
}

// ParseSubscriptionUserinfo parses standard "upload=1; download=2; total=3; expire=4" headers.
func ParseSubscriptionUserinfo(hdr string) (SubUserinfo, bool) {
	var info SubUserinfo
	found := false
	for _, part := range strings.Split(hdr, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v, err := strconv.ParseInt(strings.TrimSpace(kv[1]), 10, 64)
		if err != nil {
			continue
		}
		switch k {
		case "upload":
			info.Upload = v
			found = true
		case "download":
			info.Download = v
			found = true
		case "total":
			info.Total = v
			found = true
		case "expire":
			info.Expire = v
			found = true
		}
	}
	return info, found
}

// ParseVlessLink converts a vless:// share URL into a mihomo proxy map.
// Supports TCP, Reality, WebSocket (ws), gRPC, HTTP/2 (network=http or h2, type=http) and xhttp.
func ParseVlessLink(raw string) (Proxy, error) {
	raw = strings.TrimSpace(raw)
	urlToParse, _ := normalizeAuthorityPorts(raw)
	u, err := url.Parse(urlToParse)
	if err != nil || !strings.EqualFold(u.Scheme, "vless") {
		return nil, fmt.Errorf("invalid vless URL")
	}
	host := u.Hostname()
	portStr := u.Port()
	if host == "" || portStr == "" {
		return nil, fmt.Errorf("vless link missing host or port")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("invalid port in vless link")
	}
	uuid := u.User.Username()
	if uuid == "" {
		return nil, fmt.Errorf("vless link missing uuid")
	}
	name := decodeFragment(u.Fragment)
	if name == "" {
		name = fmt.Sprintf("%s:%d", host, port)
	}
	q := u.Query()
	get := func(k string) string { return strings.TrimSpace(q.Get(k)) }

	p := Proxy{
		"name":   name,
		"type":   "vless",
		"server": host,
		"port":   port,
		"uuid":   uuid,
	}
	if udp := get("udp"); udp != "0" && !strings.EqualFold(udp, "false") {
		p["udp"] = true
	}
	if flow := get("flow"); flow != "" {
		p["flow"] = flow
	}
	if enc := get("encryption"); enc != "" {
		p["encryption"] = enc
	} else {
		p["encryption"] = "none"
	}

	security := strings.ToLower(get("security"))
	switch security {
	case "tls", "reality":
		p["tls"] = true
		if sni := firstNonEmpty(get("sni"), get("peer")); sni != "" {
			p["servername"] = sni
		}
		if fp := get("fp"); fp != "" {
			p["client-fingerprint"] = fp
		} else {
			p["client-fingerprint"] = "chrome"
		}
		if alpn := splitCSV(get("alpn")); len(alpn) > 0 {
			p["alpn"] = alpn
		}
		if get("allowInsecure") == "1" || get("insecure") == "1" || strings.EqualFold(get("allowInsecure"), "true") {
			p["skip-cert-verify"] = true
		}
		if security == "reality" {
			opts := map[string]any{}
			if pbk := get("pbk"); pbk != "" {
				opts["public-key"] = pbk
			}
			if sid := get("sid"); sid != "" {
				opts["short-id"] = sid
			}
			if spx := get("spx"); spx != "" {
				opts["spider-x"] = spx
			}
			p["reality-opts"] = opts
		}
	case "none", "":
		p["tls"] = false
	}

	network := strings.ToLower(firstNonEmpty(get("type"), "tcp"))
	switch network {
	case "ws":
		p["network"] = "ws"
		wsOpts := map[string]any{}
		if path := get("path"); path != "" {
			wsOpts["path"] = path
		}
		if hostHdr := get("host"); hostHdr != "" {
			wsOpts["headers"] = map[string]any{"Host": hostHdr}
		}
		p["ws-opts"] = wsOpts
	case "grpc":
		p["network"] = "grpc"
		grpcOpts := map[string]any{}
		if svc := firstNonEmpty(get("serviceName"), get("service")); svc != "" {
			grpcOpts["grpc-service-name"] = svc
		}
		p["grpc-opts"] = grpcOpts
	case "http", "h2":
		p["network"] = "h2"
		h2Opts := map[string]any{}
		if path := get("path"); path != "" {
			h2Opts["path"] = path
		}
		if hosts := splitCSV(get("host")); len(hosts) > 0 {
			h2Opts["host"] = hosts
		}
		p["h2-opts"] = h2Opts
	case "xhttp", "splithttp":
		p["network"] = "xhttp"
		xOpts := map[string]any{}
		if path := get("path"); path != "" {
			xOpts["path"] = path
		}
		if h := get("host"); h != "" {
			xOpts["host"] = h
		}
		if mode := get("mode"); mode != "" {
			xOpts["mode"] = mode
		}
		p["xhttp-opts"] = xOpts
	default:
		p["network"] = "tcp"
	}
	return p, nil
}

// ParseShareLink parses any supported single share link (vless, vmess, ss, trojan, hysteria2/hy2, tuic, socks5, http).
func ParseShareLink(raw string) (Proxy, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("empty share link")
	}
	idx := strings.Index(raw, "://")
	if idx <= 0 {
		return nil, fmt.Errorf("missing scheme in share link")
	}
	scheme := strings.ToLower(raw[:idx])
	if scheme == "vless" {
		return ParseVlessLink(raw)
	}
	if p, ok := parseCommonShareLink(raw); ok {
		return p, nil
	}
	return nil, fmt.Errorf("unsupported or invalid %s:// link", scheme)
}

// ParseManyShareLinks parses newline/whitespace-separated share links of all supported protocols.
func ParseManyShareLinks(text string) ([]Proxy, []string) {
	seen := map[string]bool{}
	var out []Proxy
	var errs []string
	for _, field := range strings.Fields(text) {
		if !strings.Contains(field, "://") {
			continue
		}
		p, err := ParseShareLink(field)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		name := fmt.Sprint(p["name"])
		if seen[name] {
			p["name"] = uniqueName(name, seen)
		}
		seen[fmt.Sprint(p["name"])] = true
		out = append(out, p)
	}
	return out, errs
}

// ParseManyVless parses multiple newline/whitespace-separated vless:// links and deduplicates by name.
func ParseManyVless(text string) ([]Proxy, []string) {
	seen := map[string]bool{}
	var out []Proxy
	var errs []string
	for _, field := range strings.Fields(text) {
		if !strings.HasPrefix(strings.ToLower(field), "vless://") {
			continue
		}
		p, err := ParseVlessLink(field)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		name := fmt.Sprint(p["name"])
		if seen[name] {
			p["name"] = uniqueName(name, seen)
		}
		seen[fmt.Sprint(p["name"])] = true
		out = append(out, p)
	}
	return out, errs
}

func decodeFragment(frag string) string {
	frag = strings.TrimSpace(frag)
	if frag == "" {
		return ""
	}
	if unesc, err := url.QueryUnescape(frag); err == nil && strings.TrimSpace(unesc) != "" {
		return strings.TrimSpace(unesc)
	}
	return frag
}

func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func uniqueName(base string, used map[string]bool) string {
	for i := 2; i < 1000; i++ {
		cand := fmt.Sprintf("%s-%d", base, i)
		if !used[cand] {
			return cand
		}
	}
	return base + fmt.Sprint(len(used)+1)
}

// Supported mihomo proxy types (all network proxy outbounds registered in mihomo v1.19.36 adapter/parser.go).
var supportedTypes = map[string]bool{
	"vless": true, "vmess": true, "ss": true, "ssr": true, "trojan": true,
	"hysteria": true, "hysteria2": true, "tuic": true,
	"http": true, "socks5": true, "wireguard": true, "anytls": true,
	"mieru": true, "snell": true, "ssh": true, "shadowquic": true, "trusttunnel": true,
}

func canonicalProxyType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "hy2":
		return "hysteria2"
	case "hy":
		return "hysteria"
	case "shadowsocks":
		return "ss"
	case "shadowsocksr":
		return "ssr"
	case "shadowsocks-2022":
		return "ss"
	case "socks":
		return "socks5"
	case "sq":
		return "shadowquic"
	case "tt":
		return "trusttunnel"
	case "wg", "amneziawg", "awg":
		return "wireguard"
	default:
		return strings.ToLower(strings.TrimSpace(t))
	}
}

func normalizeSubProxy(m map[string]any, used map[string]bool) (Proxy, bool) {
	t := canonicalProxyType(fmt.Sprint(m["type"]))
	if !supportedTypes[t] {
		return nil, false
	}
	server := strings.TrimSpace(fmt.Sprint(m["server"]))
	if server == "" || server == "<nil>" {
		return nil, false
	}
	if isPlaceholderServer(server, m["port"]) {
		return nil, false
	}
	if m["port"] == nil && fmt.Sprint(m["ports"]) == "" && fmt.Sprint(m["ports"]) == "<nil>" && fmt.Sprint(m["port-range"]) == "" && fmt.Sprint(m["port-range"]) == "<nil>" {
		return nil, false
	}
	p := Proxy(m)
	p["type"] = t
	// Ensure HY2 with only `ports` (no `port`) gets a port fallback for clients that read port,
	// and normalize numeric-string `port` to int.
	if v, ok := p["port"]; ok && v != nil {
		if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
			if n, err := strconv.Atoi(s); err == nil {
				p["port"] = n
			}
		}
	}
	if (t == "hysteria2" || t == "mieru") && p["port"] == nil && fmt.Sprint(p["ports"]) != "" && fmt.Sprint(p["ports"]) != "<nil>" {
		// Keep native `ports` for mihomo (supports port hopping), do not force fake port 0.
	}
	name := strings.TrimSpace(fmt.Sprint(m["name"]))
	if name == "" || name == "<nil>" {
		name = fmt.Sprintf("%s:%v", server, m["port"])
	}
	if isAirportPlaceholderName(name, server) {
		return nil, false
	}
	if used[name] {
		name = uniqueName(name, used)
	}
	used[name] = true
	p["name"] = name
	delete(p, "packet-encoding")
	sanitizeVMessFields(p)
	return p, true
}

// isPlaceholderServer identifies airport notice placeholder nodes (e.g. 127.0.0.1:9, 0.0.0.0:1)
// which are not real proxies and pollute pool/delay tests.
func isPlaceholderServer(server string, port any) bool {
	s := strings.TrimSpace(server)
	portStr := strings.TrimSpace(fmt.Sprint(port))
	if (s == "127.0.0.1" || s == "localhost" || s == "0.0.0.0") && (portStr == "9" || portStr == "1" || portStr == "") {
		return true
	}
	return false
}

func isAirportPlaceholderName(name, server string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if (strings.Contains(server, "127.0.0.1") || server == "localhost") &&
		(strings.Contains(lower, "yue.to") || strings.Contains(lower, "官网") || strings.Contains(lower, "提示") ||
			strings.Contains(lower, "客服") || strings.Contains(lower, "续费") || strings.Contains(lower, "订阅") || strings.Contains(lower, "更新")) {
		return true
	}
	return false
}

// normalizeVMessCipher maps common VMess cipher aliases (e.g. SS's chacha20-ietf-poly1305 mistakenly
// used for VMess) to mihomo's canonical VMess security names.
func normalizeVMessCipher(raw string) string {
	c := strings.ToLower(strings.TrimSpace(raw))
	switch c {
	case "chacha20-ietf-poly1305", "chacha20", "chacha20poly1305":
		return "chacha20-poly1305"
	case "aes128gcm", "aes-128":
		return "aes-128-gcm"
	case "auto", "aes-128-gcm", "chacha20-poly1305", "none", "":
		if c == "" {
			return "auto"
		}
		return c
	default:
		// Guard against malformed cipher names breaking the ENTIRE config hot-reload;
		// fall back to auto (AES-128-GCM on arm64 / ChaCha20 on non-AES-CE).
		return "auto"
	}
}

func sanitizeVMessFields(p Proxy) {
	if strings.ToLower(strings.TrimSpace(strField(p["type"]))) != "vmess" {
		return
	}
	// Normalize `method` -> `cipher` if user/airport wrote method on a vmess node.
	if (p["cipher"] == nil || strings.TrimSpace(strField(p["cipher"])) == "") && p["method"] != nil {
		p["cipher"] = p["method"]
	}
	delete(p, "method")
	if p["cipher"] != nil {
		p["cipher"] = normalizeVMessCipher(strField(p["cipher"]))
	}
	// Ensure skip-cert-verify is a strict bool so WeaklyTypedInput never misparses string booleans.
	if v, ok := p["skip-cert-verify"]; ok {
		s := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		p["skip-cert-verify"] = (s == "true" || s == "1")
	}
}

// ParseSubscription parses either Clash YAML (`proxies: [...]`), JSON (`proxies`), or Base64/plain share-link lists.
// It deliberately ignores subscription `rules`, `dns`, and `proxy-groups`.
func ParseSubscription(body []byte, headerContentType string) ([]Proxy, error) {
	trimmed := strings.TrimSpace(string(body))
	var doc ClashDoc
	if err := yaml.Unmarshal(body, &doc); err == nil && len(doc.Proxies) > 0 {
		used := map[string]bool{}
		var out []Proxy
		for _, m := range doc.Proxies {
			if p, ok := normalizeSubProxy(m, used); ok {
				out = append(out, p)
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}

	// Try Base64 encoded share-link list (standard v2ray subscription)
	compact := strings.Join(strings.Fields(trimmed), "")
	decoded := tryBase64(compact)
	if decoded == "" {
		decoded = trimmed
	}

	// Maybe JSON with proxies array (`{"proxies":[...]}` or bare `[...]`)
	if strings.HasPrefix(strings.TrimSpace(decoded), "{") || strings.HasPrefix(strings.TrimSpace(decoded), "[") {
		if proxies := parseJSONSubscription([]byte(decoded)); len(proxies) > 0 {
			return proxies, nil
		}
	}

	used := map[string]bool{}
	var out []Proxy
	for _, line := range strings.Split(decoded, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, "://") {
			continue
		}
		p, err := ParseShareLink(line)
		if err != nil {
			continue
		}
		name := fmt.Sprint(p["name"])
		if used[name] {
			p["name"] = uniqueName(name, used)
		}
		used[fmt.Sprint(p["name"])] = true
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no supported proxies found in subscription (content-type=%s, len=%d)", headerContentType, len(body))
	}
	return out, nil
}

func parseCommonShareLink(raw string) (Proxy, bool) {
	parts := strings.SplitN(raw, "://", 2)
	if len(parts) != 2 {
		return nil, false
	}
	scheme := strings.ToLower(parts[0])
	switch scheme {
	case "vmess":
		return parseVmessLink(parts[1])
	case "ss":
		return parseSSLink(raw, parts[1])
	case "ssr":
		return parseSSRLink(parts[1])
	}

	// Handle schemes that may omit standard //user@host authority structure cleanly via url.Parse.
	parseScheme := scheme
	if parseScheme == "wg" || parseScheme == "awg" {
		raw = "wireguard://" + parts[1]
		parseScheme = "wireguard"
	} else if parseScheme == "sq" {
		raw = "shadowquic://" + parts[1]
		parseScheme = "shadowquic"
	} else if parseScheme == "tt" {
		raw = "trusttunnel://" + parts[1]
		parseScheme = "trusttunnel"
	}

	// Pre-process non-numeric port specifications (port hopping: 20000-30000, multi-port: 443,8443,20000)
	// so Go's url.Parse does not reject them with `invalid port after host`.
	urlToParse, portsSpec := normalizeAuthorityPorts(raw)
	u, err := url.Parse(urlToParse)
	if err != nil {
		// Second-chance fallback: escape spaces/control characters in userinfo that break url.Parse.
		if sanitized, ok := sanitizeUserinfoURL(urlToParse); ok {
			u, err = url.Parse(sanitized)
		}
	}
	if err != nil || u == nil || u.Hostname() == "" {
		return nil, false
	}
	port, _ := strconv.Atoi(u.Port())
	if (port < 1 || port > 65535) && portsSpec == "" {
		return nil, false
	}
	firstPort := port
	if portsSpec != "" {
		if fp := firstPortFromSpec(portsSpec); fp > 0 {
			firstPort = fp
			port = fp
		}
	}
	name := decodeFragment(u.Fragment)
	if name == "" {
		name = fmt.Sprintf("%s:%d", u.Hostname(), firstPort)
	}
	if isPlaceholderServer(u.Hostname(), firstPort) {
		return nil, false
	}
	q := u.Query()
	get := func(k string) string { return strings.TrimSpace(q.Get(k)) }
	insecure := func() bool {
		v := get("insecure")
		return v == "1" || strings.EqualFold(v, "true") || get("allowInsecure") == "1" || get("allow_insecure") == "1"
	}

	switch parseScheme {
	case "hysteria":
		// Hysteria v1 share link: hysteria://host:port?protocol=udp&auth=xxx&upmbps=50&downmbps=200&sni=...#name
		auth := get("auth")
		if auth == "" && u.User != nil {
			auth = u.User.Username()
			if pw, ok := u.User.Password(); ok && pw != "" {
				auth = auth + ":" + pw
			}
		}
		proto := strings.ToLower(firstNonEmpty(get("protocol"), "udp"))
		p := Proxy{
			"name":                  name,
			"type":                  "hysteria",
			"server":                u.Hostname(),
			"port":                  port,
			"protocol":              proto,
			"auth-str":              auth,
			"up":                    firstNonEmpty(get("upmbps"), get("up"), "30") + " Mbps",
			"down":                  firstNonEmpty(get("downmbps"), get("down"), "100") + " Mbps",
			"skip-cert-verify":      insecure(),
			"udp":                   true,
		}
		if strings.HasSuffix(p["up"].(string), " Mbps") {
			p["up"] = strings.TrimSpace(strings.TrimSuffix(p["up"].(string), "Mbps")) + " Mbps"
		}
		if obfs := get("obfs"); obfs != "" {
			p["obfs"] = obfs
		}
		if sni := firstNonEmpty(get("sni"), get("peer")); sni != "" {
			p["sni"] = sni
		}
		if alpn := splitCSV(get("alpn")); len(alpn) > 0 {
			p["alpn"] = alpn
		}
		return p, true

	case "anytls":
		pass := ""
		if u.User != nil {
			pass = u.User.Username()
			if pw, ok := u.User.Password(); ok && pw != "" {
				pass = pass + ":" + pw
			}
		}
		if pass == "" {
			pass = get("password")
		}
		p := Proxy{
			"name":                  name,
			"type":                  "anytls",
			"server":                u.Hostname(),
			"port":                  port,
			"password": pass,
			"udp":                   true,
		}
		if sni := get("sni"); sni != "" {
			p["sni"] = sni
		}
		if fp := get("fp"); fp != "" {
			p["client-fingerprint"] = fp
		}
		if alpn := splitCSV(get("alpn")); len(alpn) > 0 {
			p["alpn"] = alpn
		}
		if insecure() {
			p["skip-cert-verify"] = true
		}
		return p, pass != ""

	case "mieru":
		user, pass := "", ""
		if u.User != nil {
			user = u.User.Username()
			pass, _ = u.User.Password()
		}
		transport := strings.ToUpper(firstNonEmpty(get("transport"), "TCP"))
		p := Proxy{
			"name":      name,
			"type":      "mieru",
			"server":    u.Hostname(),
			"port":      port,
			"transport": transport,
			"udp":       true,
		}
		if user != "" {
			p["username"] = user
		}
		if pass != "" {
			p["password"] = pass
		}
		if mx := get("multiplexing"); mx != "" {
			p["multiplexing"] = strings.ToUpper(mx)
		}
		return p, true

	case "snell":
		psk := get("psk")
		if psk == "" && u.User != nil {
			psk = u.User.Username()
			if pw, ok := u.User.Password(); ok && pw != "" {
				psk = psk + ":" + pw
			}
		}
		ver := 4
		if vs := get("version"); vs != "" {
			if vi, err := strconv.Atoi(vs); err == nil && vi > 0 {
				ver = vi
			}
		}
		p := Proxy{
			"name":   name,
			"type":   "snell",
			"server": u.Hostname(),
			"port":   port,
			"psk":    psk,
			"version": ver,
			"udp":    true,
		}
		if obfs := get("obfs"); obfs != "" {
			ob := map[string]any{"mode": obfs}
			if h := get("obfs-host"); h != "" {
				ob["host"] = h
			}
			p["obfs-opts"] = ob
		}
		return p, psk != ""

	case "ssh":
		user := "root"
		pass := ""
		if u.User != nil {
			if un := u.User.Username(); un != "" {
				user = un
			}
			pass, _ = u.User.Password()
		}
		p := Proxy{
			"name":                  name,
			"type":                  "ssh",
			"server":                u.Hostname(),
			"port":                  port,
			"username":              user,
			"password": pass,
		}
		if pk := get("private-key"); pk != "" {
			p["private-key"] = pk
		}
		return p, true

	case "wireguard":
		privKey := ""
		if u.User != nil {
			privKey = u.User.Username()
		}
		if pk := firstNonEmpty(get("privatekey"), get("private-key"), get("key")); pk != "" {
			privKey = pk
		}
		pubKey := firstNonEmpty(get("publickey"), get("public-key"), get("peer_publickey"))
		ipAddr := firstNonEmpty(get("address"), get("ip"), "172.16.0.2/32")
		p := Proxy{
			"name":           name,
			"type":           "wireguard",
			"server":         u.Hostname(),
			"port":           port,
			"ip":             ipAddr,
			"private-key":    privKey,
			"public-key":     pubKey,
			"udp":            true,
			"mtu":            1280,
			"persistent-keepalive": 25,
		}
		if mtus := get("mtu"); mtus != "" {
			if mti, err := strconv.Atoi(mtus); err == nil && mti > 0 {
				p["mtu"] = mti
			}
		}
		if reserved := get("reserved"); reserved != "" {
			p["reserved"] = reserved
		}
		if pre := get("pre-shared-key"); pre != "" {
			p["pre-shared-key"] = pre
		}
		return p, privKey != "" && pubKey != ""

	case "shadowquic":
		user, pass := "", ""
		if u.User != nil {
			user = u.User.Username()
			pass, _ = u.User.Password()
		}
		p := Proxy{
			"name":                  name,
			"type":                  "shadowquic",
			"server":                u.Hostname(),
			"port":                  port,
			"username":              user,
			"password": pass,
		}
		if sni := get("sni"); sni != "" {
			p["sni"] = sni
		}
		if insecure() {
			p["skip-cert-verify"] = true
		}
		return p, pass != ""

	case "trusttunnel":
		user, pass := "", ""
		if u.User != nil {
			user = u.User.Username()
			pass, _ = u.User.Password()
		}
		p := Proxy{
			"name":                  name,
			"type":                  "trusttunnel",
			"server":                u.Hostname(),
			"port":                  port,
			"username":              user,
			"password": pass,
			"udp":                   true,
		}
		if sni := get("sni"); sni != "" {
			p["sni"] = sni
		}
		if insecure() {
			p["skip-cert-verify"] = true
		}
		if get("quic") == "1" || strings.EqualFold(get("quic"), "true") {
			p["quic"] = true
		}
		return p, user != "" || pass != ""
	}

	switch parseScheme {
	case "hysteria2", "hy2":
		pass := ""
		if u.User != nil {
			pass = u.User.Username()
			if pw, ok := u.User.Password(); ok && pw != "" {
				pass = pass + ":" + pw
			}
		}
		if pass == "" {
			pass = firstNonEmpty(get("auth"), get("password"), get("pass"))
		}
		if pass == "" || u.Hostname() == "" || firstPort < 1 {
			return nil, false
		}
		p := Proxy{
			"name":                  name,
			"type":                  "hysteria2",
			"server":                u.Hostname(),
			"port":                  firstPort,
			"password": pass,
			"udp":                   true,
		}
		if portsSpec != "" {
			p["ports"] = portsSpec
			p["hop-interval"] = firstNonEmpty(get("hop-interval"), get("hop_interval"), get("interval"), "30")
		}
		if obfs := get("obfs"); obfs != "" && obfs != "none" {
			p["obfs"] = obfs
			if op := firstNonEmpty(get("obfs-password"), get("obfsPassword"), get("obfs_pass")); op != "" {
				p["obfs-password"] = op
			}
		}
		if sni := firstNonEmpty(get("sni"), get("peer")); sni != "" {
			p["sni"] = sni
		}
		if alpn := splitCSV(firstNonEmpty(get("alpn"), "h3")); len(alpn) > 0 {
			p["alpn"] = alpn
		}
		if insecure() {
			p["skip-cert-verify"] = true
		}
		return p, true

	case "trojan":
		p := Proxy{
			"name":                  name,
			"type":                  "trojan",
			"server":                u.Hostname(),
			"port":                  port,
			"password": u.User.Username(),
			"udp":                   true,
		}
		if sni := firstNonEmpty(get("sni"), get("peer")); sni != "" {
			p["sni"] = sni
		}
		if alpn := splitCSV(get("alpn")); len(alpn) > 0 {
			p["alpn"] = alpn
		}
		if fp := get("fp"); fp != "" {
			p["client-fingerprint"] = fp
		}
		if get("allowInsecure") == "1" || get("insecure") == "1" {
			p["skip-cert-verify"] = true
		}
		netw := strings.ToLower(get("type"))
		switch netw {
		case "ws":
			p["network"] = "ws"
			wsOpts := map[string]any{}
			if pa := get("path"); pa != "" {
				wsOpts["path"] = pa
			}
			if ho := get("host"); ho != "" {
				wsOpts["headers"] = map[string]any{"Host": ho}
			}
			p["ws-opts"] = wsOpts
		case "grpc":
			p["network"] = "grpc"
			grpcOpts := map[string]any{}
			if svc := firstNonEmpty(get("serviceName"), get("service")); svc != "" {
				grpcOpts["grpc-service-name"] = svc
			}
			p["grpc-opts"] = grpcOpts
		}
		return p, true

	case "tuic":
		p := Proxy{
			"name":                  name,
			"type":                  "tuic",
			"server":                u.Hostname(),
			"port":                  port,
			"uuid":                  u.User.Username(),
			"password": "",
			"udp":                   true,
		}
		if pw, ok := u.User.Password(); ok {
			p["password"] = pw
		}
		if sni := get("sni"); sni != "" {
			p["sni"] = sni
		}
		if alpn := splitCSV(get("alpn")); len(alpn) > 0 {
			p["alpn"] = alpn
		}
		if cc := get("congestion_control"); cc != "" {
			p["congestion-controller"] = cc
		}
		if ur := get("udp_relay_mode"); ur != "" {
			p["udp-relay-mode"] = ur
		}
		if get("allow_insecure") == "1" || get("insecure") == "1" {
			p["skip-cert-verify"] = true
		}
		return p, true

	case "socks5", "socks":
		p := Proxy{
			"name":   name,
			"type":   "socks5",
			"server": u.Hostname(),
			"port":   port,
			"udp":    true,
		}
		if u.User != nil && u.User.Username() != "" {
			p["username"] = u.User.Username()
			if pw, ok := u.User.Password(); ok {
				p["password"] = pw
			}
		}
		return p, true

	case "http", "https":
		p := Proxy{
			"name":   name,
			"type":   "http",
			"server": u.Hostname(),
			"port":   port,
		}
		if scheme == "https" {
			p["tls"] = true
		}
		if u.User != nil && u.User.Username() != "" {
			p["username"] = u.User.Username()
			if pw, ok := u.User.Password(); ok {
				p["password"] = pw
			}
		}
		return p, true
	}
	return nil, false
}

func parseSSRLink(rest string) (Proxy, bool) {
	// SSR share link: ssr://base64(server:port:protocol:method:obfs:base64pass/?params)
	frag := ""
	if hi := strings.Index(rest, "#"); hi >= 0 {
		frag = decodeFragment(rest[hi+1:])
		rest = rest[:hi]
	}
	decoded := decodeBase64Any(rest)
	if decoded == "" {
		return nil, false
	}
	mainPart := decoded
	queryParams := ""
	if qi := strings.Index(decoded, "/?"); qi >= 0 {
		mainPart = decoded[:qi]
		queryParams = decoded[qi+2:]
	}
	segs := strings.Split(mainPart, ":")
	if len(segs) < 6 {
		return nil, false
	}
	server := segs[0]
	port, _ := strconv.Atoi(segs[1])
	proto := segs[2]
	method := segs[3]
	obfs := segs[4]
	pass := decodeBase64Any(segs[5])
	if pass == "" {
		pass = segs[5]
	}
	if server == "" || port < 1 || port > 65535 || method == "" {
		return nil, false
	}
	name := frag
	if qp, err := url.ParseQuery(queryParams); err == nil {
		if rm := qp.Get("remarks"); rm != "" {
			if rmb := decodeBase64Any(rm); rmb != "" {
				name = rmb
			}
		}
	}
	if name == "" {
		name = fmt.Sprintf("%s:%d", server, port)
	}
	p := Proxy{
		"name":     name,
		"type":     "ssr",
		"server":   server,
		"port":     port,
		"cipher":   method,
		"password": pass,
		"protocol": proto,
		"obfs":     obfs,
		"udp":      true,
	}
	if qp, err := url.ParseQuery(queryParams); err == nil {
		if pp := decodeBase64Any(qp.Get("protoparam")); pp != "" {
			p["protocol-param"] = pp
		}
		if op := decodeBase64Any(qp.Get("obfsparam")); op != "" {
			p["obfs-param"] = op
		}
	}
	return p, true
}

func parseVmessLink(rest string) (Proxy, bool) {
	rest = strings.TrimSpace(rest)
	if dec := decodeBase64Any(rest); dec != "" {
		rest = dec
	}
	var vm map[string]any
	if err := json.Unmarshal([]byte(rest), &vm); err != nil {
		return nil, false
	}
	port := parseAnyInt(vm["port"])
	server := strings.TrimSpace(strField(vm["add"]))
	uuid := strings.TrimSpace(strField(vm["id"]))
	if server == "" || uuid == "" || port < 1 || port > 65535 {
		return nil, false
	}
	name := strings.TrimSpace(strField(vm["ps"]))
	if name == "" {
		name = fmt.Sprintf("%s:%d", server, port)
	}
	cipher := normalizeVMessCipher(firstNonEmpty(strField(vm["scy"]), strField(vm["security"]), "auto"))
	p := Proxy{
		"name":    name,
		"type":    "vmess",
		"server":  server,
		"port":    port,
		"uuid":    uuid,
		"alterId": parseAnyInt(vm["aid"]),
		"cipher":  cipher,
		"udp":     true,
	}
	tlsFlag := strings.ToLower(strField(vm["tls"]))
	if tlsFlag == "tls" || tlsFlag == "true" || tlsFlag == "1" {
		p["tls"] = true
		if sni := firstNonEmpty(strField(vm["sni"]), strField(vm["peer"]), strField(vm["host"])); sni != "" {
			p["servername"] = sni
		}
		if fp := strField(vm["fp"]); fp != "" {
			p["client-fingerprint"] = fp
		}
		if alpn := splitCSV(strField(vm["alpn"])); len(alpn) > 0 {
			p["alpn"] = alpn
		}
	}
	// Preserve skip-cert-verify / insecure flags from vmess JSON share links (v2rayN / v2rayNG / NekoRay fields).
	insecureVal := firstNonEmpty(strField(vm["skip-cert-verify"]), strField(vm["insecure"]), strField(vm["allowInsecure"]), strField(vm["allow_insecure"]))
	if insecureVal == "1" || strings.EqualFold(insecureVal, "true") {
		p["skip-cert-verify"] = true
	}
	netw := strings.ToLower(strField(vm["net"]))
	switch netw {
	case "ws":
		p["network"] = "ws"
		ws := map[string]any{}
		if pa := strField(vm["path"]); pa != "" {
			ws["path"] = pa
		}
		if ho := strField(vm["host"]); ho != "" {
			ws["headers"] = map[string]any{"Host": ho}
		}
		p["ws-opts"] = ws
	case "grpc":
		p["network"] = "grpc"
		grpcOpts := map[string]any{}
		if svc := strField(vm["path"]); svc != "" {
			grpcOpts["grpc-service-name"] = svc
		}
		p["grpc-opts"] = grpcOpts
	case "h2", "http":
		p["network"] = "h2"
		h2 := map[string]any{}
		if pa := strField(vm["path"]); pa != "" {
			h2["path"] = pa
		}
		if hosts := splitCSV(strField(vm["host"])); len(hosts) > 0 {
			h2["host"] = hosts
		}
		p["h2-opts"] = h2
	}
	return p, true
}

func parseSSLink(raw, rest string) (Proxy, bool) {
	// Support both SIP002 (ss://base64(method:pass)@host:port#name) and legacy (ss://base64(method:pass@host:port)#name).
	frag := ""
	if hi := strings.Index(rest, "#"); hi >= 0 {
		frag = decodeFragment(rest[hi+1:])
		rest = rest[:hi]
	}
	if !strings.Contains(rest, "@") {
		base := rest
		if qi := strings.Index(base, "?"); qi >= 0 {
			base = base[:qi]
		}
		if dec := decodeBase64Any(base); strings.Contains(dec, "@") {
			raw = "ss://" + dec
			if frag != "" {
				raw += "#" + url.QueryEscape(frag)
			}
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return nil, false
	}
	port, _ := strconv.Atoi(u.Port())
	if port < 1 || port > 65535 {
		return nil, false
	}
	name := decodeFragment(u.Fragment)
	if name == "" {
		name = frag
	}
	if name == "" {
		name = fmt.Sprintf("%s:%d", u.Hostname(), port)
	}
	method, pass := "", ""
	if u.User != nil {
		user := u.User.Username()
		if pw, ok := u.User.Password(); ok {
			method, pass = user, pw
		} else {
			dec := decodeBase64Any(user)
			if dec == "" {
				dec = user
			}
			if ix := strings.Index(dec, ":"); ix > 0 {
				method, pass = dec[:ix], dec[ix+1:]
			}
		}
	}
	if method == "" || pass == "" {
		return nil, false
	}
	p := Proxy{
		"name":                  name,
		"type":                  "ss",
		"server":                u.Hostname(),
		"port":                  port,
		"cipher":                method,
		"password": pass,
		"udp":                   true,
	}
	return p, true
}

func strField(v any) string {
	if v == nil {
		return ""
	}
	s := strings.TrimSpace(fmt.Sprint(v))
	if s == "<nil>" {
		return ""
	}
	return s
}

func parseAnyInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		n, _ := strconv.Atoi(strings.TrimSpace(fmt.Sprint(v)))
		return n
	}
}

func decodeBase64Any(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		padded := s
		if enc == base64.StdEncoding || enc == base64.URLEncoding {
			if rem := len(padded) % 4; rem != 0 {
				padded += strings.Repeat("=", 4-rem)
			}
		}
		if b, err := enc.DecodeString(padded); err == nil && len(b) > 0 {
			return string(b)
		}
	}
	return ""
}

func parseJSONSubscription(b []byte) []Proxy {
	var rawList []any
	trimmed := strings.TrimSpace(string(b))
	if strings.HasPrefix(trimmed, "[") {
		_ = json.Unmarshal(b, &rawList)
	} else {
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			return nil
		}
		rawList, _ = m["proxies"].([]any)
	}
	used := map[string]bool{}
	var out []Proxy
	for _, item := range rawList {
		if im, ok := item.(map[string]any); ok {
			if p, ok := normalizeSubProxy(im, used); ok {
				out = append(out, p)
			}
		}
	}
	return out
}

func tryBase64(s string) string {
	dec := decodeBase64Any(s)
	if strings.Contains(dec, "://") {
		return dec
	}
	return ""
}

// DedupeMerged merges multiple proxy slices and ensures unique `name` keys across all sources.
func DedupeMerged(lists ...[]Proxy) []Proxy {
	used := map[string]bool{}
	var out []Proxy
	for _, list := range lists {
		for _, p := range list {
			name := fmt.Sprint(p["name"])
			if used[name] {
				p = cloneProxy(p)
				p["name"] = uniqueName(name, used)
			}
			used[fmt.Sprint(p["name"])] = true
			out = append(out, p)
		}
	}
	return out
}

func cloneProxy(p Proxy) Proxy {
	c := make(Proxy, len(p))
	for k, v := range p {
		c[k] = v
	}
	return c
}

// IsIPHost returns true if server is a bare IP (no domain DNS resolution needed).
func IsIPHost(s string) bool { return net.ParseIP(s) != nil }

// normalizeAuthorityPorts rewrites a URL whose authority port contains range/multi-port characters
// (e.g. host:20000-30000 or host:443,8443) into host:<firstPort> so net/url.Parse accepts it, and returns
// the original port specification so callers can map it to `ports` for protocols that support hopping.
// Only characters [0-9,\-~] are accepted in portsSpec to reject garbage safely.
func normalizeAuthorityPorts(raw string) (string, string) {
	idx := strings.Index(raw, "://")
	if idx < 0 {
		return raw, ""
	}
	rest := raw[idx+3:]
	end := len(rest)
	for i, c := range rest {
		if c == '/' || c == '?' || c == '#' {
			end = i
			break
		}
	}
	authority := rest[:end]
	userPrefix := ""
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		userPrefix = authority[:at+1]
		authority = authority[at+1:]
	}
	hostPart := authority
	portPart := ""
	if strings.HasPrefix(authority, "[") {
		closeIdx := strings.Index(authority, "]")
		if closeIdx < 0 {
			return raw, ""
		}
		hostPart = authority[:closeIdx+1]
		if closeIdx+2 < len(authority) && authority[closeIdx+1] == ':' {
			portPart = authority[closeIdx+2:]
		} else {
			return raw, ""
		}
	} else {
		colon := strings.LastIndex(authority, ":")
		if colon < 0 {
			return raw, ""
		}
		hostPart = authority[:colon]
		portPart = authority[colon+1:]
	}
	hostPart = userPrefix + hostPart
	if portPart == "" {
		return raw, ""
	}
	isAllDigits := true
	for _, c := range portPart {
		if c < '0' || c > '9' {
			isAllDigits = false
			break
		}
	}
	if isAllDigits {
		return raw, ""
	}
	for _, c := range portPart {
		if !((c >= '0' && c <= '9') || c == '-' || c == ',' || c == '~') {
			return raw, ""
		}
	}
	portsSpec := strings.ReplaceAll(portPart, "~", "-")
	fp := firstPortFromSpec(portsSpec)
	if fp < 1 || fp > 65535 {
		return raw, ""
	}
	newAuthority := hostPart + ":" + strconv.Itoa(fp)
	newURL := raw[:idx+3] + newAuthority + rest[end:]
	return newURL, portsSpec
}

func firstPortFromSpec(spec string) int {
	// Split by comma first (e.g. "443,20000-30000" or "20000-30000").
	firstGroup := spec
	if comma := strings.Index(spec, ","); comma >= 0 {
		firstGroup = spec[:comma]
	}
	if dash := strings.Index(firstGroup, "-"); dash >= 0 {
		firstGroup = firstGroup[:dash]
	}
	n, err := strconv.Atoi(strings.TrimSpace(firstGroup))
	if err != nil || n < 1 || n > 65535 {
		return 0
	}
	return n
}

func sanitizeUserinfoURL(raw string) (string, bool) {
	idx := strings.Index(raw, "://")
	if idx < 0 {
		return "", false
	}
	rest := raw[idx+3:]
	at := strings.Index(rest, "@")
	if at < 0 {
		return "", false
	}
	userinfo := rest[:at]
	if !strings.Contains(userinfo, " ") {
		return "", false
	}
	userinfo = strings.ReplaceAll(userinfo, " ", "%20")
	return raw[:idx+3] + userinfo + rest[at:], true
}
