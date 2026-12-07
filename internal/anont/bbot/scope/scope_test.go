package scope

import "testing"

func TestNonStrictScopeIncludesSubdomains(t *testing.T) {
	s, err := New([]string{"example.com"}, nil, false)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, host := range []string{"example.com", "www.example.com", "a.b.example.com", "EXAMPLE.COM"} {
		if !s.InScope(host) {
			t.Fatalf("%s should be in scope", host)
		}
	}
	for _, host := range []string{"notexample.com", "example.com.evil.test", "evil.test"} {
		if s.InScope(host) {
			t.Fatalf("%s should not be in scope", host)
		}
	}
}

func TestStrictScopeMatchesExactHosts(t *testing.T) {
	s, err := New([]string{"example.com"}, nil, true)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if !s.InScope("example.com") {
		t.Fatal("exact target should be in scope")
	}
	if s.InScope("www.example.com") {
		t.Fatal("subdomain should not be in scope in strict mode")
	}
}

func TestBlacklist(t *testing.T) {
	s, err := New(
		[]string{"example.com"},
		[]string{"admin.example.com", "RE:^api[0-9]+\\.example\\.com$", "192.0.2.0/24"},
		false,
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if s.InScope("admin.example.com") {
		t.Fatal("blacklisted host should not be in scope")
	}
	if s.InScope("api12.example.com") {
		t.Fatal("regex-blacklisted host should not be in scope")
	}
	if s.InScope("192.0.2.5") {
		t.Fatal("blacklisted IP should not be in scope")
	}
	if !s.InScope("www.example.com") {
		t.Fatal("non-blacklisted host should be in scope")
	}
}

func TestIPAndCIDRTargets(t *testing.T) {
	s, err := New([]string{"192.0.2.10", "198.51.100.0/24"}, nil, false)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, host := range []string{"192.0.2.10", "198.51.100.7", "198.51.100.255"} {
		if !s.InScope(host) {
			t.Fatalf("%s should be in scope", host)
		}
	}
	for _, host := range []string{"192.0.2.11", "203.0.113.1"} {
		if s.InScope(host) {
			t.Fatalf("%s should not be in scope", host)
		}
	}
}

func TestURLTargetIsReducedToHost(t *testing.T) {
	s, err := New([]string{"https://app.example.com:8443/login"}, nil, false)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if !s.InScope("app.example.com") {
		t.Fatal("URL target should reduce to its host")
	}
}
