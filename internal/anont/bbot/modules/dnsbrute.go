package modules

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	bbotconfig "axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// DNSBrute brute-forces subdomains from a wordlist.
type DNSBrute struct {
	module.Info
	mu        sync.Mutex
	loaded    bool
	words     []string
	bruted    map[string]bool
	wildcards map[string]bool
}

// NewDNSBrute creates the subdomain brute-force module.
func NewDNSBrute() *DNSBrute {
	return &DNSBrute{
		Info: module.Info{
			Name_:                  "dnsbrute",
			WatchedEvents:          []event.Type{event.DNSName},
			ProducedEvents:         []event.Type{event.DNSName},
			Flags_:                 []string{"subdomain-enum", "active", "loud"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 0,
			Priority_:              3,
		},
		bruted:    make(map[string]bool),
		wildcards: make(map[string]bool),
	}
}

// Handle brute-forces one host.
func (m *DNSBrute) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	cfg := m.RT.Config()
	if ev.Type != event.DNSName || ev.Host == "" || ev.HasTag("unresolved") {
		return nil, nil
	}
	host := strings.ToLower(ev.Host)
	if net.ParseIP(host) != nil {
		return nil, nil
	}
	if util.SubdomainDepth(host) > cfg.DNSBruteMaxDepth {
		return nil, nil
	}

	m.mu.Lock()
	if m.bruted[host] {
		m.mu.Unlock()
		return nil, nil
	}
	m.bruted[host] = true
	m.mu.Unlock()

	resolver := net.DefaultResolver
	if m.hasWildcard(ctx, resolver, host, cfg.DNSTimeout) {
		ev.AddTag("wildcard")
		return nil, nil
	}

	words := m.wordlist(cfg)
	if len(words) == 0 {
		return nil, nil
	}
	limit := cfg.DNSBruteMaxWords
	if limit > 0 && len(words) > limit {
		words = words[:limit]
	}
	concurrency := cfg.DNSBruteConcurrency
	if concurrency < 1 {
		concurrency = 25
	}
	if concurrency > len(words) {
		concurrency = len(words)
	}

	jobs := make(chan string)
	results := make(chan string, len(words))
	var wg sync.WaitGroup
	timeout := cfg.DNSTimeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for word := range jobs {
				candidate := word + "." + host
				lookupCtx, cancel := context.WithTimeout(ctx, timeout)
				ips, err := resolver.LookupHost(lookupCtx, candidate)
				cancel()
				if err == nil && len(ips) > 0 {
					select {
					case results <- candidate:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, word := range words {
			select {
			case jobs <- word:
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		wg.Wait()
		close(results)
	}()

	var out []*event.Event
	for candidate := range results {
		child, err := m.New(candidate, event.DNSName, ev)
		if err != nil {
			continue
		}
		child.AddTag("brute")
		out = append(out, child)
	}
	return out, nil
}

func (m *DNSBrute) hasWildcard(ctx context.Context, resolver *net.Resolver, host string, timeout time.Duration) bool {
	m.mu.Lock()
	if known, ok := m.wildcards[host]; ok {
		m.mu.Unlock()
		return known
	}
	m.mu.Unlock()

	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	probe := "bbot-wildcard-" + util.RandomString(10) + "." + host
	lookupCtx, cancel := context.WithTimeout(ctx, timeout)
	ips, err := resolver.LookupHost(lookupCtx, probe)
	cancel()
	wildcard := err == nil && len(ips) > 0

	m.mu.Lock()
	m.wildcards[host] = wildcard
	m.mu.Unlock()
	return wildcard
}

func (m *DNSBrute) wordlist(cfg bbotconfig.Config) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loaded {
		return m.words
	}
	m.loaded = true

	source := cfg.WordlistPath
	words := cfg.Wordlist
	if len(words) == 0 && source != "" {
		words = loadWordlist(source)
	}
	if len(words) == 0 {
		words = DefaultSubdomainWordlist()
	}
	out := make([]string, 0, len(words))
	seen := make(map[string]bool, len(words))
	for _, word := range words {
		word = strings.ToLower(strings.TrimSpace(word))
		word = strings.TrimSuffix(word, ".")
		if word == "" || strings.HasPrefix(word, "#") || strings.ContainsAny(word, " \t/\\") {
			continue
		}
		if !util.IsHostname(word) {
			continue
		}
		if seen[word] {
			continue
		}
		seen[word] = true
		out = append(out, word)
	}
	m.words = out
	return m.words
}

func loadWordlist(source string) []string {
	lower := strings.ToLower(source)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		client := &http.Client{Timeout: 20 * time.Second}
		resp, err := client.Get(source)
		if err != nil {
			return nil
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil
		}
		return readWordlist(resp.Body, 10000)
	}
	f, err := os.Open(source)
	if err != nil {
		return nil
	}
	defer f.Close()
	return readWordlist(f, 10000)
}

func readWordlist(r io.Reader, limit int) []string {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	var out []string
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
		if len(out) >= limit {
			break
		}
	}
	return out
}
