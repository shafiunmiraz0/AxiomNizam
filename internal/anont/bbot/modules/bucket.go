package modules

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/event"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"
)

var bucketNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

// bucketProvider describes one cloud-storage backend.
type bucketProvider struct {
	name         string
	delimiters   []string
	baseDomains  []string
	regions      []string
	supportsOpen bool
	buildURL     func(bucket, base, region string) string
	exists       func(status int) bool
	openCheck    func(ctx context.Context, m *module.Info, bucket, raw string) string
	filterHost   func(host string) bool
	cleanURL     func(raw string) string
}

// BucketTemplate is the Go port of bbot/modules/templates/bucket.py. It derives
// candidate bucket names from in-scope DNS names and probes each provider.
type BucketTemplate struct {
	module.Info
	provider bucketProvider
	mu       sync.Mutex
	tried    map[string]struct{}
}

func newBucket(bucketName string, provider bucketProvider) *BucketTemplate {
	return &BucketTemplate{
		Info: module.Info{
			Name_:                  bucketName,
			WatchedEvents:          []event.Type{event.DNSName, event.StorageBucket},
			ProducedEvents:         []event.Type{event.StorageBucket, event.Finding},
			Flags_:                 []string{"safe", "active", "cloud-enum", "web"},
			InScopeOnly_:           false,
			ScopeDistanceModifier_: 3,
			Priority_:              5,
		},
		provider: provider,
		tried:    make(map[string]struct{}),
	}
}

// Handle derives bucket candidates from a DNS name or expands an existing
// bucket event.
func (m *BucketTemplate) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if ev.Type == event.DNSName {
		if ev.ScopeDistance > 0 {
			return nil, nil
		}
		return m.handleDNSName(ctx, ev), nil
	}
	if ev.Type == event.StorageBucket {
		return m.handleBucket(ctx, ev), nil
	}
	return nil, nil
}

func (m *BucketTemplate) handleDNSName(ctx context.Context, ev *event.Event) []*event.Event {
	host := strings.ToLower(strings.TrimSpace(ev.Host))
	if host == "" || util.IsIP(host) {
		return nil
	}
	stem := util.ParentDomain(host)
	candidates := make(map[string]struct{})
	for _, base := range []string{host, stem} {
		if base == "" {
			continue
		}
		split := strings.Split(base, ".")
		for _, delim := range m.provider.delimiters {
			candidates[strings.Join(split, delim)] = struct{}{}
		}
	}
	return m.probe(ctx, ev, candidates)
}

func (m *BucketTemplate) handleBucket(ctx context.Context, ev *event.Event) []*event.Event {
	if m.provider.filterHost != nil && !m.provider.filterHost(ev.Host) {
		return nil
	}
	bucketName, _ := ev.DataJSON["name"].(string)
	raw := ev.URL()
	if raw == "" {
		if s, ok := ev.DataJSON["url"].(string); ok {
			raw = s
		}
	}
	var out []*event.Event
	if m.provider.supportsOpen && m.provider.openCheck != nil && bucketName != "" {
		if description := m.provider.openCheck(ctx, &m.Info, bucketName, raw); description != "" {
			finding, err := m.NewJSON(event.Finding, map[string]any{
				"host":        ev.Host,
				"url":         raw,
				"description": description,
				"name":        "Open Storage Bucket",
				"severity":    "LOW",
				"confidence":  "HIGH",
			}, ev)
			if err == nil {
				finding.AddTag(m.provider.name)
				out = append(out, finding)
			}
		}
	}
	if bucketName != "" {
		candidates := map[string]struct{}{bucketName: {}}
		out = append(out, m.probe(ctx, ev, candidates)...)
	}
	return out
}

func (m *BucketTemplate) probe(ctx context.Context, ev *event.Event, candidates map[string]struct{}) []*event.Event {
	var out []*event.Event
	for bucketName := range candidates {
		bucketName = strings.ToLower(strings.TrimSpace(bucketName))
		if !validBucketName(bucketName) {
			continue
		}
		if !m.markTried(bucketName) {
			continue
		}
		for _, base := range m.provider.baseDomains {
			regions := m.provider.regions
			if len(regions) == 0 {
				regions = []string{""}
			}
			for _, region := range regions {
				raw := m.provider.buildURL(bucketName, base, region)
				body, status, _, err := apiRequest(ctx, &m.Info, "GET", raw, nil, nil, 16<<20)
				if err != nil || !m.provider.exists(status) {
					continue
				}
				clean := raw
				if m.provider.cleanURL != nil {
					clean = m.provider.cleanURL(raw)
				}
				child, err := m.NewJSON(event.StorageBucket, map[string]any{
					"name": bucketName,
					"url":  clean,
				}, ev)
				if err != nil {
					continue
				}
				child.AddTag(m.provider.name)
				out = append(out, child)
				_ = body
				break
			}
		}
	}
	return out
}

func (m *BucketTemplate) markTried(bucket string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.tried[bucket]; ok {
		return false
	}
	m.tried[bucket] = struct{}{}
	return true
}

func validBucketName(bucket string) bool {
	if bucket == "" || util.IsIP(bucket) || !bucketNameRe.MatchString(bucket) {
		return false
	}
	return !strings.Contains(bucket, "..")
}

func standardExists(status int) bool { return status != 0 && status != 404 }

func standardOpen(ctx context.Context, m *module.Info, bucket, raw string) string {
	if raw == "" {
		return ""
	}
	body, status, _, err := apiRequest(ctx, m, "GET", raw, nil, nil, 8<<20)
	if err != nil || status != 200 {
		return ""
	}
	if strings.Contains(string(body), "Contents") || strings.Contains(string(body), "<ListBucketResult") {
		return "Open storage bucket"
	}
	return ""
}

// NewBucketAmazon creates the S3 bucket module.
func NewBucketAmazon() *BucketTemplate {
	return newBucket("bucket_amazon", bucketProvider{
		name:         "amazon",
		delimiters:   []string{"", ".", "-"},
		baseDomains:  []string{"s3.amazonaws.com"},
		regions:      []string{""},
		supportsOpen: true,
		buildURL: func(bucket, base, region string) string {
			return "https://" + bucket + "." + base + "/"
		},
		exists:    standardExists,
		openCheck: standardOpen,
	})
}

// NewBucketDigitalOcean creates the DigitalOcean Spaces bucket module.
func NewBucketDigitalOcean() *BucketTemplate {
	return newBucket("bucket_digitalocean", bucketProvider{
		name:         "digitalocean",
		delimiters:   []string{"", "-"},
		baseDomains:  []string{"digitaloceanspaces.com"},
		regions:      []string{"ams3", "fra1", "nyc3", "sfo2", "sfo3", "sgp1"},
		supportsOpen: true,
		buildURL: func(bucket, base, region string) string {
			return "https://" + bucket + "." + region + "." + base + "/"
		},
		exists:    standardExists,
		openCheck: standardOpen,
	})
}

// NewBucketHetzner creates the Hetzner Object Storage bucket module.
func NewBucketHetzner() *BucketTemplate {
	return newBucket("bucket_hetzner", bucketProvider{
		name:         "hetzner",
		delimiters:   []string{"", "-"},
		baseDomains:  []string{"your-objectstorage.com"},
		regions:      []string{"fsn1", "nbg1", "hel1"},
		supportsOpen: true,
		buildURL: func(bucket, base, region string) string {
			return "https://" + bucket + "." + region + "." + base + "/"
		},
		exists:    standardExists,
		openCheck: standardOpen,
	})
}

// NewBucketFirebase creates the Firebase database module.
func NewBucketFirebase() *BucketTemplate {
	return newBucket("bucket_firebase", bucketProvider{
		name:        "google",
		delimiters:  []string{"", "-"},
		baseDomains: []string{"firebaseio.com"},
		regions:     []string{""},
		filterHost: func(host string) bool {
			return strings.HasSuffix(host, ".firebaseio.com")
		},
		buildURL: func(bucket, base, region string) string {
			return "https://" + bucket + "." + base + "/.json"
		},
		exists: standardExists,
		openCheck: func(ctx context.Context, m *module.Info, bucket, raw string) string {
			body, status, _, err := apiRequest(ctx, m, "GET", strings.TrimSuffix(raw, "/")+"/.json", nil, nil, 8<<20)
			if err == nil && status == 200 && len(body) > 0 {
				return "Open storage bucket"
			}
			return ""
		},
	})
}

// NewBucketGoogle creates the Google Cloud Storage bucket module.
func NewBucketGoogle() *BucketTemplate {
	return newBucket("bucket_google", bucketProvider{
		name:        "google",
		delimiters:  []string{"", "-", ".", "_"},
		baseDomains: []string{"storage.googleapis.com"},
		regions:     []string{""},
		filterHost: func(host string) bool {
			return strings.HasSuffix(host, ".googleapis.com")
		},
		buildURL: func(bucket, base, region string) string {
			return "https://www.googleapis.com/storage/v1/b/" + url.PathEscape(bucket)
		},
		exists: func(status int) bool {
			return status != 0 && status != 400 && status != 404
		},
		openCheck: func(ctx context.Context, m *module.Info, bucket, raw string) string {
			bad := []string{
				"storage.buckets.get", "storage.buckets.list", "storage.buckets.create",
				"storage.objects.get", "storage.objects.list", "storage.objects.create",
			}
			q := make([]string, 0, len(bad))
			for _, p := range bad {
				q = append(q, "permissions="+url.QueryEscape(p))
			}
			endpoint := "https://www.googleapis.com/storage/v1/b/" + url.PathEscape(bucket) +
				"/iam/testPermissions?" + strings.Join(q, "&")
			body, status, _, err := apiRequest(ctx, m, "GET", endpoint, nil, nil, 1<<20)
			if err != nil || status != 200 {
				return ""
			}
			var parsed struct {
				Permissions []string `json:"permissions"`
			}
			if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Permissions) == 0 {
				return ""
			}
			return "Open permissions on storage bucket (" + strings.Join(parsed.Permissions, ",") + ")"
		},
	})
}

// NewBucketMicrosoft creates the Azure blob-storage module.
func NewBucketMicrosoft() *BucketTemplate {
	return newBucket("bucket_microsoft", bucketProvider{
		name:        "microsoft",
		delimiters:  []string{"", "-"},
		baseDomains: []string{"blob.core.windows.net"},
		regions:     []string{""},
		buildURL: func(bucket, base, region string) string {
			return "https://" + bucket + "." + base + "/" + bucket + "?restype=container"
		},
		exists: func(status int) bool { return status != 0 },
		cleanURL: func(raw string) string {
			parts := strings.Split(raw, "/")
			if len(parts) >= 3 {
				return strings.Join(parts[:3], "/")
			}
			return raw
		},
	})
}

// NewBucketFileEnum enumerates files inside open S3-compatible buckets.
func NewBucketFileEnum() *BucketFileEnum {
	return &BucketFileEnum{Info: module.Info{
		Name_:                  "bucket_file_enum",
		WatchedEvents:          []event.Type{event.StorageBucket},
		ProducedEvents:         []event.Type{event.URLUnverified},
		Flags_:                 []string{"safe", "passive", "cloud-enum"},
		InScopeOnly_:           false,
		ScopeDistanceModifier_: 2,
		Priority_:              4,
	}}
}

// BucketFileEnum lists keys from open bucket XML listings.
type BucketFileEnum struct{ module.Info }

const bucketFileLimit = 100

// Handle parses an S3 ListBucketResult and emits file URLs.
func (m *BucketFileEnum) Handle(ctx context.Context, ev *event.Event) ([]*event.Event, error) {
	if !ev.HasTag("amazon") && !ev.HasTag("digitalocean") && !ev.HasTag("hetzner") {
		return nil, nil
	}
	raw := ev.URL()
	if raw == "" {
		return nil, nil
	}
	body, status, _, err := apiRequest(ctx, &m.Info, "GET", raw, nil, nil, 32<<20)
	if err != nil || status != 200 {
		return nil, nil
	}
	keyRe := regexp.MustCompile(`(?s)<Key>(.*?)</Key>`)
	var out []*event.Event
	for _, match := range keyRe.FindAllStringSubmatch(string(body), -1) {
		key := strings.TrimSpace(match[1])
		if key == "" {
			continue
		}
		fileURL := strings.TrimSuffix(raw, "/") + "/" + strings.TrimPrefix(key, "/")
		if util.IsBlacklistedExtension(fileURL) {
			continue
		}
		child, err := m.New(fileURL, event.URLUnverified, ev)
		if err != nil {
			continue
		}
		child.AddTag("filedownload")
		out = append(out, child)
		if len(out) >= bucketFileLimit {
			break
		}
	}
	return out, nil
}
