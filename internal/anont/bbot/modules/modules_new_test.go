package modules

import (
	"testing"

	bbotconfig "axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/config"
)

func TestDecodeCFEmail(t *testing.T) {
	// data-cfemail value for "test@example.com".
	encoded := "1e6a7b6d6a5e7b667f736e727b307d7173"
	if got := decodeCFEmail(encoded); got != "test@example.com" {
		t.Fatalf("decodeCFEmail(%q) = %q, want test@example.com", encoded, got)
	}
	if got := decodeCFEmail("zz"); got != "" {
		t.Fatalf("invalid encoding should return empty string, got %q", got)
	}
}

func TestValidBucketName(t *testing.T) {
	valid := []string{"my-bucket", "my.bucket", "bucket123"}
	for _, name := range valid {
		if !validBucketName(name) {
			t.Fatalf("expected %q to be valid", name)
		}
	}
	invalid := []string{"", "ab", "1.2.3.4", "-leading", "trailing-", "double..dot", "UPPER"}
	for _, name := range invalid {
		if validBucketName(name) {
			t.Fatalf("expected %q to be invalid", name)
		}
	}
}

func TestKeyedModulesRequireAPIKey(t *testing.T) {
	cfg := bbotconfig.Default()
	without := selectedNames(Select([]string{"subdomain-enum"}, nil, nil, cfg))
	for name := range keyedModules {
		if without[name] {
			t.Fatalf("keyed module %q selected without a key", name)
		}
	}

	cfg.APIKeys["chaos"] = "test"
	with := selectedNames(Select([]string{"subdomain-enum"}, nil, nil, cfg))
	if !with["chaos"] {
		t.Fatalf("chaos not selected with a key: %v", with)
	}
	if with["securitytrails"] {
		t.Fatal("securitytrails selected without its own key")
	}
}

func TestEmailAndCodeEnumSelection(t *testing.T) {
	cfg := bbotconfig.Default()
	email := selectedNames(Select([]string{"email-enum"}, nil, nil, cfg))
	for _, name := range []string{"pgp", "emailformat", "skymem"} {
		if !email[name] {
			t.Fatalf("email-enum did not enable %q: %v", name, email)
		}
	}

	code := selectedNames(Select([]string{"code-enum"}, nil, nil, cfg))
	for _, name := range []string{"code_repository", "dockerhub", "github_org"} {
		if !code[name] {
			t.Fatalf("code-enum did not enable %q: %v", name, code)
		}
	}
}

func TestCloudEnumSelection(t *testing.T) {
	cfg := bbotconfig.Default()
	got := selectedNames(Select([]string{"cloud-enum"}, nil, nil, cfg))
	for _, name := range []string{
		"bucket_amazon", "bucket_google", "bucket_microsoft",
		"bucket_digitalocean", "bucket_firebase", "bucket_hetzner",
		"bucket_file_enum",
	} {
		if !got[name] {
			t.Fatalf("cloud-enum did not enable %q: %v", name, got)
		}
	}
}
