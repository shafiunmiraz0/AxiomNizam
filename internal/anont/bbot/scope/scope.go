// Package scope is the native Go port of BBOT's target, seed, and blacklist
// scope handling. It supports domains, subdomains, IPs, CIDR ranges, URLs,
// emails, host:port strings, wildcards, and blacklist regexes.
package scope

import (
	"fmt"
	"net"
	"regexp"
	"sort"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// Scope is an immutable target + blacklist pair.
type Scope struct {
	strict bool

	domains map[string]struct{}
	ips     map[string]struct{}
	nets    []*net.IPNet

	blacklistDomains map[string]struct{}
	blacklistIPs     map[string]struct{}
	blacklistNets    []*net.IPNet
	blacklistRegex   []*regexp.Regexp

	targetInputs    []string
	blacklistInputs []string
}

// New builds a scope from target and blacklist strings.
func New(targets, blacklist []string, strict bool) (*Scope, error) {
	s := &Scope{
		strict:           strict,
		domains:          make(map[string]struct{}),
		ips:              make(map[string]struct{}),
		blacklistDomains: make(map[string]struct{}),
		blacklistIPs:     make(map[string]struct{}),
	}
	for _, target := range targets {
		target = cleanInput(target)
		if target == "" {
			continue
		}
		s.targetInputs = append(s.targetInputs, target)
		if err := s.addTarget(target); err != nil {
			return nil, err
		}
	}
	for _, item := range blacklist {
		item = cleanInput(item)
		if item == "" {
			continue
		}
		s.blacklistInputs = append(s.blacklistInputs, item)
		if err := s.addBlacklist(item); err != nil {
			return nil, err
		}
	}
	if len(s.targetInputs) == 0 {
		return nil, fmt.Errorf("scope: at least one target is required")
	}
	return s, nil
}

func cleanInput(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "#") {
		return ""
	}
	return s
}

func (s *Scope) addTarget(raw string) error {
	if strings.HasPrefix(strings.ToUpper(raw), "RE:") || strings.HasPrefix(strings.ToUpper(raw), "REGEX:") {
		// A regex is a blacklist concept; accepting it as a target is a
		// no-op rather than a hard failure.
		return nil
	}
	host, network, ip := parseTarget(raw)
	switch {
	case network != nil:
		s.nets = append(s.nets, network)
	case ip != "":
		s.ips[ip] = struct{}{}
	case host != "":
		s.domains[strings.ToLower(host)] = struct{}{}
	default:
		return fmt.Errorf("scope: unsupported target %q", raw)
	}
	return nil
}

func (s *Scope) addBlacklist(raw string) error {
	upper := strings.ToUpper(raw)
	if strings.HasPrefix(upper, "RE:") || strings.HasPrefix(upper, "REGEX:") {
		pattern := raw[strings.IndexByte(raw, ':')+1:]
		re, err := regexp.Compile(pattern)
		if err != nil {
			return fmt.Errorf("scope: invalid blacklist regex %q: %w", pattern, err)
		}
		s.blacklistRegex = append(s.blacklistRegex, re)
		return nil
	}
	host, network, ip := parseTarget(raw)
	switch {
	case network != nil:
		s.blacklistNets = append(s.blacklistNets, network)
	case ip != "":
		s.blacklistIPs[ip] = struct{}{}
	case host != "":
		s.blacklistDomains[strings.ToLower(host)] = struct{}{}
	default:
		return fmt.Errorf("scope: unsupported blacklist entry %q", raw)
	}
	return nil
}

func parseTarget(raw string) (host string, network *net.IPNet, ip string) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "*.")

	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		raw = util.HostFromURL(raw)
	}
	if strings.Contains(raw, "@") && util.IsEmail(raw) {
		raw = strings.SplitN(raw, "@", 2)[1]
	}
	if h, _, err := util.SplitHostPort(raw); err == nil {
		raw = h
	}
	raw = strings.TrimSuffix(strings.Trim(raw, "[]"), ".")

	if parsed := net.ParseIP(raw); parsed != nil {
		return "", nil, parsed.String()
	}
	if _, parsedNet, err := net.ParseCIDR(raw); err == nil {
		return "", parsedNet, ""
	}
	if normalized, err := util.NormalizeHost(raw); err == nil {
		return normalized, nil, ""
	}
	return "", nil, ""
}

// InScope reports whether host is in target scope and not blacklisted.
func (s *Scope) InScope(host string) bool {
	return s.InTarget(host) && !s.Blacklisted(host)
}

// InTarget reports whether host is in the target scope.
func (s *Scope) InTarget(host string) bool {
	host = normalize(host)
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		if _, ok := s.ips[ip.String()]; ok {
			return true
		}
		for _, network := range s.nets {
			if network.Contains(ip) {
				return true
			}
		}
	}
	if _, network, err := net.ParseCIDR(host); err == nil {
		for _, targetNet := range s.nets {
			if targetNet.Contains(network.IP) {
				return true
			}
		}
	}
	if _, ok := s.domains[host]; ok {
		return true
	}
	if !s.strict && net.ParseIP(host) == nil {
		for domain := range s.domains {
			if strings.HasSuffix(host, "."+domain) {
				return true
			}
		}
	}
	return false
}

// Blacklisted reports whether host matches the blacklist.
func (s *Scope) Blacklisted(host string) bool {
	host = normalize(host)
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		if _, ok := s.blacklistIPs[ip.String()]; ok {
			return true
		}
		for _, network := range s.blacklistNets {
			if network.Contains(ip) {
				return true
			}
		}
	}
	if _, ok := s.blacklistDomains[host]; ok {
		return true
	}
	for domain := range s.blacklistDomains {
		if strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	for _, re := range s.blacklistRegex {
		if re.MatchString(host) {
			return true
		}
	}
	return false
}

// Domains returns the target DNS domains.
func (s *Scope) Domains() []string {
	out := make([]string, 0, len(s.domains))
	for d := range s.domains {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// Inputs returns the original target inputs.
func (s *Scope) Inputs() []string { return append([]string(nil), s.targetInputs...) }

// Strict reports whether exact-only matching is enabled.
func (s *Scope) Strict() bool { return s.strict }

// Contains is an alias for InScope.
func (s *Scope) Contains(host string) bool { return s.InScope(host) }

func normalize(host string) string {
	host = strings.TrimSpace(host)
	host = strings.Trim(host, "[]")
	host = strings.TrimSuffix(host, ".")
	host = strings.ToLower(host)
	return host
}
