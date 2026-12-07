// Package preset is the native Go port of BBOT's preset system. Presets are
// declarative bundles of flags, modules, and engine options.
package preset

// Preset is one named scan configuration.
type Preset struct {
	Name        string
	Description string
	Flags       []string
	Modules     []string
	Includes    []string
	Excludes    []string
	Strict      bool
	MinimalDNS  bool
	Fast        bool

	SpiderDistance     int
	SpiderDepth        int
	SpiderLinksPerPage int
	WaybackURLs        bool
}

// Registry contains the presets ported from bbot/presets/*.yml.
var Registry = map[string]Preset{
	"subdomain-enum": {
		Name:        "subdomain-enum",
		Description: "Enumerate subdomains via APIs and brute-force",
		Flags:       []string{"subdomain-enum"},
	},
	"web": {
		Name:        "web",
		Description: "Quick, non-intrusive web scan",
		Flags:       []string{"web"},
	},
	"spider": {
		Name:               "spider",
		Description:        "Recursive web spider",
		Modules:            []string{"http"},
		Flags:              []string{"web", "spider"},
		SpiderDistance:     2,
		SpiderDepth:        4,
		SpiderLinksPerPage: 25,
	},
	"spider-heavy": {
		Name:               "spider-heavy",
		Description:        "Recursive web spider with more aggressive settings",
		Includes:           []string{"spider"},
		SpiderDistance:     4,
		SpiderDepth:        6,
		SpiderLinksPerPage: 50,
	},
	"web-heavy": {
		Name:        "web-heavy",
		Description: "Heavy web scan and spider",
		Includes:    []string{"web", "spider"},
	},
	"web-screenshots": {
		Name:        "web-screenshots",
		Description: "Web scan with screenshotting (screenshots currently use the HTTP module)",
		Includes:    []string{"web"},
	},
	"email-enum": {
		Name:        "email-enum",
		Description: "Enumerate email addresses from APIs and scraping",
		Flags:       []string{"email-enum"},
	},
	"cloud-enum": {
		Name:        "cloud-enum",
		Description: "Enumerate cloud resources such as storage buckets",
		Includes:    []string{"subdomain-enum"},
		Flags:       []string{"cloud-enum"},
	},
	"code-enum": {
		Name:        "code-enum",
		Description: "Enumerate Git repositories, Docker images, etc.",
		Flags:       []string{"code-enum"},
	},
	"tech-detect": {
		Name:        "tech-detect",
		Description: "Fingerprint web technologies",
		Modules:     []string{"techdetect"},
		Flags:       []string{"tech-detect"},
	},
	"fast": {
		Name:        "fast",
		Description: "Scan only the provided targets as fast as possible",
		Excludes:    []string{"excavate", "dnsbrute", "dnscommonsrv", "crt", "wayback", "portscan"},
		Strict:      true,
		MinimalDNS:  true,
		Fast:        true,
	},
	"wayback": {
		Name:        "wayback",
		Description: "Discover URLs and archived files via the Wayback Machine",
		Includes:    []string{"subdomain-enum"},
		Modules:     []string{"wayback"},
		WaybackURLs: true,
	},
	"baddns": {
		Name:        "baddns",
		Description: "Check for subdomain takeovers and other DNS issues",
		Modules:     []string{"baddns"},
	},
	"baddns-heavy": {
		Name:        "baddns-heavy",
		Description: "Run all baddns checks",
		Modules:     []string{"baddns"},
	},
	"kitchen-sink": {
		Name:        "kitchen-sink",
		Description: "Everything everywhere all at once",
		Includes: []string{
			"subdomain-enum", "cloud-enum", "code-enum", "email-enum",
			"spider", "web", "tech-detect", "baddns", "wayback",
		},
	},
}

// Resolution is the flattened effect of one or more presets.
type Resolution struct {
	Flags              map[string]bool
	Modules            map[string]bool
	Excludes           map[string]bool
	Strict             bool
	MinimalDNS         bool
	Fast               bool
	SpiderDistance     int
	SpiderDepth        int
	SpiderLinksPerPage int
	WaybackURLs        bool
}

// Resolve flattens presets, following includes recursively.
func Resolve(names []string) Resolution {
	r := Resolution{
		Flags:    make(map[string]bool),
		Modules:  make(map[string]bool),
		Excludes: make(map[string]bool),
	}
	seen := make(map[string]bool)
	for _, name := range names {
		r.apply(name, seen)
	}
	return r
}

func (r *Resolution) apply(name string, seen map[string]bool) {
	name = normalize(name)
	if name == "" || seen[name] {
		return
	}
	seen[name] = true
	p, ok := Registry[name]
	if !ok {
		return
	}
	for _, inc := range p.Includes {
		r.apply(inc, seen)
	}
	for _, f := range p.Flags {
		r.Flags[f] = true
	}
	for _, m := range p.Modules {
		r.Modules[m] = true
	}
	for _, e := range p.Excludes {
		r.Excludes[e] = true
	}
	if p.Strict {
		r.Strict = true
	}
	if p.MinimalDNS {
		r.MinimalDNS = true
	}
	if p.Fast {
		r.Fast = true
	}
	if p.SpiderDistance > r.SpiderDistance {
		r.SpiderDistance = p.SpiderDistance
	}
	if p.SpiderDepth > r.SpiderDepth {
		r.SpiderDepth = p.SpiderDepth
	}
	if p.SpiderLinksPerPage > r.SpiderLinksPerPage {
		r.SpiderLinksPerPage = p.SpiderLinksPerPage
	}
	if p.WaybackURLs {
		r.WaybackURLs = true
	}
}

func normalize(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r':
			continue
		default:
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
			out = append(out, r)
		}
	}
	return string(out)
}

// Names returns the sorted preset names.
func Names() []string {
	out := make([]string, 0, len(Registry))
	for name := range Registry {
		out = append(out, name)
	}
	// stable, dependency-free sort
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
