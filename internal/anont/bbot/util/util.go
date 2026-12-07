// Package util holds host, URL, and string helpers shared by the native Go
// port of the BBOT engine.
package util

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	hostnameRe = regexp.MustCompile(`^(?i)[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?(?:\.[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?)*\.?$`)
	emailRe    = regexp.MustCompile(`(?i)^[a-z0-9._%+\-']+@[a-z0-9.\-]+\.[a-z]{2,63}$`)
	asnRe      = regexp.MustCompile(`(?i)^AS:?(\d+)$`)
)

// twoLevelSuffixes is a compact public-suffix heuristic. It covers the
// most common multi-label suffixes BBOT scans encounter.
var twoLevelSuffixes = map[string]bool{
	"co.uk": true, "org.uk": true, "ac.uk": true, "gov.uk": true,
	"com.au": true, "net.au": true, "org.au": true, "edu.au": true,
	"co.nz": true, "co.jp": true, "com.br": true, "com.cn": true,
	"com.tr": true, "co.in": true, "co.za": true, "com.mx": true,
	"com.sg": true, "com.hk": true, "com.tw": true, "com.ar": true,
}

// blacklistedExtensions mirrors BBOT's url_extension_blacklist.
var blacklistedExtensions = map[string]bool{
	"png": true, "jpg": true, "bmp": true, "ico": true, "jpeg": true,
	"gif": true, "svg": true, "webp": true, "css": true, "woff": true,
	"woff2": true, "ttf": true, "eot": true, "sass": true, "scss": true,
	"mp3": true, "m4a": true, "wav": true, "flac": true, "mp4": true,
	"mkv": true, "avi": true, "wmv": true, "mov": true, "flv": true,
	"webm": true,
}

// specialExtensions mirrors BBOT's url_extension_special (JS is skipped by
// normal web modules unless they opt in).
var specialExtensions = map[string]bool{"js": true}

// staticExtensions mirrors BBOT's url_extension_static.
var staticExtensions = map[string]bool{
	"pdf": true, "doc": true, "docx": true, "xls": true, "xlsx": true,
	"ppt": true, "pptx": true, "txt": true, "csv": true, "xml": true,
	"yaml": true, "yml": true, "ini": true, "log": true, "conf": true,
	"cfg": true, "env": true, "md": true, "rtf": true, "tiff": true,
	"zip": true, "tar": true, "gz": true, "bz2": true, "7z": true,
	"rar": true,
}

// IsIP reports whether s is an IP address.
func IsIP(s string) bool {
	return net.ParseIP(strings.Trim(strings.TrimSpace(s), "[]")) != nil
}

// IsCIDR reports whether s is a valid CIDR range.
func IsCIDR(s string) bool {
	_, _, err := net.ParseCIDR(strings.TrimSpace(s))
	return err == nil
}

// IsHostname reports whether s looks like a valid DNS name.
func IsHostname(s string) bool {
	s = strings.TrimSuffix(strings.TrimSpace(s), ".")
	if s == "" || len(s) > 253 || strings.Contains(s, "..") {
		return false
	}
	if !hostnameRe.MatchString(s) {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
	}
	return true
}

// NormalizeHost lowercases and validates a hostname or IP address.
func NormalizeHost(s string) (string, error) {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "[]")
	s = strings.TrimSuffix(s, ".")
	if s == "" {
		return "", fmt.Errorf("empty host")
	}
	if ip := net.ParseIP(s); ip != nil {
		return ip.String(), nil
	}
	s = strings.ToLower(s)
	if !IsHostname(s) {
		return "", fmt.Errorf("invalid hostname %q", s)
	}
	return s, nil
}

// IsEmail reports whether s is an email address.
func IsEmail(s string) bool { return emailRe.MatchString(strings.TrimSpace(s)) }

// IsASN reports whether s is an ASN expression (AS1234 / ASN:1234).
func IsASN(s string) bool { return asnRe.MatchString(strings.TrimSpace(s)) }

// SplitHostPort splits "host:port" while tolerating bracketed IPv6.
func SplitHostPort(s string) (string, int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", 0, fmt.Errorf("empty host:port")
	}
	host, portStr, err := net.SplitHostPort(s)
	if err == nil {
		port, cerr := strconv.Atoi(portStr)
		if cerr != nil || port < 1 || port > 65535 {
			return "", 0, fmt.Errorf("invalid port in %q", s)
		}
		host = strings.Trim(host, "[]")
		if host == "" {
			return "", 0, fmt.Errorf("empty host in %q", s)
		}
		return host, port, nil
	}
	// Bare host:port (single colon, non-bracketed).
	if strings.Count(s, ":") == 1 {
		parts := strings.SplitN(s, ":", 2)
		port, cerr := strconv.Atoi(parts[1])
		if cerr != nil || port < 1 || port > 65535 || parts[0] == "" {
			return "", 0, fmt.Errorf("invalid host:port %q", s)
		}
		return parts[0], port, nil
	}
	return "", 0, fmt.Errorf("not a host:port %q", s)
}

// MakeNetloc formats host:port with IPv6 bracket handling.
func MakeNetloc(host string, port int) string {
	host = strings.Trim(host, "[]")
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		return fmt.Sprintf("[%s]:%d", host, port)
	}
	return fmt.Sprintf("%s:%d", host, port)
}

// HostFromURL returns the hostname from a URL string, or "".
func HostFromURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// PortFromURL returns the explicit or scheme-default port of a URL.
func PortFromURL(raw string, fallback int) int {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			return n
		}
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "wss":
		return 443
	case "http", "ws":
		return 80
	}
	return fallback
}

// NormalizeURL validates and canonicalizes an HTTP(S) URL.
func NormalizeURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	host, err := NormalizeHost(u.Hostname())
	if err != nil {
		return nil, err
	}
	port := u.Port()
	if port == "80" && u.Scheme == "http" {
		port = ""
	}
	if port == "443" && u.Scheme == "https" {
		port = ""
	}
	if port != "" {
		u.Host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		u.Host = "[" + host + "]"
	} else {
		u.Host = host
	}
	u.Fragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u, nil
}

// ParentDomain returns the registrable domain of host (best effort without a
// full public-suffix list).
func ParentDomain(host string) string {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" || net.ParseIP(host) != nil {
		return host
	}
	labels := strings.Split(host, ".")
	if len(labels) <= 2 {
		return host
	}
	last2 := labels[len(labels)-2] + "." + labels[len(labels)-1]
	if twoLevelSuffixes[last2] {
		if len(labels) <= 3 {
			return host
		}
		return strings.Join(labels[len(labels)-3:], ".")
	}
	return strings.Join(labels[len(labels)-2:], ".")
}

// SubdomainDepth returns how many labels precede the registrable domain.
func SubdomainDepth(host string) int {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" || net.ParseIP(host) != nil {
		return 0
	}
	parent := ParentDomain(host)
	if parent == "" || parent == host {
		return 0
	}
	depth := strings.Count(host, ".") - strings.Count(parent, ".")
	if depth < 0 {
		return 0
	}
	return depth
}

// IsSubdomainOf reports whether host is domain or a subdomain of it.
func IsSubdomainOf(host, domain string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	if host == "" || domain == "" {
		return false
	}
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// URLParents returns the parent directory URLs of a URL, deepest first.
func URLParents(raw string) []string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		return nil
	}
	var out []string
	base := *u
	for i := len(parts) - 1; i >= 0; i-- {
		p := "/" + strings.Join(parts[:i], "/")
		if i > 0 {
			p = "/" + strings.Join(parts[:i], "/") + "/"
		}
		b := base
		b.Path = p
		b.RawQuery = ""
		b.Fragment = ""
		out = append(out, b.String())
	}
	return out
}

// URLDepth returns the number of path segments in a URL.
func URLDepth(raw string) int {
	u, err := url.Parse(raw)
	if err != nil {
		return 0
	}
	return len(strings.Split(strings.Trim(u.Path, "/"), "/"))
}

// Extension returns the lowercased file extension of a URL path.
func Extension(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	p := u.Path
	if p == "" {
		return ""
	}
	base := path.Base(p)
	if !strings.Contains(base, ".") {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(path.Ext(base), "."))
}

// IsBlacklistedExtension reports whether a URL points at an ignored asset.
func IsBlacklistedExtension(raw string) bool {
	ext := Extension(raw)
	if ext == "" {
		return false
	}
	return blacklistedExtensions[ext]
}

// IsSpecialExtension reports whether a URL is special (e.g. JavaScript).
func IsSpecialExtension(raw string) bool { return specialExtensions[Extension(raw)] }

// IsStaticExtension reports whether a URL is static content.
func IsStaticExtension(raw string) bool { return staticExtensions[Extension(raw)] }

// RandomString returns a random lowercase hex string of length n.
func RandomString(n int) string {
	if n <= 0 {
		n = 8
	}
	buf := make([]byte, (n+1)/2)
	if _, err := rand.Read(buf); err != nil {
		return strings.Repeat("0", n)
	}
	return hex.EncodeToString(buf)[:n]
}

// UniqueStrings deduplicates strings while preserving order.
func UniqueStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		key := strings.ToLower(s)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, s)
	}
	return out
}

// SortedKeys returns the sorted keys of a set.
func SortedKeys(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// EscapeRegex escapes a literal for use inside a regular expression.
func EscapeRegex(s string) string { return regexp.QuoteMeta(s) }

// ExtractHostnames returns hostname-looking tokens from free-form text.
func ExtractHostnames(text string) []string {
	re := regexp.MustCompile(`(?i)\b(?:[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?\.)+(?:[a-z]{2,24})\b`)
	matches := re.FindAllString(text, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		m = strings.TrimSuffix(strings.ToLower(m), ".")
		if IsHostname(m) {
			out = append(out, m)
		}
	}
	return UniqueStrings(out)
}
