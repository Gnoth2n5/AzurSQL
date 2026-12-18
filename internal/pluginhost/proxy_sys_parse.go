package pluginhost

import (
	"net/url"
	"strings"
)

// parseWindowsProxyString parses a WinHTTP proxy string such as
// "127.0.0.1:8080", "http=p1:8080;https=p2:8443", or "PROXY host:8080; DIRECT"
// and returns a full proxy URL for the requested target scheme.
func parseWindowsProxyString(raw, scheme string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "DIRECT") {
		return ""
	}
	scheme = strings.ToLower(strings.TrimSpace(scheme))

	var exactMatch string
	var httpMatch string
	var socksMatch string
	var genericMatch string

	// WinHTTP proxy lists can be separated by ';' or spaces, sometimes prefixed with "PROXY ".
	tokens := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ';' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
	})

	for i := 0; i < len(tokens); i++ {
		tok := strings.TrimSpace(tokens[i])
		if tok == "" || strings.EqualFold(tok, "DIRECT") {
			continue
		}
		if strings.EqualFold(tok, "PROXY") {
			continue
		}
		if strings.EqualFold(tok, "SOCKS") || strings.EqualFold(tok, "SOCKS5") || strings.EqualFold(tok, "SOCKS4") {
			if i+1 < len(tokens) {
				i++
				if socksMatch == "" {
					socksMatch = ensureProxyScheme(tokens[i], "socks5")
				}
			}
			continue
		}

		if k, v, ok := strings.Cut(tok, "="); ok {
			k = strings.ToLower(strings.TrimSpace(k))
			v = strings.TrimSpace(v)
			if v == "" || strings.EqualFold(v, "DIRECT") {
				continue
			}
			switch k {
			case scheme:
				if exactMatch == "" {
					exactMatch = ensureProxyScheme(v, "http")
				}
			case "http":
				if httpMatch == "" {
					httpMatch = ensureProxyScheme(v, "http")
				}
			case "socks", "socks5", "socks4":
				if socksMatch == "" {
					socksMatch = ensureProxyScheme(v, "socks5")
				}
			}
			continue
		}

		if genericMatch == "" {
			genericMatch = ensureProxyScheme(tok, "http")
		}
	}

	if exactMatch != "" {
		return exactMatch
	}
	if httpMatch != "" {
		return httpMatch
	}
	if genericMatch != "" {
		return genericMatch
	}
	return socksMatch
}

func ensureProxyScheme(addr, defaultScheme string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	if strings.Contains(addr, "://") {
		return addr
	}
	return defaultScheme + "://" + addr
}

// shouldBypassProxy evaluates a WinHTTP bypass list (semicolon/comma/space separated)
// including "<local>" and wildcard patterns against target.
func shouldBypassProxy(target *url.URL, bypass string) bool {
	if target == nil {
		return false
	}
	bypass = strings.TrimSpace(bypass)
	if bypass == "" {
		return false
	}
	host := strings.ToLower(target.Hostname())
	hostPort := strings.ToLower(target.Host)

	entries := strings.FieldsFunc(bypass, func(r rune) bool {
		return r == ';' || r == ',' || r == ' ' || r == '\t'
	})
	for _, entry := range entries {
		p := strings.ToLower(strings.TrimSpace(entry))
		if p == "" {
			continue
		}
		if p == "<local>" {
			if !strings.Contains(host, ".") || host == "localhost" || host == "127.0.0.1" || host == "::1" {
				return true
			}
			continue
		}
		if proxyWildcardMatch(p, host) || proxyWildcardMatch(p, hostPort) {
			return true
		}
	}
	return false
}

func proxyWildcardMatch(pattern, value string) bool {
	if pattern == "*" {
		return true
	}
	if pattern == "" {
		return false
	}
	if !strings.Contains(pattern, "*") {
		return pattern == value
	}
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(value, parts[0]) {
		return false
	}
	rest := value[len(parts[0]):]
	for i := 1; i < len(parts)-1; i++ {
		idx := strings.Index(rest, parts[i])
		if idx < 0 {
			return false
		}
		rest = rest[idx+len(parts[i]):]
	}
	return strings.HasSuffix(rest, parts[len(parts)-1])
}
