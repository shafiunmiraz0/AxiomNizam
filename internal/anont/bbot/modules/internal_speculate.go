package modules

import (
	"context"
	"net"
	"strings"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// Speculate derives implied events (parent domains, ports, IPs) from others.
type Speculate struct {
	module.Info
}

// NewSpeculate creates the speculation module.
func NewSpeculate() *Speculate {
	return &Speculate{Info: module.Info{
		Name_:                  "speculate",
		WatchedEvents:          []event.Type{event.DNSName, event.DNSNameUnresolved, event.IPAddress, event.IPRange, event.URL, event.URLUnverified, event.HTTPResponse, event.StorageBucket, event.Username},
		ProducedEvents:         []event.Type{event.DNSName, event.OpenTCPPort, event.IPAddress, event.URLUnverified, event.EmailAddress},
		Flags_:                 []string{"safe", "passive"},
		ScopeDistanceModifier_: -1,
		Priority_:              4,
	}}
}

// Handle emits speculated children.
func (m *Speculate) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	cfg := m.RT.Config()
	var out []*event.Event
	emit := func(data string, typ event.Type, tags ...string) {
		child, err := m.New(data, typ, ev)
		if err != nil {
			return
		}
		child.AddTags(tags...)
		out = append(out, child)
	}

	essential := cfg.EssentialOnly

	switch ev.Type {
	case event.DNSName, event.DNSNameUnresolved:
		host := strings.ToLower(ev.Host)
		if host == "" || ev.HasTag("unresolved") {
			return nil, nil
		}
		// Non-essential: parent domain (www.example.com -> example.com).
		if !essential {
			if parent := util.ParentDomain(host); parent != "" && parent != host {
				emit(parent, event.DNSName, "parent")
			}
		}
		// Essential: standard ports so web modules can probe resolved hosts.
		usable := ev.Type == event.DNSName && (cfg.DNSDisabled || len(ev.ResolvedHosts) > 0)
		if usable {
			for _, port := range cfg.SpeculatePorts {
				emit(util.MakeNetloc(host, port), event.OpenTCPPort, "speculated")
			}
		}

	case event.IPAddress:
		// Essential: IP -> standard open ports.
		for _, port := range cfg.SpeculatePorts {
			emit(util.MakeNetloc(ev.Host, port), event.OpenTCPPort, "speculated")
		}

	case event.IPRange:
		if ev.ScopeDistance <= cfg.SearchDistance {
			for _, ip := range expandRange(ev.Data, cfg.SpeculateIPRangeMax) {
				emit(ip, event.IPAddress)
			}
		}

	case event.URL, event.URLUnverified, event.HTTPResponse, event.StorageBucket:
		if !essential {
			// Speculate parent directories from URL-like events.
			if raw := ev.URL(); raw != "" {
				for _, parent := range util.URLParents(raw) {
					emit(parent, event.URLUnverified, "parent")
				}
			}
		}
		// URL -> OPEN_TCP_PORT so port consumers see explicitly-addressed
		// services even when the port is not a standard web port.
		if ev.Host != "" && ev.Port > 0 {
			emit(util.MakeNetloc(ev.Host, ev.Port), event.OpenTCPPort, "speculated")
		}

	case event.Username:
		value := ev.Data
		if strings.Contains(value, ":") {
			value = strings.SplitN(value, ":", 2)[1]
		}
		if util.IsEmail(value) {
			emit(strings.ToLower(value), event.EmailAddress, "affiliate")
		}
	}

	return out, nil
}

func expandRange(cidr string, max int) []string {
	if max < 1 {
		max = 1
	}
	_, network, err := net.ParseCIDR(cidr)
	if err != nil {
		return nil
	}
	ones, bits := network.Mask.Size()
	if bits-ones > 20 {
		return nil
	}
	count := 1 << (bits - ones)
	if count > max {
		count = max
	}
	out := make([]string, 0, count)
	ip := network.IP.Mask(network.Mask)
	for i := 0; i < count; i++ {
		if !network.Contains(ip) {
			break
		}
		out = append(out, ip.String())
		ip = nextIP(ip)
	}
	return out
}

func nextIP(ip net.IP) net.IP {
	out := make(net.IP, len(ip))
	copy(out, ip)
	for i := len(out) - 1; i >= 0; i-- {
		out[i]++
		if out[i] != 0 {
			break
		}
	}
	return out
}
