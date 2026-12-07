package modules

import (
	"testing"

	bbotconfig "axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
)

func selectedNames(mods []module.Module) map[string]bool {
	out := make(map[string]bool, len(mods))
	for _, m := range mods {
		out[m.Name()] = true
	}
	return out
}

func TestSelectSubdomainEnumIncludesPassiveSources(t *testing.T) {
	cfg := bbotconfig.Default()
	got := selectedNames(Select([]string{"subdomain-enum"}, nil, nil, cfg))
	for _, name := range []string{
		"dnsresolve", "speculate", "dnsbrute", "dnscommonsrv",
		"crt", "anubisdb", "certspotter", "hackertarget", "rapiddns",
		"subdomaincenter", "urlscan", "dnscaa", "dnsbimi", "dnstlsrpt", "http",
	} {
		if !got[name] {
			t.Fatalf("subdomain-enum did not enable %q: %v", name, got)
		}
	}
	if got["otx"] {
		t.Fatal("otx should be disabled without an API key")
	}
}

func TestSelectOTXRequiresKey(t *testing.T) {
	cfg := bbotconfig.Default()
	cfg.APIKeys["otx"] = "test-key"
	got := selectedNames(Select([]string{"subdomain-enum"}, nil, nil, cfg))
	if !got["otx"] {
		t.Fatalf("otx should be enabled with an API key: %v", got)
	}
}

func TestSelectFastSkipsPassiveAPIs(t *testing.T) {
	cfg := bbotconfig.Default()
	got := selectedNames(Select([]string{"fast"}, nil, nil, cfg))
	for _, name := range []string{"anubisdb", "certspotter", "hackertarget", "rapiddns", "dnscaa", "wayback"} {
		if got[name] {
			t.Fatalf("fast mode should not enable %q: %v", name, got)
		}
	}
	if !got["dnsresolve"] || !got["speculate"] {
		t.Fatalf("fast mode should keep internal modules: %v", got)
	}
}

func TestSelectExplicitModules(t *testing.T) {
	cfg := bbotconfig.Default()
	got := selectedNames(Select(nil, []string{"http", "robots"}, nil, cfg))
	if !got["http"] || !got["robots"] {
		t.Fatalf("explicit modules not selected: %v", got)
	}
	if got["dnsbrute"] {
		t.Fatalf("dnsbrute should not be selected by default: %v", got)
	}
}
