package preset

import "testing"

func TestResolveFlagsAndExcludes(t *testing.T) {
	res := Resolve([]string{"subdomain-enum"})
	if !res.Flags["subdomain-enum"] {
		t.Fatalf("expected subdomain-enum flag: %+v", res)
	}
	if res.Flags["web"] {
		t.Fatal("web flag should not be set by subdomain-enum")
	}
}

func TestFastPreset(t *testing.T) {
	res := Resolve([]string{"fast"})
	if !res.Strict || !res.MinimalDNS || !res.Fast {
		t.Fatalf("fast preset did not set engine behavior: %+v", res)
	}
	for _, excluded := range []string{"excavate", "dnsbrute", "crt", "wayback"} {
		if !res.Excludes[excluded] {
			t.Fatalf("fast preset should exclude %s", excluded)
		}
	}
}

func TestIncludesAreRecursive(t *testing.T) {
	res := Resolve([]string{"kitchen-sink"})
	for _, flag := range []string{"subdomain-enum", "web", "cloud-enum", "code-enum", "email-enum", "tech-detect"} {
		if !res.Flags[flag] {
			t.Fatalf("kitchen-sink should enable %q: %+v", flag, res)
		}
	}
	if !res.Modules["http"] || !res.Modules["wayback"] {
		t.Fatalf("kitchen-sink should include http and wayback: %+v", res.Modules)
	}
	if !res.WaybackURLs {
		t.Fatal("kitchen-sink should enable Wayback URL output")
	}
}

func TestSpiderPreset(t *testing.T) {
	res := Resolve([]string{"spider"})
	if !res.Modules["http"] {
		t.Fatal("spider preset should enable http")
	}
	if res.SpiderDistance != 2 || res.SpiderDepth != 4 || res.SpiderLinksPerPage != 25 {
		t.Fatalf("unexpected spider settings: %+v", res)
	}
}
