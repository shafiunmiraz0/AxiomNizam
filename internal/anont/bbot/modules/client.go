package modules

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/url"
	"time"

	bbotconfig "axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/config"
)

// buildScanClient constructs the shared HTTP client used by the web-facing
// modules. Connection reuse matters here because scans routinely make
// thousands of requests against a small number of hosts.
func buildScanClient(cfg bbotconfig.Config) *http.Client {
	timeout := cfg.HTTPTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: cfg.HTTPInsecure}, //nolint:gosec // target scanning intentionally accepts self-signed certs
		MaxIdleConns:          200,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   timeout,
		ExpectContinueTimeout: time.Second,
	}
	if cfg.HTTPProxy != "" {
		if proxyURL, err := url.Parse(cfg.HTTPProxy); err == nil {
			transport.Proxy = http.ProxyURL(proxyURL)
		}
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
