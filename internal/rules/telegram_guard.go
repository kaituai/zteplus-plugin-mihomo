package rules

// TelegramCIDRs returns the official Telegram IPv4 CIDR ranges (core.telegram.org/resources/cidr.txt
// plus Telegram DC range in 149.154.x.x) used to route pure-IP Telegram traffic (mini-apps,
// voice/video calls and direct DC sockets that carry no DNS domain) through the proxy.
func TelegramCIDRs() []string {
	return []string{
		"91.108.56.0/22",
		"91.108.4.0/22",
		"91.108.8.0/22",
		"91.108.16.0/22",
		"91.108.12.0/22",
		"149.154.160.0/20",
		"91.105.192.0/23",
		"91.108.20.0/22",
		"185.76.151.0/24",
		"149.154.164.0/22",
		"149.154.168.0/22",
		"149.154.172.0/22",
	}
}

// TelegramProxyDomains returns core Telegram domain suffixes kept on the proxy exit when TelegramProxy is on.
func TelegramProxyDomains() []string {
	return []string{
		"telegram.org", "telegram.me", "t.me", "telegra.ph", "telesco.pe", "tg.dev",
		"cdn-telegram.org", "telegram-cdn.org", "telegramdownload.com", "tx.me",
	}
}

// AppleDirectDomains returns App Store / iOS & macOS software update / Apple CDN domain suffixes
// kept DIRECT so Apple Store downloads never consume proxy bandwidth in outside/blacklist modes.
func AppleDirectDomains() []string {
	return []string{
		"apps.apple.com", "itunes.apple.com", "mzstatic.com", "itunes-apple.com.akadns.net",
		"apps-mzstatic.apple.com", "iosapps.itunes.apple.com", "osxapps.itunes.apple.com",
		"swcdn.apple.com", "swdownload.apple.com", "swscan.apple.com", "swdist.apple.com",
		"softwareupdate.apple.com", "mesu.apple.com", "gdmf.apple.com", "xp.apple.com",
		"apple-cloudkit.com", "apple-cloudkit.net", "icloud.com", "icloud-content.com",
		"apple.com.akadns.net", "apple.map.fastly.net", "aaplimg.com",
	}
}
