package pluginhost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"azursql/internal/applog"
	xnethtml "golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

var (
	reCSSUrl        = regexp.MustCompile(`(?i)(url\(\s*)(["']?)([^)"']+)(["']?)(\s*\))`)
	reHeadOpen      = regexp.MustCompile(`(?i)<head[^>]*>`)
	reBodyClose     = regexp.MustCompile(`(?i)</body>`)
	reHTMLOpen      = regexp.MustCompile(`(?i)<html[^>]*>`)
	reHTMLDocMarker = regexp.MustCompile(`(?i)<(?:!doctype\s+html|html\b|head\b|body\b)`)
)

func isDocumentNavigationRequest(r *http.Request) bool {
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Requested-With")), "XMLHttpRequest") {
		return false
	}
	dest := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Dest")))
	if dest != "" && dest != "document" && dest != "iframe" {
		return false
	}
	return true
}

func looksLikeHTMLDocument(htmlText string) bool {
	if len(htmlText) > 4096 {
		htmlText = htmlText[:4096]
	}
	return reHTMLDocMarker.MatchString(htmlText)
}

type ProxyOptions struct {
	NoImg   bool `json:"noImg"`
	NoCSS   bool `json:"noCSS"`
	AdBlock bool `json:"adBlock"`
}

type pluginCookieRecord struct {
	URL     string         `json:"url"`
	Cookies []*http.Cookie `json:"cookies"`
}

type pluginHTTPClient struct {
	client     *http.Client
	jar        *cookiejar.Jar
	cookiePath string
	mu         sync.Mutex
	knownURLs  map[string]struct{}
}

func newPluginHTTPClient(cookiePath string) *pluginHTTPClient {
	jar, _ := cookiejar.New(nil)
	pc := &pluginHTTPClient{
		jar:        jar,
		cookiePath: cookiePath,
		knownURLs:  make(map[string]struct{}),
		client: &http.Client{
			Jar:     jar,
			Timeout: 25 * time.Second,
			Transport: &http.Transport{
				Proxy: systemProxyFunc,
			},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	pc.loadCookies()
	return pc
}

func (pc *pluginHTTPClient) loadCookies() {
	raw, err := os.ReadFile(pc.cookiePath)
	if err != nil {
		return
	}
	var recs []pluginCookieRecord
	if json.Unmarshal(raw, &recs) != nil {
		return
	}
	for _, r := range recs {
		u, err := url.Parse(r.URL)
		if err != nil {
			continue
		}
		pc.knownURLs[r.URL] = struct{}{}
		pc.jar.SetCookies(u, r.Cookies)
	}
}

func (pc *pluginHTTPClient) trackAndSave(u *url.URL) {
	if u == nil || u.Scheme == "" || u.Host == "" {
		return
	}
	base := u.Scheme + "://" + u.Host + "/"
	pc.mu.Lock()
	defer pc.mu.Unlock()
	pc.knownURLs[base] = struct{}{}
	recs := make([]pluginCookieRecord, 0, len(pc.knownURLs))
	for bu := range pc.knownURLs {
		pu, err := url.Parse(bu)
		if err != nil {
			continue
		}
		cks := pc.jar.Cookies(pu)
		if len(cks) > 0 {
			recs = append(recs, pluginCookieRecord{URL: bu, Cookies: cks})
		}
	}
	if err := os.MkdirAll(filepath.Dir(pc.cookiePath), 0o700); err == nil {
		if raw, merr := json.Marshal(recs); merr == nil {
			_ = os.WriteFile(pc.cookiePath, raw, 0o600)
		}
	}
}

func (m *Manager) getProxyClient(pluginID string) *pluginHTTPClient {
	m.mu.Lock()
	defer m.mu.Unlock()
	if pc, ok := m.proxyClients[pluginID]; ok {
		return pc
	}
	cpath := filepath.Join(m.dataDir, "plugins", pluginID, "cookies.json")
	pc := newPluginHTTPClient(cpath)
	m.proxyClients[pluginID] = pc
	return pc
}

func (m *Manager) getProxyOptions(pluginID string) ProxyOptions {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if o, ok := m.proxyOpts[pluginID]; ok {
		return o
	}
	return ProxyOptions{NoImg: false, AdBlock: true}
}

func (m *Manager) setProxyOptions(pluginID string, o ProxyOptions) {
	m.mu.Lock()
	m.proxyOpts[pluginID] = o
	m.mu.Unlock()
}

func parseProxiedTarget(proxyPath, rawQuery string) (*url.URL, string, error) {
	// Expected: /p/<pluginId>/<scheme>/<host>/<rest...>
	trimmed := strings.TrimPrefix(proxyPath, "/p/")
	parts := strings.SplitN(trimmed, "/", 4)
	if len(parts) < 3 {
		return nil, "", fmt.Errorf("invalid proxy path %q", proxyPath)
	}
	pluginID := parts[0]
	if !isSafeID(pluginID) {
		return nil, "", fmt.Errorf("invalid plugin id %q", pluginID)
	}
	scheme := strings.ToLower(parts[1])
	if scheme != "http" && scheme != "https" {
		return nil, "", fmt.Errorf("unsupported scheme %q", scheme)
	}
	host := parts[2]
	rest := "/"
	if len(parts) == 4 && parts[3] != "" {
		rest = "/" + parts[3]
	}
	targetStr := scheme + "://" + host + rest
	if rawQuery != "" {
		targetStr += "?" + rawQuery
	}
	u, err := url.Parse(targetStr)
	if err != nil || u.Host == "" {
		return nil, "", fmt.Errorf("invalid target URL")
	}
	return u, pluginID, nil
}

func buildProxyPath(pluginID string, absURL *url.URL) string {
	p := absURL.EscapedPath()
	if p == "" {
		p = "/"
	}
	out := fmt.Sprintf("/p/%s/%s/%s%s", pluginID, absURL.Scheme, absURL.Host, p)
	if absURL.RawQuery != "" {
		out += "?" + absURL.RawQuery
	}
	if absURL.Fragment != "" {
		out += "#" + absURL.Fragment
	}
	return out
}

func rewriteRelativeOrAbsURL(pluginID string, baseURL *url.URL, raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "/p/") || strings.HasPrefix(s, "/local/") ||
		strings.HasPrefix(s, "/ext-") || strings.HasPrefix(s, "/api/") || strings.HasPrefix(s, "/runtime/") {
		return raw
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "javascript:") || strings.HasPrefix(low, "mailto:") ||
		strings.HasPrefix(low, "tel:") || strings.HasPrefix(low, "data:") || strings.HasPrefix(low, "blob:") {
		return raw
	}
	ref, err := url.Parse(s)
	if err != nil {
		return raw
	}
	resolved := baseURL.ResolveReference(ref)
	if resolved.Scheme != "http" && resolved.Scheme != "https" {
		return raw
	}
	return buildProxyPath(pluginID, resolved)
}

func extractProxiedURL(rawURL string) (*url.URL, string, bool) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, "", false
	}
	u, err := url.Parse(rawURL)
	if err != nil || !strings.HasPrefix(u.Path, "/p/") {
		return nil, "", false
	}
	target, pluginID, err := parseProxiedTarget(u.Path, u.RawQuery)
	if err != nil {
		return nil, "", false
	}
	return target, pluginID, true
}

func isSkippedProxyRequestHeader(lk string) bool {
	if strings.HasPrefix(lk, "sec-fetch-") || strings.HasPrefix(lk, "sec-ch-") {
		return true
	}
	switch lk {
	case "host", "connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
		"te", "trailers", "transfer-encoding", "upgrade", "content-length",
		"accept-encoding", "origin", "referer", "cookie", "user-agent", "x-azur-token":
		return true
	}
	return false
}

func mirrorNonHTTPOnlyCookies(w http.ResponseWriter, pluginID string, targetURL *url.URL, cookies []*http.Cookie) {
	if len(cookies) == 0 {
		return
	}
	cookiePath := fmt.Sprintf("/p/%s/%s/%s", pluginID, targetURL.Scheme, targetURL.Host)
	for _, c := range cookies {
		if c == nil || c.HttpOnly {
			continue
		}
		http.SetCookie(w, &http.Cookie{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   "",
			Path:     cookiePath,
			Expires:  c.Expires,
			MaxAge:   c.MaxAge,
			Secure:   false,
			HttpOnly: false,
			SameSite: http.SameSiteLaxMode,
		})
	}
}

func (m *Manager) handleProxy(w http.ResponseWriter, r *http.Request) {
	targetURL, pluginID, err := parseProxiedTarget(r.URL.Path, r.URL.RawQuery)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	opts := m.getProxyOptions(pluginID)

	if opts.AdBlock && isBlockedAdHost(targetURL.Hostname(), targetURL.Path) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if opts.NoImg && isMediaURLOrType(targetURL.Path, "") {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if opts.NoCSS && isCSSURLOrType(targetURL.Path, "") {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		return
	}

	var reqBody io.Reader
	if r.Body != nil && (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch) {
		reqBody = r.Body
	}
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL.String(), reqBody)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	for k, vals := range r.Header {
		if isSkippedProxyRequestHeader(strings.ToLower(k)) {
			continue
		}
		for _, v := range vals {
			upReq.Header.Add(k, v)
		}
	}
	upReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	upReq.Header.Set("Accept-Language", "vi-VN,vi;q=0.9,zh-CN;q=0.8,en;q=0.7")
	startedAt := time.Now()
	if upReq.Header.Get("Accept") == "" {
		upReq.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
	}
	if refTarget, _, ok := extractProxiedURL(r.Header.Get("Referer")); ok {
		upReq.Header.Set("Referer", refTarget.String())
	} else {
		upReq.Header.Set("Referer", targetURL.Scheme+"://"+targetURL.Host+"/")
	}
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.Header.Get("Origin") != "" {
		upReq.Header.Set("Origin", targetURL.Scheme+"://"+targetURL.Host)
	}

	pc := m.getProxyClient(pluginID)
	if browserCookies := r.Cookies(); len(browserCookies) > 0 {
		rootURL := &url.URL{Scheme: targetURL.Scheme, Host: targetURL.Host, Path: "/"}
		existing := make(map[string]string)
		for _, ec := range pc.jar.Cookies(rootURL) {
			existing[ec.Name] = ec.Value
		}
		normalized := make([]*http.Cookie, 0, len(browserCookies))
		changed := false
		for _, c := range browserCookies {
			if c == nil || c.Name == "" {
				continue
			}
			if val, ok := existing[c.Name]; !ok || val != c.Value {
				changed = true
			}
			normalized = append(normalized, &http.Cookie{
				Name:  c.Name,
				Value: c.Value,
				Path:  "/",
			})
		}
		if len(normalized) > 0 {
			pc.jar.SetCookies(rootURL, normalized)
			if changed {
				pc.trackAndSave(rootURL)
			}
		}
	}
	resp, err := pc.client.Do(upReq)
	if err != nil {
		msg := "Proxy request failed: " + err.Error()
		applog.Error("MINIWEB", "Proxy %s %s failed (%dms): %v", r.Method, targetURL.String(), time.Since(startedAt).Milliseconds(), err)
		if isDocumentNavigationRequest(r) {
			m.renderProxyErrorHTML(w, http.StatusBadGateway, targetURL.String(), msg)
		} else {
			http.Error(w, msg, http.StatusBadGateway)
		}
		return
	}
	defer resp.Body.Close()

	respCookies := resp.Cookies()
	if len(respCookies) > 0 {
		pc.trackAndSave(targetURL)
	}

	ct := resp.Header.Get("Content-Type")
	if opts.NoImg && isMediaURLOrType(targetURL.Path, ct) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if opts.NoCSS && isCSSURLOrType(targetURL.Path, ct) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		return
	}

	// Handle 3xx redirect by rewriting Location through /p/<pluginId>/...
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		mirrorNonHTTPOnlyCookies(w, pluginID, targetURL, respCookies)
		if loc := resp.Header.Get("Location"); loc != "" {
			applog.Info("MINIWEB", "Proxy redirect %d %s -> %s", resp.StatusCode, targetURL.String(), loc)
			w.Header().Set("Location", rewriteRelativeOrAbsURL(pluginID, targetURL, loc))
		}
		w.WriteHeader(resp.StatusCode)
		return
	}

	for k, vals := range resp.Header {
		lk := strings.ToLower(k)
		switch lk {
		case "x-frame-options", "content-security-policy", "content-security-policy-report-only",
			"x-content-type-options", "content-length", "content-encoding", "transfer-encoding",
			"set-cookie", "strict-transport-security":
			continue
		}
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	mirrorNonHTTPOnlyCookies(w, pluginID, targetURL, respCookies)

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 12*1024*1024))
	if err != nil {
		msg := "Read upstream failed: " + err.Error()
		applog.Error("MINIWEB", "Read upstream %s failed (%dms): %v", targetURL.String(), time.Since(startedAt).Milliseconds(), err)
		if isDocumentNavigationRequest(r) {
			m.renderProxyErrorHTML(w, http.StatusBadGateway, targetURL.String(), msg)
		} else {
			http.Error(w, msg, http.StatusBadGateway)
		}
		return
	}

	ctLower := strings.ToLower(ct)
	if (strings.Contains(ctLower, "text/html") || strings.Contains(ctLower, "application/xhtml+xml")) && isDocumentNavigationRequest(r) {
		utf8HTML := decodeHTMLToUTF8(bodyBytes, ct)
		if looksLikeHTMLDocument(utf8HTML) {
			rewritten, extCount := m.rewriteAndInjectHTML(pluginID, targetURL, utf8HTML)
			elapsedMs := time.Since(startedAt).Milliseconds()
			if resp.StatusCode >= 400 {
				applog.Warn("MINIWEB", "Loaded HTML %s (status=%d, bytes=%d, ext=%d, %dms)", targetURL.String(), resp.StatusCode, len(rewritten), extCount, elapsedMs)
			} else {
				applog.Info("MINIWEB", "Loaded HTML %s (status=%d, bytes=%d, ext=%d, %dms)", targetURL.String(), resp.StatusCode, len(rewritten), extCount, elapsedMs)
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(resp.StatusCode)
			_, _ = w.Write(rewritten)
			return
		}
	}

	if resp.StatusCode >= 400 {
		applog.Warn("MINIWEB", "Proxy %s %s returned status=%d (%dms)", r.Method, targetURL.String(), resp.StatusCode, time.Since(startedAt).Milliseconds())
	}

	if strings.Contains(ctLower, "text/css") {
		rewrittenCSS := reCSSUrl.ReplaceAllStringFunc(string(bodyBytes), func(match string) string {
			sub := reCSSUrl.FindStringSubmatch(match)
			if len(sub) < 6 {
				return match
			}
			return sub[1] + sub[2] + rewriteRelativeOrAbsURL(pluginID, targetURL, sub[3]) + sub[4] + sub[5]
		})
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(resp.StatusCode)
		_, _ = io.WriteString(w, rewrittenCSS)
		return
	}

	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(bodyBytes)
}

func decodeHTMLToUTF8(raw []byte, contentType string) string {
	r, err := charset.NewReader(bytes.NewReader(raw), contentType)
	if err == nil {
		if decoded, rerr := io.ReadAll(r); rerr == nil && len(decoded) > 0 {
			return string(decoded)
		}
	}
	return string(raw)
}

func rewriteHTMLAttributes(pluginID string, baseURL *url.URL, htmlText string) string {
	z := xnethtml.NewTokenizer(strings.NewReader(htmlText))
	var out strings.Builder
	out.Grow(len(htmlText))
	for {
		tt := z.Next()
		raw := append([]byte(nil), z.Raw()...)
		if tt == xnethtml.ErrorToken {
			if len(raw) > 0 {
				out.Write(raw)
			}
			break
		}
		if tt != xnethtml.StartTagToken && tt != xnethtml.SelfClosingTagToken {
			out.Write(raw)
			continue
		}
		tok := z.Token()
		tag := strings.ToLower(tok.Data)
		changed := false
		if tag == "meta" {
			hasContentType := false
			contentIdx := -1
			for i := range tok.Attr {
				k := strings.ToLower(tok.Attr[i].Key)
				if k == "charset" && !strings.EqualFold(strings.TrimSpace(tok.Attr[i].Val), "utf-8") {
					tok.Attr[i].Val = "utf-8"
					changed = true
				} else if k == "http-equiv" && strings.EqualFold(strings.TrimSpace(tok.Attr[i].Val), "content-type") {
					hasContentType = true
				} else if k == "content" {
					contentIdx = i
				}
			}
			if hasContentType && contentIdx >= 0 && !strings.EqualFold(strings.TrimSpace(tok.Attr[contentIdx].Val), "text/html; charset=utf-8") {
				tok.Attr[contentIdx].Val = "text/html; charset=utf-8"
				changed = true
			}
		} else {
			for i := range tok.Attr {
				k := strings.ToLower(tok.Attr[i].Key)
				if k == "href" || k == "src" || k == "action" || k == "poster" {
					rewritten := rewriteRelativeOrAbsURL(pluginID, baseURL, tok.Attr[i].Val)
					if rewritten != tok.Attr[i].Val {
						tok.Attr[i].Val = rewritten
						changed = true
					}
				}
			}
			if changed && (tag == "script" || tag == "link") {
				filtered := tok.Attr[:0]
				for _, a := range tok.Attr {
					if strings.ToLower(a.Key) == "integrity" {
						continue
					}
					filtered = append(filtered, a)
				}
				tok.Attr = filtered
			}
		}
		if changed {
			out.WriteString(tok.String())
		} else {
			out.Write(raw)
		}
	}
	return out.String()
}

func (m *Manager) rewriteAndInjectHTML(pluginID string, targetURL *url.URL, htmlText string) ([]byte, int) {
	// Normalize charset meta and rewrite HTML URL attributes safely without touching <script>/<style> bodies
	htmlText = rewriteHTMLAttributes(pluginID, targetURL, htmlText)

	// Build head injection: page-bridge.js + extension shims
	pageCfgJSON, _ := json.Marshal(map[string]string{
		"targetUrl": targetURL.String(),
		"pluginId":  pluginID,
		"token":     m.token,
	})
	var headInject strings.Builder
	headInject.WriteString(`<script>window.__AZUR_PAGE_CFG__=`)
	headInject.Write(pageCfgJSON)
	headInject.WriteString(`;</script>`)
	headInject.WriteString(`<script src="/runtime/page-bridge.js"></script>`)

	// Discover enabled extensions matching this targetURL
	exts, _ := m.ListExtensions(pluginID)
	extInjectCount := 0
	var bodyInject strings.Builder
	for _, ext := range exts {
		if !ext.Enabled {
			continue
		}
		shimCfgJSON, _ := json.Marshal(map[string]string{
			"pluginId":  pluginID,
			"extId":     ext.ID,
			"token":     m.token,
			"role":      "content",
			"targetUrl": targetURL.String(),
		})
		var extScripts []string
		var extStyles []string
		for _, cs := range ext.ContentScripts {
			matched := false
			for _, pat := range cs.Matches {
				if matchURLPattern(pat, targetURL.String()) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			extStyles = append(extStyles, cs.CSS...)
			extScripts = append(extScripts, cs.JS...)
		}
		if len(extScripts) == 0 && len(extStyles) == 0 {
			continue
		}
		extInjectCount++
		headInject.WriteString(`<script>window.__AZUR_SHIM_CFG__=`)
		headInject.Write(shimCfgJSON)
		headInject.WriteString(`;</script><script src="/runtime/ext-shim.js"></script>`)
		for _, cssRel := range extStyles {
			headInject.WriteString(`<link rel="stylesheet" href="/ext-raw/`)
			headInject.WriteString(url.PathEscape(pluginID))
			headInject.WriteByte('/')
			headInject.WriteString(url.PathEscape(ext.ID))
			headInject.WriteByte('/')
			headInject.WriteString(cssRel)
			headInject.WriteString(`">`)
		}
		for _, jsRel := range extScripts {
			bodyInject.WriteString(`<script src="/ext-content/`)
			bodyInject.WriteString(url.PathEscape(pluginID))
			bodyInject.WriteByte('/')
			bodyInject.WriteString(url.PathEscape(ext.ID))
			bodyInject.WriteByte('/')
			bodyInject.WriteString(jsRel)
			bodyInject.WriteString(`?token=`)
			bodyInject.WriteString(url.QueryEscape(m.token))
			bodyInject.WriteString(`"></script>`)
		}
	}

	if reHeadOpen.MatchString(htmlText) {
		loc := reHeadOpen.FindStringIndex(htmlText)
		htmlText = htmlText[:loc[1]] + headInject.String() + htmlText[loc[1]:]
	} else if reHTMLOpen.MatchString(htmlText) {
		loc := reHTMLOpen.FindStringIndex(htmlText)
		htmlText = htmlText[:loc[1]] + "<head>" + headInject.String() + "</head>" + htmlText[loc[1]:]
	} else {
		htmlText = "<head>" + headInject.String() + "</head>" + htmlText
	}

	if bodyInject.Len() > 0 {
		if reBodyClose.MatchString(htmlText) {
			loc := reBodyClose.FindStringIndex(htmlText)
			htmlText = htmlText[:loc[0]] + bodyInject.String() + htmlText[loc[0]:]
		} else {
			htmlText += bodyInject.String()
		}
	}
	return []byte(htmlText), extInjectCount
}

func (m *Manager) renderProxyErrorHTML(w http.ResponseWriter, status int, targetURL, errMsg string) {
	payloadJSON, _ := json.Marshal(map[string]string{
		"type":  "miniweb:error",
		"url":   targetURL,
		"error": errMsg,
	})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><title>Load Failed</title>
<style>
body{margin:0;padding:28px;font-family:"Segoe UI",Tahoma,Arial,sans-serif;background:#1B2226;color:#D4DCE2;display:flex;align-items:center;justify-content:center;min-height:80vh;box-sizing:border-box}
.card{max-width:600px;width:100%%;background:#232C31;border:1px solid #334047;border-radius:4px;padding:18px 20px}
.title{font-size:15px;font-weight:600;color:#F87171;margin:0 0 8px}
.url{font-size:12px;color:#8EA1AE;word-break:break-all;margin:0 0 10px}
.msg{font-family:Consolas,monospace;font-size:12px;background:#161C20;border:1px solid #2D3940;padding:10px;border-radius:3px;white-space:pre-wrap;word-break:break-word;color:#E2E8F0;margin:0 0 14px}
.btn{background:#11769C;border:1px solid #158AB6;color:#FFF;padding:5px 14px;border-radius:3px;cursor:pointer;font-size:12px}
.btn:hover{background:#1486B0}
</style></head><body><div class="card">
<div class="title">Cannot load page (HTTP %d)</div>
<div class="url">%s</div>
<pre class="msg">%s</pre>
<button class="btn" onclick="location.reload()">Retry</button>
</div><script>try{window.parent.postMessage(%s,'*');}catch(e){}</script></body></html>`,
		status, html.EscapeString(targetURL), html.EscapeString(errMsg), string(payloadJSON))
}

func (m *Manager) handleExtFetch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("token") != m.token {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		http.Error(w, "invalid target url", http.StatusBadRequest)
		return
	}

	var reqBody io.Reader
	if r.Body != nil && r.Method != http.MethodGet && r.Method != http.MethodHead {
		reqBody = r.Body
	}
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, u.String(), reqBody)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		upReq.Header.Set("Content-Type", ct)
	}
	if acc := r.Header.Get("Accept"); acc != "" {
		upReq.Header.Set("Accept", acc)
	}
	upReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")

	client := &http.Client{
		Timeout:   20 * time.Second,
		Transport: &http.Transport{Proxy: systemProxyFunc},
	}
	resp, err := client.Do(upReq)
	if err != nil {
		applog.Error("MINIWEB", "ext-fetch %s %s failed: %v", r.Method, u.String(), err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		applog.Warn("MINIWEB", "ext-fetch %s %s returned status=%d", r.Method, u.String(), resp.StatusCode)
	}

	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 8*1024*1024))
}

func (m *Manager) handleExtContent(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("token") != m.token {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/ext-content/")
	parts := strings.SplitN(trimmed, "/", 3)
	if len(parts) < 3 {
		http.NotFound(w, r)
		return
	}
	pluginID, extID, rel := parts[0], parts[1], parts[2]
	if !isSafeID(pluginID) || !isSafeID(extID) {
		http.NotFound(w, r)
		return
	}
	extRoot := filepath.Join(m.extensionsRoot(pluginID), extID)
	fullPath, ok := resolveUnder(extRoot, rel)
	if !ok {
		http.NotFound(w, r)
		return
	}
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	idLit := strconv.Quote(extID)
	_, _ = fmt.Fprintf(w,
		"(function(){var __e=window.__AZUR_MAKE_EXT_ENV__&&window.__AZUR_MAKE_EXT_ENV__(%s);if(!__e)return;(function(window,self,top,location,chrome,fetch,XMLHttpRequest){try{\n%s\n}catch(err){console.error('[ext:'+ %s +']',err);}}).apply(__e.window,[__e.window,__e.window,__e.top,__e.location,__e.chrome,__e.fetch,__e.XMLHttpRequest]);})();",
		idLit, string(raw), idLit,
	)
}
