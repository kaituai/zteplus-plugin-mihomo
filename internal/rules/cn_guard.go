package rules

import (
	_ "embed"
	"strings"
)

// Embedded China IPv4 CIDR ranges (public aggregated allocation list from MetaCubeX/meta-rules-dat
// geo-lite/geoip/cn). Used by `oversea` (海外代理·国内直连) device policies to protect pure-IP traffic
// (such as WeChat long-connection / voice/video sockets that carry no SNI hostname) from being sent
// through overseas proxy exits.
//
//go:embed cn_ipv4_cidr.txt
var builtinChinaIPv4Raw string

// BuiltinChinaIPv4CIDRs returns deduplicated IPv4 CIDR strings from the embedded list.
func BuiltinChinaIPv4CIDRs() []string {
	lines := strings.Split(builtinChinaIPv4Raw, "\n")
	out := make([]string, 0, len(lines))
	seen := map[string]bool{}
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || strings.Contains(l, ":") || seen[l] {
			continue
		}
		seen[l] = true
		out = append(out, l)
	}
	return out
}

// BuiltinChinaDirectDomains are core domestic service suffixes (WeChat/QQ/Tencent, Alipay/Taobao,
// ByteDance/Douyin, Baidu, Bilibili, NetEase, Xiaomi, etc.) always kept on DIRECT + real-ip when
// any `oversea` device policy is active so domestic apps never get proxied overseas.
func BuiltinChinaDirectDomains() []string {
	return []string{
		// Tencent / WeChat / QQ / Tencent Pay / Tencent Video / Cloud
		"qq.com", "qq.com.cn", "tencent.com", "tencent.com.cn", "tencentcloud.com", "tencent-cloud.net",
		"tencentyun.com", "weixin.qq.com", "wechat.com", "wechatapp.com", "wechatpay.cn", "weixinbridge.com",
		"qpic.cn", "qlogo.cn", "gtimg.com", "gtimg.cn", "idqqimg.com", "myqcloud.com", "qcloud.com",
		"tenpay.com", "weiyun.com", "qzone.com", "qzone.qq.com", "tencentvideo.com", "v.qq.com",
		// Alibaba / Alipay / Taobao / Tmall / Cainiao / Aliyun
		"taobao.com", "tmall.com", "alipay.com", "alipay.cn", "alipayobjects.com", "alicdn.com", "alibaba.com",
		"aliyun.com", "aliyuncs.com", "taobaocdn.com", "tbcdn.cn", "cainiao.com", "cainiao.com.cn", "ele.me", "elemecdn.com",
		// ByteDance / Douyin / Toutiao / Xigua
		"douyin.com", "douyinpic.com", "douyincdn.com", "douyinstatic.com", "bytecdn.cn", "bytedance.com",
		"toutiao.com", "toutiaoimg.com", "ixigua.com", "snssdk.com", "amemv.com", "pstatp.com", "byteimg.com",
		// Baidu / Bilibili / NetEase
		"baidu.com", "baidubce.com", "baidu.com.cn", "bdstatic.com", "bdimg.com", "bdydns.com",
		"bilibili.com", "bilibili.tv", "biliapi.net", "biliapi.com", "hdslb.com", "bilivideo.com",
		"163.com", "126.com", "126.net", "163yun.com", "netease.com", "music.163.com",
		// JD / Pinduoduo / Meituan / Didi
		"jd.com", "jdcloud.com", "360buyimg.com", "pinduoduo.com", "yangkeduo.com", "meituan.com", "meituan.net", "dianping.com",
		// Xiaomi / Huawei / Oppo / Vivo system & push services
		"xiaomi.com", "miui.com", "xiaomi.net", "mi-img.com", "huawei.com", "huaweicloud.com", "dbankcdn.com", "hicloud.com",
		"oppo.com", "heytap.com", "coloros.com", "vivo.com.cn", "vivoglobal.com",
		// China telecom carriers / CDN
		"10086.cn", "chinamobile.com", "189.cn", "chinatelecom.com.cn", "10010.com", "chinaunicom.com", "cdn20.com",
	}
}
