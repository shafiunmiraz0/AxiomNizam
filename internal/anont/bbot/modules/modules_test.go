package modules

import (
	"encoding/binary"
	"testing"
)

func TestFilterEnumNames(t *testing.T) {
	names := []string{
		"WWW.Example.com.",
		"www.example.com",
		"api.example.com",
		"example.com",
		"a.b.c.d.e.example.com",
		"evil.test",
		"1.2.3.4.ip.ptr.example.com",
		"",
	}
	got := filterEnumNames(names, "example.com", 5, 0)
	want := map[string]bool{
		"www.example.com": true,
		"api.example.com": true,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, name := range got {
		if !want[name] {
			t.Fatalf("unexpected name %q in %v", name, got)
		}
	}
}

func TestFilterEnumNamesRespectsLimitAndDepth(t *testing.T) {
	names := []string{"a.example.com", "b.example.com", "c.example.com"}
	if got := filterEnumNames(names, "example.com", 0, 2); len(got) != 2 {
		t.Fatalf("limit not applied: %v", got)
	}
	deep := []string{"a.b.example.com"}
	if got := filterEnumNames(deep, "example.com", 3, 0); len(got) != 0 {
		t.Fatalf("label filter not applied: %v", got)
	}
}

func TestBIMIRegex(t *testing.T) {
	cases := []struct {
		record    string
		location  string
		authority string
	}{
		{"v=BIMI1; l=https://bimi.entrust.net/example.com/logo.svg;", "https://bimi.entrust.net/example.com/logo.svg", ""},
		{"v=BIMI1; l=https://x.test/logo.svg;a=https://x.test/chain.pem", "https://x.test/logo.svg", "https://x.test/chain.pem"},
		{"v=BIMI1;", "", ""},
	}
	for _, tc := range cases {
		match := bimiRe.FindStringSubmatch(tc.record)
		if match == nil {
			t.Fatalf("BIMI record did not match: %q", tc.record)
		}
		groups := map[string]string{}
		for i, name := range bimiRe.SubexpNames() {
			if name != "" {
				groups[name] = match[i]
			}
		}
		if groups["l"] != tc.location || groups["a"] != tc.authority {
			t.Fatalf("%q parsed l=%q a=%q, want l=%q a=%q", tc.record, groups["l"], groups["a"], tc.location, tc.authority)
		}
	}
}

func TestParseDNSResponseCAA(t *testing.T) {
	packet := buildCAAResponseForTest("example.com", "issue", "letsencrypt.org")
	records, err := parseDNSResponse(packet, 0x1234, 257)
	if err != nil {
		t.Fatalf("parseDNSResponse: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("got %d records, want 1", len(records))
	}
	if records[0].Tag != "issue" || records[0].Value != "letsencrypt.org" {
		t.Fatalf("unexpected record: %+v", records[0])
	}
}

func buildCAAResponseForTest(host, tag, value string) []byte {
	packet := make([]byte, 12)
	binary.BigEndian.PutUint16(packet[0:], 0x1234)
	binary.BigEndian.PutUint16(packet[2:], 0x8180)
	binary.BigEndian.PutUint16(packet[4:], 1)
	binary.BigEndian.PutUint16(packet[6:], 1)

	for _, label := range splitLabels(host) {
		packet = append(packet, byte(len(label)))
		packet = append(packet, label...)
	}
	packet = append(packet, 0)
	packet = append(packet, 0x01, 0x01) // CAA (257)
	packet = append(packet, 0x00, 0x01) // IN

	packet = append(packet, 0xc0, 0x0c)  // name pointer to question
	packet = append(packet, 0x01, 0x01)  // type CAA
	packet = append(packet, 0x00, 0x01)  // class IN
	packet = append(packet, 0, 0, 0, 60) // ttl
	rdata := []byte{0, byte(len(tag))}
	rdata = append(rdata, tag...)
	rdata = append(rdata, value...)
	packet = append(packet, byte(len(rdata)>>8), byte(len(rdata)))
	packet = append(packet, rdata...)
	return packet
}

func splitLabels(host string) []string {
	var labels []string
	start := 0
	for i := 0; i < len(host); i++ {
		if host[i] == '.' {
			labels = append(labels, host[start:i])
			start = i + 1
		}
	}
	labels = append(labels, host[start:])
	return labels
}

func TestNormalizeNameServer(t *testing.T) {
	cases := map[string]string{
		"1.1.1.1":            "1.1.1.1:53",
		"1.1.1.1:5353":       "1.1.1.1:5353",
		"2001:db8::1":        "[2001:db8::1]:53",
		"[2001:db8::1]:5353": "[2001:db8::1]:5353",
	}
	for in, want := range cases {
		if got := normalizeNameServer(in); got != want {
			t.Fatalf("normalizeNameServer(%q) = %q, want %q", in, got, want)
		}
	}
}
