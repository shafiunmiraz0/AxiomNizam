// Package engine is the native Go scan orchestrator. It is the functional
// equivalent of bbot's scanner/manager + dispatcher: it seeds events, routes
// them to interested modules, applies scope and deduplication, and streams
// every accepted event to the output sink.
package engine

import (
	"context"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	bbotconfig "axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/modules"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/preset"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/scope"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

// Spec is the scan selection passed to the engine.
type Spec struct {
	Targets  []string
	Presets  []string
	Modules  []string
	Flags    []string
	FastMode bool

	// Logger receives human-readable engine/module log lines. It is optional.
	Logger func(line string)
}

// Sink receives every accepted event. It is called concurrently and must be
// safe for concurrent use.
type Sink func(*event.Event) error

// Stats summarizes a scan.
type Stats struct {
	Events   int            `json:"events"`
	ByType   map[string]int `json:"by_type"`
	ByModule map[string]int `json:"by_module"`
	Started  time.Time      `json:"started"`
	Finished time.Time      `json:"finished"`
}

// Engine is one running scan.
type Engine struct {
	cfg    bbotconfig.Config
	spec   Spec
	sc     *scope.Scope
	mods   []module.Module
	sink   Sink
	ctx    context.Context
	cancel context.CancelFunc
	rt     *runtime

	mu       sync.Mutex
	cond     *sync.Cond
	queue    []*event.Event
	inflight int
	seen     map[string]struct{}
	emitted  int
	stats    Stats
	err      error
}

// Run executes a scan to completion or cancellation.
func Run(ctx context.Context, cfg bbotconfig.Config, spec Spec, sink Sink) (*Stats, error) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Presets can change engine behavior beyond module selection (strict
	// scope, minimal DNS, spider depth, Wayback URL output).
	presetResolution := preset.Resolve(spec.Presets)
	if presetResolution.Strict {
		cfg.StrictScope = true
	}
	if presetResolution.MinimalDNS {
		cfg.DNSMinimal = true
	}
	if presetResolution.Fast {
		cfg.FastMode = true
	}
	if presetResolution.SpiderDistance > cfg.SpiderDistance {
		cfg.SpiderDistance = presetResolution.SpiderDistance
	}
	if presetResolution.SpiderDepth > cfg.SpiderDepth {
		cfg.SpiderDepth = presetResolution.SpiderDepth
	}
	if presetResolution.SpiderLinksPerPage > cfg.SpiderLinksPerPage {
		cfg.SpiderLinksPerPage = presetResolution.SpiderLinksPerPage
	}
	if presetResolution.WaybackURLs {
		cfg.WaybackURLs = true
	}

	if spec.FastMode {
		cfg.FastMode = true
	}
	if cfg.FastMode {
		cfg.StrictScope = true
		cfg.DNSMinimal = true
		cfg.EssentialOnly = true
		cfg.SpiderDistance = 0
	}
	if cfg.MaxWorkers < 1 {
		cfg.MaxWorkers = 1
	}
	if cfg.MaxEvents < 1 {
		cfg.MaxEvents = 100000
	}
	if cfg.ModuleTimeout <= 0 {
		cfg.ModuleTimeout = 5 * time.Minute
	}
	if cfg.SearchDistance < 0 {
		cfg.SearchDistance = 0
	}
	if cfg.WordlistPath == "" && len(cfg.Wordlist) == 0 {
		cfg.Wordlist = modules.DefaultSubdomainWordlist()
	}

	sc, err := scope.New(spec.Targets, cfg.Blacklist, cfg.StrictScope)
	if err != nil {
		return nil, err
	}

	selected := modules.Select(spec.Presets, spec.Modules, spec.Flags, cfg)
	if len(selected) == 0 {
		return nil, fmt.Errorf("bbot: no modules selected")
	}
	sort.SliceStable(selected, func(i, j int) bool {
		return selected[i].Priority() < selected[j].Priority()
	})

	e := &Engine{
		cfg:    cfg,
		spec:   spec,
		sc:     sc,
		mods:   selected,
		sink:   sink,
		ctx:    runCtx,
		cancel: cancel,
		seen:   make(map[string]struct{}),
		stats: Stats{
			ByType:   make(map[string]int),
			ByModule: make(map[string]int),
			Started:  time.Now().UTC(),
		},
	}
	e.cond = sync.NewCond(&e.mu)
	e.rt = &runtime{engine: e}

	for _, m := range e.mods {
		m.Init(e.rt)
	}

	// Cancel-blocked cond.Wait calls must wake up.
	go func() {
		<-runCtx.Done()
		e.mu.Lock()
		e.cond.Broadcast()
		e.mu.Unlock()
	}()

	seeds := make([]*event.Event, 0, len(spec.Targets))
	for _, target := range spec.Targets {
		seed, err := event.ParseSeed(target)
		if err != nil {
			e.rt.Logf("skipping invalid target %q: %v", target, err)
			continue
		}
		seed.AddTag("seed")
		if e.accept(seed, nil, "SEED") {
			seeds = append(seeds, seed)
		}
	}
	if len(seeds) == 0 {
		return nil, fmt.Errorf("bbot: no valid targets")
	}

	var wg sync.WaitGroup
	for i := 0; i < cfg.MaxWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.worker()
		}()
	}
	wg.Wait()

	e.mu.Lock()
	defer e.mu.Unlock()
	e.stats.Finished = time.Now().UTC()
	stats := e.stats
	stats.Events = e.emitted
	if e.err != nil {
		return &stats, e.err
	}
	if err := runCtx.Err(); err != nil && err != context.Canceled {
		return &stats, err
	}
	return &stats, nil
}

func (e *Engine) worker() {
	for {
		e.mu.Lock()
		for len(e.queue) == 0 && e.inflight > 0 && e.ctx.Err() == nil {
			e.cond.Wait()
		}
		if e.ctx.Err() != nil {
			e.mu.Unlock()
			return
		}
		if len(e.queue) == 0 {
			e.mu.Unlock()
			return
		}
		ev := e.queue[0]
		e.queue = e.queue[1:]
		e.mu.Unlock()

		e.handle(ev)

		e.mu.Lock()
		e.inflight--
		if e.inflight == 0 {
			e.cond.Broadcast()
		}
		e.mu.Unlock()
	}
}

func (e *Engine) handle(ev *event.Event) {
	for _, m := range e.mods {
		if e.ctx.Err() != nil {
			return
		}
		if !e.matches(m, ev) {
			continue
		}
		out, err := safeHandle(e.ctx, e.cfg.ModuleTimeout, m, ev)
		if err != nil {
			e.rt.Logf("module %s failed on %s: %v", m.Name(), ev.Pretty(), err)
			continue
		}
		// DNS resolution can prove that a host is in the target scope even
		// when the hostname itself doesn't match a target suffix (for
		// example, a DNS name that resolves to a target IP/CIDR).
		if !ev.InScope && len(ev.ResolvedHosts) > 0 {
			for _, ip := range ev.ResolvedHosts {
				if e.sc.InTarget(ip) {
					ev.InScope = true
					ev.ScopeDistance = 0
					ev.AddTag("in-scope")
					break
				}
			}
		}
		for _, child := range out {
			if child == nil {
				continue
			}
			e.accept(child, ev, m.Name())
		}
	}
}

func safeHandle(ctx context.Context, timeout time.Duration, m module.Module, ev *event.Event) (out []*event.Event, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	hctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return m.Handle(hctx, ev)
}

func (e *Engine) matches(m module.Module, ev *event.Event) bool {
	if ev.Module == m.Name() {
		return false
	}
	if m.InScopeOnly() && !ev.InScope {
		return false
	}
	if modifier := m.ScopeDistanceModifier(); modifier >= 0 {
		if ev.ScopeDistance > e.cfg.SearchDistance+modifier {
			return false
		}
	}
	return m.Watches(ev.Type)
}

func (e *Engine) accept(ev *event.Event, parent *event.Event, moduleName string) bool {
	if ev == nil {
		return false
	}
	if e.ctx.Err() != nil {
		return false
	}
	ev.Module = moduleName
	if parent != nil {
		ev.Parent = parent
		ev.ParentID = parent.UUID
	}
	if ev.UUID == "" {
		ev.UUID = util.RandomString(16)
	}
	if ev.Timestamp == 0 {
		ev.Timestamp = float64(time.Now().UnixNano()) / 1e9
	}

	if ev.Host != "" {
		if e.sc.Blacklisted(ev.Host) {
			return false
		}
		if e.sc.InScope(ev.Host) {
			ev.InScope = true
			ev.ScopeDistance = 0
			ev.AddTag("in-scope")
		} else {
			if parent != nil && ev.ScopeDistance <= parent.ScopeDistance {
				ev.ScopeDistance = parent.ScopeDistance + 1
			}
			if ev.ScopeDistance <= 0 {
				ev.ScopeDistance = 1
			}
			if e.sc.InTarget(ev.Host) {
				ev.AddTag("affiliate")
			}
		}
	} else {
		ev.InScope = true
	}

	key := ev.Identity()

	e.mu.Lock()
	if e.err != nil {
		e.mu.Unlock()
		return false
	}
	if e.emitted >= e.cfg.MaxEvents {
		e.mu.Unlock()
		return false
	}
	if _, ok := e.seen[key]; ok {
		e.mu.Unlock()
		return false
	}
	e.seen[key] = struct{}{}
	e.emitted++
	e.inflight++
	e.queue = append(e.queue, ev)
	e.stats.ByType[string(ev.Type)]++
	e.stats.ByModule[moduleName]++
	e.cond.Signal()
	e.mu.Unlock()

	if e.sink != nil {
		if err := e.sink(ev); err != nil {
			e.mu.Lock()
			if e.err == nil {
				e.err = err
				e.cancel()
			}
			e.cond.Broadcast()
			e.mu.Unlock()
			return false
		}
	}
	return true
}

type runtime struct {
	engine *Engine
}

func (r *runtime) Context() context.Context { return r.engine.ctx }

func (r *runtime) Config() bbotconfig.Config { return r.engine.cfg }

func (r *runtime) New(data string, typ event.Type, parent *event.Event) (*event.Event, error) {
	ev, err := event.New(data, typ)
	if err != nil {
		return nil, err
	}
	if parent != nil {
		ev.Parent = parent
		ev.ParentID = parent.UUID
	}
	return ev, nil
}

func (r *runtime) NewJSON(typ event.Type, data map[string]any, parent *event.Event) (*event.Event, error) {
	ev, err := event.NewJSON(typ, data)
	if err != nil {
		return nil, err
	}
	if parent != nil {
		ev.Parent = parent
		ev.ParentID = parent.UUID
	}
	return ev, nil
}

func (r *runtime) InScope(host string) bool { return r.engine.sc.InScope(host) }

func (r *runtime) InTarget(host string) bool { return r.engine.sc.InTarget(host) }

func (r *runtime) Blacklisted(host string) bool { return r.engine.sc.Blacklisted(host) }

func (r *runtime) ScopeDomains() []string { return r.engine.sc.Domains() }

func (r *runtime) Logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if r.engine.spec.Logger != nil {
		r.engine.spec.Logger(msg)
		return
	}
	log.Printf("bbot scan=%s: %s", r.engine.cfg.ScanID, msg)
}
