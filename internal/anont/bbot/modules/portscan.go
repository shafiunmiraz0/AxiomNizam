package modules

import (
	"context"
	"net"
	"strings"
	"sync"
	"time"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// Portscan performs a native Go TCP connect scan (replacing the Python
// module's masscan dependency for the common case).
type Portscan struct {
	module.Info
	mu      sync.Mutex
	scanned map[string]bool
}

// NewPortscan creates the port scanner.
func NewPortscan() *Portscan {
	return &Portscan{
		Info: module.Info{
			Name_:                  "portscan",
			WatchedEvents:          []event.Type{event.IPAddress, event.IPRange, event.DNSName},
			ProducedEvents:         []event.Type{event.OpenTCPPort},
			Flags_:                 []string{"loud", "active", "portscan"},
			InScopeOnly_:           true,
			ScopeDistanceModifier_: 0,
			Priority_:              3,
		},
		scanned: make(map[string]bool),
	}
}

// Handle scans the event's hosts.
func (m *Portscan) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	cfg := m.RT.Config()
	ips := m.targetIPs(ctx, ev, cfg.PortscanMaxHosts)
	if len(ips) == 0 {
		return nil, nil
	}
	ports := cfg.PortscanPorts
	if len(ports) == 0 {
		return nil, nil
	}

	type job struct {
		ip   string
		port int
	}
	jobs := make(chan job)
	open := make(chan job, 1024)
	concurrency := cfg.PortscanConcurrency
	if concurrency < 1 {
		concurrency = 50
	}
	if concurrency > 500 {
		concurrency = 500
	}
	timeout := cfg.PortscanTimeout
	if timeout <= 0 {
		timeout = time.Second
	}
	dialer := &net.Dialer{Timeout: timeout}

	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				conn, err := dialer.DialContext(ctx, "tcp", util.MakeNetloc(j.ip, j.port))
				if err != nil {
					continue
				}
				_ = conn.Close()
				select {
				case open <- j:
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, ip := range ips {
			m.mu.Lock()
			if m.scanned[ip] {
				m.mu.Unlock()
				continue
			}
			m.scanned[ip] = true
			m.mu.Unlock()
			for _, port := range ports {
				select {
				case jobs <- job{ip: ip, port: port}:
				case <-ctx.Done():
					return
				}
			}
		}
	}()

	go func() {
		wg.Wait()
		close(open)
	}()

	var out []*event.Event
	for j := range open {
		host := j.ip
		if ev.Type == event.DNSName && ev.Host != "" && net.ParseIP(ev.Host) == nil {
			host = ev.Host
		}
		child, err := m.New(util.MakeNetloc(host, j.port), event.OpenTCPPort, ev)
		if err != nil {
			continue
		}
		child.AddTag("portscan")
		if ev.Type == event.DNSName {
			child.ResolvedHosts = []string{j.ip}
		}
		out = append(out, child)
	}
	return out, nil
}

func (m *Portscan) targetIPs(ctx context.Context, ev *event.Event, max int) []string {
	switch ev.Type {
	case event.IPAddress:
		if ip := net.ParseIP(ev.Host); ip != nil {
			return []string{ip.String()}
		}
	case event.IPRange:
		return expandRange(ev.Data, max)
	case event.DNSName:
		if net.ParseIP(ev.Host) != nil {
			return []string{ev.Host}
		}
		var out []string
		for _, h := range ev.ResolvedHosts {
			if ip := net.ParseIP(h); ip != nil {
				out = append(out, ip.String())
			}
		}
		if len(out) > 0 {
			return out
		}
		lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		ips, err := net.DefaultResolver.LookupHost(lookupCtx, strings.TrimSpace(ev.Host))
		if err != nil {
			return nil
		}
		for _, h := range ips {
			if ip := net.ParseIP(h); ip != nil {
				out = append(out, ip.String())
			}
		}
		return out
	}
	return nil
}
