package pluginhost

import (
	"path"
	"strings"
)

var blockedAdSuffixes = []string{
	"doubleclick.net",
	"googlesyndication.com",
	"googleadservices.com",
	"googletagservices.com",
	"googletagmanager.com",
	"google-analytics.com",
	"adservice.google.com",
	"pagead2.googlesyndication.com",
	"popads.net",
	"popcash.net",
	"mgid.com",
	"taboola.com",
	"outbrain.com",
	"adsterra.com",
	"adsterratools.com",
	"propellerads.com",
	"propellerclick.com",
	"exoclick.com",
	"histats.com",
	"criteo.com",
	"criteo.net",
	"adnxs.com",
	"rubiconproject.com",
	"pubmatic.com",
	"openx.net",
	"cnzz.com",
	"pos.baidu.com",
	"cpro.baidu.com",
	"hm.baidu.com",
	"mc.yandex.ru",
	"scorecardresearch.com",
	"quantserve.com",
	"juicyads.com",
	"trafficjunky.net",
	"onclickalgo.com",
	"acscdn.com",
	"bidswitch.net",
	"casalemedia.com",
	"adroll.com",
	"adsafeprotected.com",
	"moatads.com",
}

var mediaExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".bmp": true, ".ico": true, ".svg": true, ".avif": true, ".jfif": true,
	".mp4": true, ".webm": true, ".avi": true, ".mov": true, ".m3u8": true,
	".mp3": true, ".ogg": true, ".wav": true,
	".woff": true, ".woff2": true, ".ttf": true, ".eot": true, ".otf": true,
}

func isBlockedAdHost(host, urlPath string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if colon := strings.IndexByte(h, ':'); colon > 0 {
		h = h[:colon]
	}
	if h == "" {
		return false
	}
	for _, suf := range blockedAdSuffixes {
		if h == suf || strings.HasSuffix(h, "."+suf) {
			return true
		}
	}
	lp := strings.ToLower(urlPath)
	if strings.Contains(lp, "/pagead/") || strings.Contains(lp, "/adsense/") || strings.Contains(lp, "popunder") {
		return true
	}
	return false
}

func isMediaURLOrType(urlPath, contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	if strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "audio/") || strings.HasPrefix(ct, "font/") {
		return true
	}
	ext := strings.ToLower(path.Ext(strings.Split(urlPath, "?")[0]))
	return mediaExtensions[ext]
}

func isCSSURLOrType(urlPath, contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	if strings.Contains(ct, "text/css") {
		return true
	}
	ext := strings.ToLower(path.Ext(strings.Split(urlPath, "?")[0]))
	return ext == ".css"
}
