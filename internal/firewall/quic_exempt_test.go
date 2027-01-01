package firewall

import (
	"testing"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/rules"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

func TestCompileProvidesTelegramQUICExemptions(t *testing.T) {
	s := config.Default()
	s.CoreMode = config.CoreModeRule
	s.TelegramProxyOff = false
	s.Normalize()
	out := rules.Compile(s)
	if len(out.QuicExemptIPCIDRs) < 10 {
		t.Fatalf("expected Telegram CIDRs in QuicExemptIPCIDRs by default, got %d", len(out.QuicExemptIPCIDRs))
	}
	s.TelegramProxyOff = true
	outOff := rules.Compile(s)
	if len(outOff.QuicExemptIPCIDRs) != 0 {
		t.Fatalf("expected empty QuicExemptIPCIDRs when TelegramProxyOff=true, got %d", len(outOff.QuicExemptIPCIDRs))
	}
}
