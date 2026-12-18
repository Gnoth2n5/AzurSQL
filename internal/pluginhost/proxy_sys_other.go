//go:build !windows

package pluginhost

import (
	"net/http"
	"net/url"
)

func systemProxyFunc(req *http.Request) (*url.URL, error) {
	return http.ProxyFromEnvironment(req)
}
