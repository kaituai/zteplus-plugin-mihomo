package rules

import "github.com/kaituai/zteplus-plugin-mihomo/internal/config"

// BuiltinCommunityProxyDomains returns a curated offline list of common overseas domain suffixes
// used by whitelist mode ("社区代理列表，其他直连") so the mode works out of the box even when
// no remote rule-provider is enabled yet. Users can disable it (CommunityBuiltinOff) or extend
// it with remote rule-providers / proxy_overrides.
func BuiltinCommunityProxyDomains() []string {
	return []string{
		// Google / YouTube
		"google.com", "googleapis.com", "googleusercontent.com", "gstatic.com", "ggpht.com",
		"googlesyndication.com", "google.co.jp", "google.com.hk", "google.dev", "googleblog.com",
		"googleadservices.com", "gmail.com", "g.co", "goo.gl", "withgoogle.com", "android.com",
		"android.dev", "blogspot.com", "blogger.com", "firebaseio.com", "firebaseapp.com",
		"web.app", "youtube.com", "youtube-nocookie.com", "youtu.be", "ytimg.com", "yt.be",
		"googlevideo.com", "youtubei.googleapis.com", "youtube.googleapis.com",
		// AI services
		"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com", "openai.org",
		"anthropic.com", "claude.ai", "claude.com", "claudeusercontent.com", "perplexity.ai",
		"poe.com", "cursor.com", "cursor.sh", "x.ai", "grok.com", "gemini.google",
		"aistudio.google.com", "generativelanguage.googleapis.com", "githubcopilot.com",
		"huggingface.co", "hf.co", "huggingfaceusercontent.com",
		// Media / streaming
		"netflix.com", "netflix.net", "nflxso.net", "nflxvideo.net", "nflximg.net", "nflxext.com",
		"nflximg.com", "disneyplus.com", "disney-plus.net", "dssott.com", "bamgrid.com",
		"spotify.com", "scdn.co", "spotifycdn.com", "soundcloud.com", "sndcdn.com",
		"twitch.tv", "ttvnw.net", "vimeo.com", "vimeocdn.com", "hulu.com", "hbomax.com",
		// Social / messaging
		"x.com", "twitter.com", "t.co", "twimg.com", "facebook.com", "fbcdn.net", "fb.com",
		"instagram.com", "cdninstagram.com", "threads.net", "threads.com", "whatsapp.net",
		"whatsapp.com", "messenger.com", "discord.com", "discord.gg", "discordapp.com",
		"discordapp.net", "reddit.com", "redd.it", "redditmedia.com", "redditstatic.com",
		"telegram.org", "t.me", "telegra.ph", "telegram.me", "telesco.pe", "signal.org",
		// Developer / cloud
		"github.com", "github.io", "githubassets.com", "githubusercontent.com", "ghcr.io",
		"github.dev", "gitlab.com", "docker.io", "docker.com", "dockerstatic.com",
		"registry.k8s.io", "pkg.go.dev", "golang.org", "go.dev", "stackoverflow.com",
		"stackexchange.com", "npmjs.com", "jsdelivr.net",
		// Other common overseas sites
		"tumblr.com", "pinterest.com", "pinimg.com", "pixiv.net", "pximg.net", "medium.com",
		"substack.com", "quora.com", "wikipedia.org", "wikimedia.org", "wiktionary.org",
		"wikidata.org", "archive.org", "bbc.com", "bbc.co.uk", "nytimes.com", "bloomberg.com",
		"reuters.com", "wsj.com", "cnn.com", "dw.com", "voanews.com", "dropbox.com",
		"dropboxusercontent.com", "proton.me", "protonmail.com", "duckduckgo.com",
		"notion.so", "notion.site", "vercel.app", "vercel.com", "pages.dev",
	}
}

// BuiltinCommunityPayload returns mihomo domain-provider payload entries (+.domain = domain + subdomains).
func BuiltinCommunityPayload() []string {
	doms := BuiltinCommunityProxyDomains()
	out := make([]string, 0, len(doms))
	for _, d := range doms {
		out = append(out, "+."+d)
	}
	return out
}

// BuiltinGamesDomains returns game platform domain suffixes kept DIRECT when DirectGames is on.
func BuiltinGamesDomains() []string {
	for _, sc := range config.DefaultSceneRules() {
		if sc.ID == "scene-game-direct" {
			return append([]string(nil), sc.Domains...)
		}
	}
	return nil
}
