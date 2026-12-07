package modules

import (
	"context"
	"net"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

// IPNeighbor emits the IP addresses surrounding each discovered address inside
// its enclosing subnet. Port of bbot/modules/ipneighbor.py.
type IPNeighbor struct {
	module.Info
	mu        sync.Mutex
	processed map[string]struct{}
}

// NewIPNeighbor creates the ipneighbor module.
func NewIPNeighbor() *IPNeighbor {
	return &IPNeighbor{
		Info: module.Info{
			Name_:                  "ipneighbor",
			WatchedEvents:          []event.Type{event.IPAddress},
			ProducedEvents:         []event.Type{event.IPAddress},
			Flags_:                 []string{"passive", "subdomain-enum", "loud"},
			InScopeOnly_:           false,
			ScopeDistanceModifier_: 1,
			Priority_:              4,
		},
		processed: make(map[string]struct{}),
	}
}

// Handle expands the event IP into its surrounding subnet.
func (m *IPNeighbor) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type != event.IPAddress || ev.Module == "speculate" || ev.Module == "ipneighbor" {
		return nil, nil
	}
	ip := net.ParseIP(ev.Host)
	if ip == nil {
		return nil, nil
	}
	bits := m.RT.Config().IPNeighborBits
	if bits < 1 {
		bits = 4
	}
	maxBits := 128
	if ip.To4() != nil {
		maxBits = 32
	}
	prefix := maxBits - bits
	if prefix < 0 {
		prefix = 0
	}
	network := &net.IPNet{}
	if v4 := ip.To4(); v4 != nil {
		network = &net.IPNet{IP: v4.Mask(net.CIDRMask(prefix, 32)), Mask: net.CIDRMask(prefix, 32)}
	} else {
		network = &net.IPNet{IP: ip.Mask(net.CIDRMask(prefix, 128)), Mask: net.CIDRMask(prefix, 128)}
	}

	m.mu.Lock()
	if _, ok := m.processed[network.String()]; ok {
		m.mu.Unlock()
		return nil, nil
	}
	m.processed[network.String()] = struct{}{}
	m.mu.Unlock()

	var out []*event.Event
	first := network.IP
	for current := first; network.Contains(current); current = nextIPAddr(current) {
		if current.Equal(ip) {
			continue
		}
		child, err := m.New(current.String(), event.IPAddress, ev)
		if err != nil {
			continue
		}
		child.AddTag("ipneighbor")
		out = append(out, child)
		if len(out) >= 1<<bits {
			break
		}
	}
	return out, nil
}

func nextIPAddr(ip net.IP) net.IP {
	next := make(net.IP, len(ip))
	copy(next, ip)
	for i := len(next) - 1; i >= 0; i-- {
		next[i]++
		if next[i] != 0 {
			break
		}
	}
	return next
}
