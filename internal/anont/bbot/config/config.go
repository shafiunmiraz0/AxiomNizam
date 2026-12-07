// Package config holds the native Go BBOT engine configuration.
package config

import (
	"time"
)

// Config mirrors the subset of bbot defaults.yml that the native engine
// currently understands. Unknown options are ignored.
type Config struct {
	ScanID    string
	Home      string
	Targets   []string
	Blacklist []string

	// Scope
	StrictScope    bool
	SearchDistance int

	// DNS
	DNSDisabled     bool
	DNSMinimal      bool
	DNSTimeout      time.Duration
	DNSConcurrency  int
	DNSRunawayLimit int
	DNSNameservers  []string

	// Web
	HTTPTimeout      time.Duration
	HTTPUserAgent    string
	HTTPMaxBody      int64
	HTTPMaxRedirects int
	HTTPInsecure     bool
	HTTPRetries      int
	HTTPHeaders      map[string]string
	HTTPProxy        string

	// Spider
	SpiderDistance       int
	SpiderDepth          int
	SpiderLinksPerPage   int
	SpiderMaxURLsPerHost int

	// Engine
	MaxWorkers    int
	MaxEvents     int
	ModuleTimeout time.Duration
	FastMode      bool
	EssentialOnly bool

	// DNS brute-force
	Wordlist             []string
	WordlistPath         string
	DNSBruteMaxDepth     int
	DNSBruteMaxWords     int
	DNSBruteConcurrency  int
	DNSCommonSRVMaxDepth int

	// Port scanning
	PortscanPorts       []int
	PortscanTimeout     time.Duration
	PortscanConcurrency int
	PortscanMaxHosts    int

	// Speculation
	SpeculatePorts      []int
	SpeculateIPRangeMax int

	// IP neighbor expansion
	IPNeighborBits int

	// Passive API modules
	EnableCRT         bool
	EnableWayback     bool
	WaybackMaxRecords int
	WaybackURLs       bool
	EnableBaddns      bool
	EnableSSLCert     bool
	EnableRobots      bool
	EnableTechDetect  bool
	EnableSecurityTXT bool

	// Optional API credentials for key-gated modules, indexed by module
	// name (for example "certspotter", "otx").
	APIKeys map[string]string

	// URLScanURLs also emits URL_UNVERIFIED events from urlscan.io.
	URLScanURLs bool
	// EmitRawDNSRecords emits RAW_DNS_RECORD events from DNS TXT modules.
	EmitRawDNSRecords bool

	// URL handling
	URLQueryRemove   bool
	URLQueryCollapse bool
}

// Default returns the built-in native engine defaults.
func Default() Config {
	return Config{
		SearchDistance:  0,
		DNSTimeout:      5 * time.Second,
		DNSConcurrency:  50,
		DNSRunawayLimit: 5,

		HTTPTimeout:      10 * time.Second,
		HTTPUserAgent:    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/119.0.0.0 Safari/537.36 Edg/119.0.2151.97",
		HTTPMaxBody:      5 * 1024 * 1024,
		HTTPMaxRedirects: 5,
		HTTPInsecure:     true,
		HTTPRetries:      1,
		HTTPHeaders:      map[string]string{},

		SpiderDistance:       0,
		SpiderDepth:          1,
		SpiderLinksPerPage:   25,
		SpiderMaxURLsPerHost: 500,

		MaxWorkers:    8,
		MaxEvents:     100000,
		ModuleTimeout: 5 * time.Minute,

		DNSBruteMaxDepth:     3,
		DNSBruteMaxWords:     300,
		DNSBruteConcurrency:  100,
		DNSCommonSRVMaxDepth: 2,

		PortscanPorts:       TopTCPPorts(),
		PortscanTimeout:     750 * time.Millisecond,
		PortscanConcurrency: 150,
		PortscanMaxHosts:    1024,

		SpeculatePorts:      []int{80, 443},
		SpeculateIPRangeMax: 4096,
		IPNeighborBits:      4,

		EnableCRT:         true,
		EnableWayback:     true,
		WaybackMaxRecords: 1000,
		WaybackURLs:       false,
		EnableBaddns:      true,
		EnableSSLCert:     true,
		EnableRobots:      true,
		EnableTechDetect:  true,
		EnableSecurityTXT: true,

		APIKeys: map[string]string{},

		URLQueryRemove:   true,
		URLQueryCollapse: true,
	}
}

// TopTCPPorts returns BBOT's nmap top-100 TCP port set.
func TopTCPPorts() []int {
	return []int{
		7, 9, 13, 21, 22, 23, 25, 26, 37, 53,
		79, 80, 81, 88, 106, 110, 111, 113, 119, 135,
		139, 143, 144, 179, 199, 389, 427, 443, 444, 445,
		465, 513, 514, 515, 543, 544, 548, 554, 587, 631,
		646, 873, 990, 993, 995, 1025, 1026, 1027, 1028, 1029,
		1110, 1433, 1720, 1723, 1755, 1900, 2000, 2001, 2049, 2121,
		2717, 3000, 3128, 3306, 3389, 3986, 4899, 5000, 5009, 5051,
		5060, 5101, 5190, 5357, 5432, 5631, 5666, 5800, 5900, 6000,
		6001, 6646, 7070, 8000, 8008, 8009, 8080, 8081, 8443, 8888,
		9100, 9999, 10000, 32768, 49152, 49153, 49154, 49155, 49156, 49157,
	}
}
