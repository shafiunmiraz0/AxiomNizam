// Package module defines the native Go module interface and shared module
// metadata. It is the Go equivalent of bbot/modules/base.py.
package module

import (
	"context"
	"fmt"

	bbotconfig "axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
)

// Runtime is the slice of the scan object exposed to modules.
type Runtime interface {
	Context() context.Context
	Config() bbotconfig.Config
	New(data string, typ event.Type, parent *event.Event) (*event.Event, error)
	NewJSON(typ event.Type, data map[string]any, parent *event.Event) (*event.Event, error)
	InScope(host string) bool
	InTarget(host string) bool
	Blacklisted(host string) bool
	ScopeDomains() []string
	Logf(format string, args ...any)
}

// Module is the interface every native module implements.
type Module interface {
	Name() string
	Watched() []event.Type
	Watches(event.Type) bool
	Produced() []event.Type
	Flags() []string
	InScopeOnly() bool
	ScopeDistanceModifier() int
	Priority() int
	Init(rt Runtime)
	Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error)
}

// Info carries the standard module metadata and is embedded by modules.
type Info struct {
	Name_                  string
	WatchedEvents          []event.Type
	ProducedEvents         []event.Type
	Flags_                 []string
	InScopeOnly_           bool
	ScopeDistanceModifier_ int
	Priority_              int
	RT                     Runtime
}

// Name implements Module.
func (i *Info) Name() string { return i.Name_ }

// Watched implements Module.
func (i *Info) Watched() []event.Type { return i.WatchedEvents }

// Produced implements Module.
func (i *Info) Produced() []event.Type { return i.ProducedEvents }

// Flags implements Module.
func (i *Info) Flags() []string { return i.Flags_ }

// InScopeOnly implements Module.
func (i *Info) InScopeOnly() bool { return i.InScopeOnly_ }

// ScopeDistanceModifier implements Module. -1 means "accept everything".
func (i *Info) ScopeDistanceModifier() int { return i.ScopeDistanceModifier_ }

// Priority implements Module.
func (i *Info) Priority() int {
	if i.Priority_ == 0 {
		return 3
	}
	return i.Priority_
}

// Init implements Module.
func (i *Info) Init(rt Runtime) { i.RT = rt }

// New builds a derived event via the runtime.
func (i *Info) New(data string, typ event.Type, parent *event.Event) (*event.Event, error) {
	if i.RT == nil {
		return nil, fmt.Errorf("module %s: runtime is not initialized", i.Name_)
	}
	return i.RT.New(data, typ, parent)
}

// NewJSON builds a derived JSON event via the runtime.
func (i *Info) NewJSON(typ event.Type, data map[string]any, parent *event.Event) (*event.Event, error) {
	if i.RT == nil {
		return nil, fmt.Errorf("module %s: runtime is not initialized", i.Name_)
	}
	return i.RT.NewJSON(typ, data, parent)
}

// Watches reports whether the module watches an event type. A wildcard is
// represented by an entry equal to "*".
func (i *Info) Watches(t event.Type) bool {
	for _, watched := range i.WatchedEvents {
		if watched == "*" || watched == t {
			return true
		}
	}
	return false
}

// HasFlag reports whether the module advertises a flag.
func (i *Info) HasFlag(flag string) bool {
	for _, f := range i.Flags_ {
		if f == flag {
			return true
		}
	}
	return false
}
