package event

import "testing"

func TestInfer(t *testing.T) {
	cases := []struct {
		in   string
		want Type
	}{
		{"example.com", DNSName},
		{"www.example.com", DNSName},
		{"192.0.2.10", IPAddress},
		{"2001:db8::1", IPAddress},
		{"192.0.2.0/24", IPRange},
		{"https://example.com/path", URLUnverified},
		{"user@example.com", EmailAddress},
		{"AS1234", ASN},
		{"ASN:1234", ASN},
		{"example.com:8443", OpenTCPPort},
		{"[2001:db8::1]:443", OpenTCPPort},
	}
	for _, tc := range cases {
		got, err := Infer(tc.in)
		if err != nil {
			t.Fatalf("Infer(%q): %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("Infer(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
	if _, err := Infer("not a host name"); err == nil {
		t.Fatal("expected error for invalid target")
	}
}

func TestNewNormalizesAndTags(t *testing.T) {
	ev, err := New("Example.COM.", DNSName)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if ev.Data != "example.com" || ev.Host != "example.com" {
		t.Fatalf("unexpected normalization: %+v", ev)
	}
	if !ev.HasTag("domain") {
		t.Fatalf("expected domain tag, got %v", ev.TagList())
	}

	sub, err := New("WWW.Example.com", DNSName)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if !sub.HasTag("subdomain") {
		t.Fatalf("expected subdomain tag, got %v", sub.TagList())
	}

	port, err := New("example.com:443", OpenTCPPort)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if port.Host != "example.com" || port.Port != 443 {
		t.Fatalf("unexpected host:port event: %+v", port)
	}

	// A single-host CIDR collapses to an IP address.
	ip, err := New("192.0.2.7/32", IPRange)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if ip.Type != IPAddress || ip.Data != "192.0.2.7" {
		t.Fatalf("expected IP_ADDRESS, got %s %s", ip.Type, ip.Data)
	}
}

func TestParseSeed(t *testing.T) {
	cases := []struct {
		in   string
		typ  Type
		data string
	}{
		{"example.com", DNSName, "example.com"},
		{"ORG:Evil Corp", OrgStub, "Evil Corp"},
		{"USER:admin", Username, "admin"},
		{"AS1234", ASN, "1234"},
		{"https://example.com/a", URLUnverified, "https://example.com/a"},
	}
	for _, tc := range cases {
		seed, err := ParseSeed(tc.in)
		if err != nil {
			t.Fatalf("ParseSeed(%q): %v", tc.in, err)
		}
		if seed.Type != tc.typ || seed.Data != tc.data {
			t.Fatalf("ParseSeed(%q) = %s/%q, want %s/%q", tc.in, seed.Type, seed.Data, tc.typ, tc.data)
		}
	}
	if _, err := ParseSeed("# comment"); err == nil {
		t.Fatal("expected error for comment")
	}
}

func TestIdentityDeduplicates(t *testing.T) {
	a, _ := New("https://Example.com/path", URL)
	b, _ := New("https://example.com/path", URL)
	if a.Identity() != b.Identity() {
		t.Fatalf("expected identical URLs to dedupe: %q vs %q", a.Identity(), b.Identity())
	}
	c, _ := New("https://example.com/other", URL)
	if a.Identity() == c.Identity() {
		t.Fatal("expected different URLs to remain distinct")
	}
}
