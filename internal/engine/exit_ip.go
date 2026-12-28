package engine

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ExitInfo stores the real egress IP and GeoIP metadata measured through an isolated node.
type ExitInfo struct {
	Node        string `json:"node"`
	IP          string `json:"ip,omitempty"`
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
	City        string `json:"city,omitempty"`
	Org         string `json:"org,omitempty"`
	ASN         string `json:"asn,omitempty"`
	Summary     string `json:"summary"`
	CheckedAt   string `json:"checked_at,omitempty"`
	Error       string `json:"error,omitempty"`
}

// ProbeNodeExitInfo switches the isolated BENCH-SPEED group to nodeName and queries GeoIP endpoints
// through the loopback mixed listener (LAN traffic is never affected).
func (c *Client) ProbeNodeExitInfo(ctx context.Context, httpPort int, nodeName string) ExitInfo {
	out := ExitInfo{
		Node:      nodeName,
		CheckedAt: time.Now().Format("15:04:05"),
	}
	if err := c.SelectProxy(ctx, GroupSpeedBench, nodeName); err != nil {
		out.Error = "切换探测通道失败"
		out.Summary = "探测失败"
		return out
	}
	time.Sleep(120 * time.Millisecond)

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", httpPort))
	tr := &http.Transport{
		Proxy:               http.ProxyURL(proxyURL),
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: 8 * time.Second,
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
	}
	defer tr.CloseIdleConnections()
	cl := &http.Client{Transport: tr, Timeout: 10 * time.Second}

	// Candidate 1: ip-api.com (HTTP, fast, localized zh-CN country/city + ISP/AS).
	if info, ok := probeIPAPI(ctx, cl, nodeName); ok {
		return info
	}
	// Candidate 2: ipwho.is (HTTPS, clean JSON).
	if info, ok := probeIPWhoIs(ctx, cl, nodeName); ok {
		return info
	}
	// Candidate 3: api.ip.sb (HTTPS fallback).
	if info, ok := probeIPSb(ctx, cl, nodeName); ok {
		return info
	}

	out.Error = "落地探测超时"
	out.Summary = "探测超时"
	return out
}

func probeIPAPI(ctx context.Context, cl *http.Client, nodeName string) (ExitInfo, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://ip-api.com/json/?fields=status,country,countryCode,city,isp,org,as,query&lang=zh-CN", nil)
	if err != nil {
		return ExitInfo{}, false
	}
	req.Header.Set("User-Agent", "curl/8.5")
	resp, err := cl.Do(req)
	if err != nil {
		return ExitInfo{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ExitInfo{}, false
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var doc struct {
		Status      string `json:"status"`
		Country     string `json:"country"`
		CountryCode string `json:"countryCode"`
		City        string `json:"city"`
		ISP         string `json:"isp"`
		Org         string `json:"org"`
		AS          string `json:"as"`
		Query       string `json:"query"`
	}
	if json.Unmarshal(b, &doc) != nil || doc.Status != "success" || doc.Query == "" {
		return ExitInfo{}, false
	}
	org := firstNonEmptyStr(doc.Org, doc.ISP)
	return finalizeExitInfo(ExitInfo{
		Node:        nodeName,
		IP:          doc.Query,
		Country:     doc.Country,
		CountryCode: strings.ToUpper(doc.CountryCode),
		City:        doc.City,
		Org:         org,
		ASN:         doc.AS,
	}), true
}

func probeIPWhoIs(ctx context.Context, cl *http.Client, nodeName string) (ExitInfo, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://ipwho.is/", nil)
	if err != nil {
		return ExitInfo{}, false
	}
	req.Header.Set("User-Agent", "curl/8.5")
	resp, err := cl.Do(req)
	if err != nil {
		return ExitInfo{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ExitInfo{}, false
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var doc struct {
		Success     bool   `json:"success"`
		IP          string `json:"ip"`
		Country     string `json:"country"`
		CountryCode string `json:"country_code"`
		City        string `json:"city"`
		Connection  struct {
			ASN int    `json:"asn"`
			Org string `json:"org"`
			ISP string `json:"isp"`
		} `json:"connection"`
	}
	if json.Unmarshal(b, &doc) != nil || !doc.Success || doc.IP == "" {
		return ExitInfo{}, false
	}
	asn := ""
	if doc.Connection.ASN > 0 {
		asn = fmt.Sprintf("AS%d", doc.Connection.ASN)
	}
	return finalizeExitInfo(ExitInfo{
		Node:        nodeName,
		IP:          doc.IP,
		Country:     doc.Country,
		CountryCode: strings.ToUpper(doc.CountryCode),
		City:        doc.City,
		Org:         firstNonEmptyStr(doc.Connection.Org, doc.Connection.ISP),
		ASN:         asn,
	}), true
}

func probeIPSb(ctx context.Context, cl *http.Client, nodeName string) (ExitInfo, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ip.sb/geoip", nil)
	if err != nil {
		return ExitInfo{}, false
	}
	req.Header.Set("User-Agent", "curl/8.5")
	resp, err := cl.Do(req)
	if err != nil {
		return ExitInfo{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ExitInfo{}, false
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var doc struct {
		IP           string `json:"ip"`
		Country      string `json:"country"`
		CountryCode  string `json:"country_code"`
		City         string `json:"city"`
		Organization string `json:"organization"`
		ISP          string `json:"isp"`
		ASN          int    `json:"asn"`
	}
	if json.Unmarshal(b, &doc) != nil || doc.IP == "" {
		return ExitInfo{}, false
	}
	asn := ""
	if doc.ASN > 0 {
		asn = fmt.Sprintf("AS%d", doc.ASN)
	}
	return finalizeExitInfo(ExitInfo{
		Node:        nodeName,
		IP:          doc.IP,
		Country:     doc.Country,
		CountryCode: strings.ToUpper(doc.CountryCode),
		City:        doc.City,
		Org:         firstNonEmptyStr(doc.Organization, doc.ISP),
		ASN:         asn,
	}), true
}

func finalizeExitInfo(info ExitInfo) ExitInfo {
	info.CheckedAt = time.Now().Format("15:04:05")
	parts := []string{}
	if info.CountryCode != "" {
		parts = append(parts, info.CountryCode)
	}
	if info.Country != "" {
		parts = append(parts, info.Country)
	}
	if info.City != "" && info.City != info.Country {
		parts = append(parts, info.City)
	}
	if len(parts) == 0 && info.IP != "" {
		parts = append(parts, info.IP)
	}
	info.Summary = strings.Join(parts, " · ")
	return info
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
