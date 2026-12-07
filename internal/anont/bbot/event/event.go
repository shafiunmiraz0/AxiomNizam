// Package event is the native Go port of BBOT's event model.
//
// It mirrors the Python event classes closely enough that the rest of the
// engine (scope, modules, output) can operate on the same concepts:
// type, data, host, port, tags, scope distance, parent, and discovered
// metadata (DNS records, HTTP responses, TLS certificate details).
package event

import (
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/util"

	"github.com/google/uuid"
)

// Type is a BBOT event type.
type Type string

const (
	DNSName           Type = "DNS_NAME"
	DNSNameUnresolved Type = "DNS_NAME_UNRESOLVED"
	DNSNameUnverified Type = "DNS_NAME_UNVERIFIED"
	IPAddress         Type = "IP_ADDRESS"
	IPRange           Type = "IP_RANGE"
	OpenTCPPort       Type = "OPEN_TCP_PORT"
	OpenUDPPort       Type = "OPEN_UDP_PORT"
	URL               Type = "URL"
	URLUnverified     Type = "URL_UNVERIFIED"
	URLHint           Type = "URL_HINT"
	HTTPResponse      Type = "HTTP_RESPONSE"
	RawDNSRecord      Type = "RAW_DNS_RECORD"
	RawText           Type = "RAW_TEXT"
	EmailAddress      Type = "EMAIL_ADDRESS"
	Finding           Type = "FINDING"
	Technology        Type = "TECHNOLOGY"
	Protocol          Type = "PROTOCOL"
	Certificate       Type = "CERTIFICATE"
	StorageBucket     Type = "STORAGE_BUCKET"
	CodeRepository    Type = "CODE_REPOSITORY"
	WebParameter      Type = "WEB_PARAMETER"
	ASN               Type = "ASN"
	OrgStub           Type = "ORG_STUB"
	Username          Type = "USERNAME"
	Social            Type = "SOCIAL"
	AzureTenant       Type = "AZURE_TENANT"
	MobileApp         Type = "MOBILE_APP"
	Filesystem        Type = "FILESYSTEM"
	BlacklistRegex    Type = "BLACKLIST_REGEX"
	Geolocation       Type = "GEOLOCATION"
	Password          Type = "PASSWORD"
	HashedPassword    Type = "HASHED_PASSWORD"
	VirtualHost       Type = "VIRTUAL_HOST"
	WAF               Type = "WAF"
	Scan              Type = "SCAN"
	Finished          Type = "FINISHED"
)

// CertInfo captures the certificate material consumed by the sslcert module.
type CertInfo struct {
	CommonName   string   `json:"common_name,omitempty"`
	SANs         []string `json:"sans,omitempty"`
	Emails       []string `json:"emails,omitempty"`
	Issuer       string   `json:"issuer,omitempty"`
	NotAfter     string   `json:"not_after,omitempty"`
	SerialNumber string   `json:"serial_number,omitempty"`
}

// Event is one discovered entity. It is deliberately close to BBOT's
// BaseEvent: modules receive it, inspect it, and return derived events.
type Event struct {
	Type     Type
	Data     string
	DataJSON map[string]any

	Host          string
	Port          int
	ScopeDistance int
	InScope       bool

	Tags map[string]struct{}

	Module   string
	Parent   *Event
	ParentID string
	UUID     string

	Timestamp float64

	ResolvedHosts []string

	RawDNSRecords map[string][]string
	DNSChildren   map[string][]string

	HTTPStatus       int
	HTTPTitle        string
	RedirectLocation string
	Body             string
	Headers          map[string][]string
	CertInfo         *CertInfo
	SpiderDistance   int
}

// New builds and sanitizes an event. If typ is empty the type is inferred.
func New(data string, typ Type) (*Event, error) {
	data = strings.TrimSpace(data)
	if data == "" {
		return nil, fmt.Errorf("event data must not be empty")
	}
	if typ == "" {
		inferred, err := Infer(data)
		if err != nil {
			return nil, err
		}
		typ = inferred
	}
	typ = Type(strings.ToUpper(strings.TrimSpace(string(typ))))

	e := &Event{
		Type:      typ,
		Tags:      make(map[string]struct{}),
		UUID:      uuid.NewString(),
		Timestamp: float64(time.Now().UnixNano()) / 1e9,
	}

	switch typ {
	case DNSName, DNSNameUnresolved, DNSNameUnverified:
		host, err := util.NormalizeHost(data)
		if err != nil {
			return nil, err
		}
		e.Data = host
		e.Host = host
		if strings.Count(host, ".") > 1 {
			e.AddTag("subdomain")
		} else {
			e.AddTag("domain")
		}

	case IPAddress:
		ip := net.ParseIP(strings.Trim(strings.TrimSpace(data), "[]"))
		if ip == nil {
			return nil, fmt.Errorf("invalid IP address %q", data)
		}
		e.Data = ip.String()
		e.Host = e.Data
		if ip.To4() != nil {
			e.AddTag("ipv4")
		} else {
			e.AddTag("ipv6")
		}
		if ip.IsPrivate() {
			e.AddTag("private-ip")
		}

	case IPRange:
		_, network, err := net.ParseCIDR(strings.TrimSpace(data))
		if err != nil {
			return nil, fmt.Errorf("invalid IP range %q: %w", data, err)
		}
		if ones, bits := network.Mask.Size(); ones == bits {
			return New(network.IP.String(), IPAddress)
		}
		e.Data = network.String()
		e.Host = network.String()
		if network.IP.To4() != nil {
			e.AddTag("ipv4")
		} else {
			e.AddTag("ipv6")
		}

	case OpenTCPPort, OpenUDPPort:
		host, port, err := util.SplitHostPort(data)
		if err != nil {
			return nil, err
		}
		host, err = util.NormalizeHost(host)
		if err != nil {
			return nil, err
		}
		e.Host = host
		e.Port = port
		e.Data = util.MakeNetloc(host, port)

	case URL, URLUnverified, StorageBucket:
		u, err := util.NormalizeURL(data)
		if err != nil {
			return nil, err
		}
		e.Data = u.String()
		e.Host = u.Hostname()
		e.Port = util.PortFromURL(e.Data, 0)
		e.DataJSON = map[string]any{"url": e.Data}
		if strings.HasSuffix(u.Path, "/") {
			e.AddTag("dir")
		} else {
			e.AddTag("endpoint")
		}

	case EmailAddress:
		email := strings.ToLower(strings.TrimSpace(data))
		if !util.IsEmail(email) {
			return nil, fmt.Errorf("invalid email address %q", data)
		}
		parts := strings.SplitN(email, "@", 2)
		e.Data = email
		e.Host = strings.TrimSuffix(parts[1], ".")

	case ASN:
		val := strings.TrimSpace(data)
		val = strings.TrimPrefix(strings.ToUpper(val), "ASN:")
		val = strings.TrimPrefix(strings.ToUpper(val), "AS")
		if _, err := strconv.Atoi(val); err != nil {
			return nil, fmt.Errorf("invalid ASN %q", data)
		}
		e.Data = val

	case OrgStub, Username, Filesystem, MobileApp, Social, AzureTenant, BlacklistRegex,
		URLHint, Geolocation, Password, HashedPassword, VirtualHost, WAF:
		e.Data = strings.TrimSpace(data)
		e.Host = hostFromFreeform(data)

	default:
		e.Data = data
		e.Host = hostFromFreeform(data)
	}

	return e, nil
}

// NewJSON builds an event whose primary data is a JSON object. This covers
// HTTP_RESPONSE, FINDING, WEB_PARAMETER, TECHNOLOGY, and similar types.
func NewJSON(typ Type, data map[string]any) (*Event, error) {
	typ = Type(strings.ToUpper(strings.TrimSpace(string(typ))))
	if typ == "" {
		return nil, fmt.Errorf("event type must not be empty")
	}
	if data == nil {
		data = map[string]any{}
	}
	cp := make(map[string]any, len(data))
	for k, v := range data {
		cp[k] = v
	}
	e := &Event{
		Type:      typ,
		DataJSON:  cp,
		Tags:      make(map[string]struct{}),
		UUID:      uuid.NewString(),
		Timestamp: float64(time.Now().UnixNano()) / 1e9,
	}
	if tags, ok := data["tags"].([]string); ok {
		for _, t := range tags {
			e.AddTag(t)
		}
	}
	if tags, ok := data["tags"].([]any); ok {
		for _, t := range tags {
			if s, ok := t.(string); ok {
				e.AddTag(s)
			}
		}
	}
	e.Host = hostFromJSON(data)
	if rawURL, ok := data["url"].(string); ok && rawURL != "" {
		e.Port = util.PortFromURL(rawURL, 0)
	}
	if p, ok := data["port"].(int); ok {
		e.Port = p
	}
	if p, ok := data["port"].(float64); ok {
		e.Port = int(p)
	}
	if s, ok := data["status_code"].(int); ok {
		e.HTTPStatus = s
	}
	if s, ok := data["status_code"].(float64); ok {
		e.HTTPStatus = int(s)
	}
	if s, ok := data["http_title"].(string); ok {
		e.HTTPTitle = s
	}
	if s, ok := data["title"].(string); ok && e.HTTPTitle == "" {
		e.HTTPTitle = s
	}
	if s, ok := data["redirect_location"].(string); ok {
		e.RedirectLocation = s
	}
	if s, ok := data["body"].(string); ok {
		e.Body = s
	}
	if h, ok := data["header"].(map[string][]string); ok {
		e.Headers = h
	}
	return e, nil
}

// Infer detects the event type from a target string.
func Infer(data string) (Type, error) {
	s := strings.TrimSpace(data)
	lower := strings.ToLower(s)

	// URLs are checked before typed prefixes so "http://..." isn't read as
	// an HTTP: selector.
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return URLUnverified, nil
	}

	if typ, rest, ok := parseTyped(s); ok {
		_ = rest
		return typ, nil
	}

	if ip := net.ParseIP(strings.Trim(s, "[]")); ip != nil {
		return IPAddress, nil
	}
	if _, _, err := net.ParseCIDR(s); err == nil {
		return IPRange, nil
	}
	if util.IsEmail(s) {
		return EmailAddress, nil
	}
	if util.IsASN(s) {
		return ASN, nil
	}
	if host, _, err := util.SplitHostPort(s); err == nil && (util.IsHostname(host) || net.ParseIP(host) != nil) {
		return OpenTCPPort, nil
	}
	if util.IsHostname(s) {
		return DNSName, nil
	}
	return "", fmt.Errorf("unable to autodetect event type from %q", s)
}

// ParseSeed parses one scan target into an event seed.
func ParseSeed(input string) (*Event, error) {
	input = strings.TrimSpace(input)
	if input == "" || strings.HasPrefix(input, "#") {
		return nil, fmt.Errorf("empty target")
	}
	if typ, rest, ok := parseTyped(input); ok {
		switch typ {
		case OrgStub, Username, ASN, BlacklistRegex, Filesystem, MobileApp, Social, AzureTenant:
			return New(rest, typ)
		}
	}
	typ, err := Infer(input)
	if err != nil {
		return nil, err
	}
	return New(input, typ)
}

func parseTyped(s string) (Type, string, bool) {
	idx := strings.IndexByte(s, ':')
	if idx <= 0 || idx > 24 {
		return "", "", false
	}
	prefix := strings.ToUpper(strings.TrimSpace(s[:idx]))
	rest := strings.TrimSpace(s[idx+1:])
	if rest == "" {
		return "", "", false
	}
	switch prefix {
	case "ORG", "ORG_STUB":
		return OrgStub, rest, true
	case "USER", "USERNAME":
		return Username, rest, true
	case "ASN", "AS":
		if _, err := strconv.Atoi(rest); err == nil {
			return ASN, rest, true
		}
	case "RE", "REGEX":
		return BlacklistRegex, rest, true
	case "FILE", "FOLDER", "DIR", "PATH", "FILESYSTEM":
		return Filesystem, rest, true
	case "DNS_NAME", "DNS":
		return DNSName, rest, true
	case "IP_ADDRESS", "IP":
		return IPAddress, rest, true
	case "IP_RANGE", "CIDR":
		return IPRange, rest, true
	case "URL", "URL_UNVERIFIED":
		return URLUnverified, rest, true
	case "EMAIL", "EMAIL_ADDRESS":
		return EmailAddress, rest, true
	case "OPEN_TCP_PORT":
		return OpenTCPPort, rest, true
	case "STORAGE_BUCKET":
		return StorageBucket, rest, true
	case "MOBILE_APP", "APK", "IPA", "APP":
		return MobileApp, rest, true
	case "SOCIAL":
		return Social, rest, true
	case "AZURE_TENANT":
		return AzureTenant, rest, true
	case "FINDING":
		return Finding, rest, true
	case "TECHNOLOGY":
		return Technology, rest, true
	case "PROTOCOL":
		return Protocol, rest, true
	case "CODE_REPOSITORY", "CODE_REPO":
		return CodeRepository, rest, true
	case "URL_HINT":
		return URLHint, rest, true
	}
	return "", "", false
}

func hostFromJSON(data map[string]any) string {
	if u, ok := data["url"].(string); ok && u != "" {
		if h := util.HostFromURL(u); h != "" {
			return h
		}
	}
	if h, ok := data["host"].(string); ok {
		if normal, err := util.NormalizeHost(h); err == nil {
			return normal
		}
		return strings.ToLower(strings.TrimSpace(h))
	}
	if netloc, ok := data["netloc"].(string); ok {
		if h, _, err := util.SplitHostPort(netloc); err == nil {
			return h
		}
		return netloc
	}
	return ""
}

func hostFromFreeform(data string) string {
	if h := util.HostFromURL(data); h != "" {
		return h
	}
	if h, _, err := util.SplitHostPort(data); err == nil {
		return h
	}
	if h, err := util.NormalizeHost(data); err == nil {
		return h
	}
	return ""
}

// AddTag adds a tag.
func (e *Event) AddTag(tag string) {
	if tag == "" {
		return
	}
	if e.Tags == nil {
		e.Tags = make(map[string]struct{})
	}
	e.Tags[strings.ToLower(strings.TrimSpace(tag))] = struct{}{}
}

// AddTags adds several tags.
func (e *Event) AddTags(tags ...string) {
	for _, t := range tags {
		e.AddTag(t)
	}
}

// HasTag reports whether a tag is present.
func (e *Event) HasTag(tag string) bool {
	_, ok := e.Tags[strings.ToLower(strings.TrimSpace(tag))]
	return ok
}

// RemoveTag removes a tag.
func (e *Event) RemoveTag(tag string) { delete(e.Tags, strings.ToLower(tag)) }

// TagList returns sorted tags.
func (e *Event) TagList() []string {
	if len(e.Tags) == 0 {
		return nil
	}
	out := make([]string, 0, len(e.Tags))
	for t := range e.Tags {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// URL returns the event's URL when it has one.
func (e *Event) URL() string {
	if e.DataJSON != nil {
		if u, ok := e.DataJSON["url"].(string); ok && u != "" {
			return u
		}
	}
	switch e.Type {
	case URL, URLUnverified, StorageBucket:
		return e.Data
	}
	return ""
}

// Identity is the deduplication key for an event.
func (e *Event) Identity() string {
	switch e.Type {
	case URL, URLUnverified:
		return string(e.Type) + "|" + e.URL()
	case HTTPResponse:
		return "HTTP_RESPONSE|" + e.URL()
	case OpenTCPPort, OpenUDPPort:
		return string(e.Type) + "|" + strings.ToLower(e.Data)
	case DNSName, DNSNameUnresolved, IPAddress, IPRange, EmailAddress, ASN, OrgStub, Username:
		return string(e.Type) + "|" + strings.ToLower(e.Data)
	}
	if e.Data != "" {
		return string(e.Type) + "|" + e.Data
	}
	b, _ := json.Marshal(e.DataJSON)
	return string(e.Type) + "|" + string(b)
}

// Pretty returns a human display string.
func (e *Event) Pretty() string {
	if u := e.URL(); u != "" {
		if e.HTTPStatus != 0 {
			return fmt.Sprintf("[%d] %s", e.HTTPStatus, u)
		}
		return u
	}
	if e.Data != "" {
		return e.Data
	}
	b, _ := json.Marshal(e.DataJSON)
	return string(b)
}

// Clone returns a shallow copy with independent tag/data maps.
func (e *Event) Clone() *Event {
	if e == nil {
		return nil
	}
	cp := *e
	cp.Tags = make(map[string]struct{}, len(e.Tags))
	for k, v := range e.Tags {
		cp.Tags[k] = v
	}
	if e.DataJSON != nil {
		cp.DataJSON = make(map[string]any, len(e.DataJSON))
		for k, v := range e.DataJSON {
			cp.DataJSON[k] = v
		}
	}
	return &cp
}

// MarshalJSON emits an event compatible with the stdout/json output modules.
func (e *Event) MarshalJSON() ([]byte, error) {
	m := map[string]any{
		"type":           string(e.Type),
		"host":           e.Host,
		"timestamp":      e.Timestamp,
		"tags":           e.TagList(),
		"scope_distance": e.ScopeDistance,
		"in_scope":       e.InScope,
	}
	if e.UUID != "" {
		m["uuid"] = e.UUID
	}
	if e.Module != "" {
		m["module"] = e.Module
	}
	if e.ParentID != "" {
		m["parent"] = e.ParentID
	}
	if e.Port > 0 {
		m["port"] = e.Port
	}
	if e.Data != "" {
		m["data"] = e.Data
	}
	if e.DataJSON != nil {
		m["data_json"] = e.DataJSON
	}
	if len(e.ResolvedHosts) > 0 {
		m["resolved_hosts"] = e.ResolvedHosts
	}
	if e.HTTPStatus != 0 {
		m["http_status"] = e.HTTPStatus
	}
	if e.HTTPTitle != "" {
		m["http_title"] = e.HTTPTitle
	}
	if e.RedirectLocation != "" {
		m["redirect_location"] = e.RedirectLocation
	}
	if e.CertInfo != nil {
		m["cert_info"] = e.CertInfo
	}
	return json.Marshal(m)
}

// ToModelJSON converts the event into the JSONL shape consumed by the
// ANONT module store (see internal/anont/models.Event).
func (e *Event) ToModelJSON() ([]byte, error) {
	return e.MarshalJSON()
}

// URLLike reports whether the event can be requested over HTTP.
func (e *Event) URLLike() bool {
	switch e.Type {
	case URL, URLUnverified, OpenTCPPort:
		return true
	default:
		return false
	}
}

// CertInfoFromMap converts a JSON cert_info value into CertInfo.
func CertInfoFromMap(v any) *CertInfo {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	ci := &CertInfo{}
	if s, ok := m["common_name"].(string); ok {
		ci.CommonName = s
	}
	if s, ok := m["issuer"].(string); ok {
		ci.Issuer = s
	}
	if s, ok := m["not_after"].(string); ok {
		ci.NotAfter = s
	}
	ci.SANs = stringSlice(m["sans"])
	ci.Emails = stringSlice(m["emails"])
	return ci
}

func stringSlice(v any) []string {
	switch val := v.(type) {
	case []string:
		return val
	case []any:
		out := make([]string, 0, len(val))
		for _, item := range val {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
