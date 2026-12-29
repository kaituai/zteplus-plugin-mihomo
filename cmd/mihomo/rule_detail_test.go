package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestListURLFor(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"https://x/meta/geo/geosite/gfw.mrs", "https://x/meta/geo/geosite/gfw.list"},
		{"https://x/meta/geo/geosite/cn.mrs", "https://x/meta/geo/geosite/cn.list"},
		{"https://x/a/category-ai-!cn.MRS", "https://x/a/category-ai-!cn.list"},
		{"https://x/a.rules.list", "https://x/a.rules.list"},
		{"https://x/a.yml", "https://x/a.yml"},
		{"https://x/a.yaml", "https://x/a.yaml"},
		{"https://x/a.txt", "https://x/a.txt"},
		{"  https://x/a.mrs  ", "https://x/a.list"},
		// 非可解析后缀必须返回空，UI 据此隐藏「查看规则」并提示无明文源
		{"https://x/a.zip", ""},
		{"https://x/a", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := listURLFor(c.in); got != c.want {
			t.Errorf("listURLFor(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSplitRuleEntries(t *testing.T) {
	raw := []byte("+.example.com\n\n# comment\n  *.cdn.example.net \nIP-CIDR,10.0.0.0/8\n")
	got := splitRuleEntries(raw)
	want := []string{"+.example.com", "*.cdn.example.net", "IP-CIDR,10.0.0.0/8"}
	if len(got) != len(want) {
		t.Fatalf("splitRuleEntries len = %d (%v), want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestRuleListPathSanitisesID(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "var", "run", "mihomo")
	a := &App{runDir: root}
	p := a.ruleListPath("../../etc/passwd")

	// 目录穿越必须被压平，绝不能写出 cache 目录之外
	if strings.Contains(filepath.Base(p), "..") {
		t.Errorf("path still contains traversal: %q", p)
	}
	wantDir := filepath.Join(root, "cache", "rule-providers", "list")
	if filepath.Dir(p) != wantDir {
		t.Errorf("path escaped cache dir: got %q, want dir %q", p, wantDir)
	}
	if !strings.HasSuffix(p, ".list") {
		t.Errorf("cache path must keep .list suffix: %q", p)
	}
}
