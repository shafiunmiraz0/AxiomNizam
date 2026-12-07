package modules

import (
	bbotconfig "axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/config"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/module"
	"axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/preset"
)

// All returns a fresh instance of every ported module.
func All() []module.Module {
	return []module.Module{
		NewDNSResolve(),
		NewSpeculate(),
		NewExcavate(),
		NewDNSBrute(),
		NewDNSCommonSRV(),
		NewHTTP(),
		NewPortscan(),
		NewRobots(),
		NewSSLCert(),
		NewCRT(),
		NewWayback(),
		NewBadDNS(),
		NewTechDetect(),
		NewSecurityTXT(),
		NewAnubisDB(),
		NewCertSpotter(),
		NewHackerTarget(),
		NewRapidDNS(),
		NewSubdomainCenter(),
		NewURLScan(),
		NewOTX(),
		NewDNSCAA(),
		NewDNSBIMI(),
		NewDNSTLSRPT(),
		NewChaos(),
		NewSecurityTrails(),
		NewVirusTotal(),
		NewFullHunt(),
		NewC99(),
		NewLeakIX(),
		NewBufferOverrun(),
		NewMySSL(),
		NewCensysDNS(),
		NewShodanDNS(),
		NewOTILabs(),
		NewDNSDumpster(),
		NewTrickest(),
		NewBeVigil(),
		NewSubdomainRadar(),
		NewAzureTenant(),
		NewPGP(),
		NewEmailFormat(),
		NewSkyMem(),
		NewViewDNS(),
		NewIPNeighbor(),
		NewSocial(),
		NewCodeRepository(),
		NewDockerHub(),
		NewGitHubOrg(),
		NewBucketAmazon(),
		NewBucketDigitalOcean(),
		NewBucketHetzner(),
		NewBucketFirebase(),
		NewBucketGoogle(),
		NewBucketMicrosoft(),
		NewBucketFileEnum(),
		NewGraphQLIntrospection(),
		NewASPNETBinExposure(),
		NewURLManipulation(),
	}
}

// keyedModules require a configured API key. When the key is absent the
// module is skipped instead of silently making unauthenticated no-op requests.
var keyedModules = map[string]bool{
	"otx":            true,
	"chaos":          true,
	"securitytrails": true,
	"virustotal":     true,
	"fullhunt":       true,
	"c99":            true,
	"leakix":         true,
	"bufferoverrun":  true,
	"censys_dns":     true,
	"shodan_dns":     true,
	"otilabs":        true,
	"dnsdumpster":    true,
	"trickest":       true,
	"bevigil":        true,
	"subdomainradar": true,
}

// Select resolves presets, explicit modules, and flags into the module set
// that should run for a scan.
func Select(presets, explicitModules, explicitFlags []string, cfg bbotconfig.Config) []module.Module {
	res := preset.Resolve(presets)
	for _, m := range explicitModules {
		res.Modules[normalize(m)] = true
	}
	for _, f := range explicitFlags {
		res.Flags[normalize(f)] = true
	}
	if cfg.FastMode {
		res.Excludes["excavate"] = true
		res.Excludes["dnsbrute"] = true
		res.Excludes["dnscommonsrv"] = true
		res.Excludes["crt"] = true
		res.Excludes["wayback"] = true
	}

	var out []module.Module
	for _, m := range All() {
		name := normalize(m.Name())
		enabled := false

		switch name {
		case "dnsresolve", "speculate":
			enabled = !cfg.DNSDisabled
		case "excavate":
			enabled = !cfg.FastMode
		}

		if res.Modules[name] {
			enabled = true
		}
		if !enabled {
			for _, flag := range m.Flags() {
				if res.Flags[normalize(flag)] {
					enabled = true
					break
				}
			}
		}
		if res.Excludes[name] {
			enabled = false
		}
		switch name {
		case "crt":
			enabled = enabled && cfg.EnableCRT
		case "wayback":
			enabled = enabled && cfg.EnableWayback
		case "baddns":
			enabled = enabled && cfg.EnableBaddns
		case "sslcert":
			enabled = enabled && cfg.EnableSSLCert
		case "robots":
			enabled = enabled && cfg.EnableRobots
		case "techdetect":
			enabled = enabled && cfg.EnableTechDetect
		case "securitytxt":
			enabled = enabled && cfg.EnableSecurityTXT
		case "otx":
			// OTX requires an API key; without one it would be a no-op.
			enabled = enabled && cfg.APIKeys["otx"] != ""
		}
		if keyedModules[name] && cfg.APIKeys[name] == "" {
			enabled = false
		}
		if enabled {
			out = append(out, m)
		}
	}
	return out
}

func normalize(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

// DefaultSubdomainWordlist is a compact, embedded replacement for BBOT's
// 5,000-entry SecLists wordlist. It is intentionally small enough to keep
// scans fast out of the box; operators can point ANONT_WORDLIST at a larger
// list.
func DefaultSubdomainWordlist() []string {
	return []string{
		"www", "mail", "email", "webmail", "smtp", "pop", "pop3", "imap", "mx", "ns",
		"ns1", "ns2", "ns3", "ns4", "dns", "dns1", "dns2", "api", "api1", "api2",
		"app", "apps", "application", "admin", "administrator", "portal", "dashboard",
		"dev", "develop", "developer", "development", "staging", "stage", "test",
		"testing", "qa", "uat", "prod", "production", "demo", "sandbox", "beta",
		"alpha", "preview", "preprod", "release", "internal", "intranet", "extranet",
		"vpn", "remote", "gateway", "gw", "proxy", "firewall", "router", "switch",
		"cdn", "static", "assets", "media", "images", "img", "files", "file", "download",
		"downloads", "upload", "uploads", "docs", "doc", "documentation", "wiki",
		"help", "support", "status", "monitor", "monitoring", "metrics", "grafana",
		"prometheus", "kibana", "elastic", "elasticsearch", "logs", "log", "syslog",
		"db", "database", "mysql", "postgres", "postgresql", "mongo", "mongodb", "redis",
		"cache", "memcached", "queue", "rabbitmq", "kafka", "zookeeper", "consul",
		"vault", "jenkins", "ci", "cd", "build", "builds", "git", "gitlab", "github",
		"bitbucket", "svn", "repo", "repos", "registry", "docker", "k8s", "kubernetes",
		"cluster", "node", "node1", "node2", "server", "server1", "server2", "host",
		"host1", "host2", "web", "web1", "web2", "www1", "www2", "www3", "m", "mobile",
		"wap", "shop", "store", "cart", "checkout", "pay", "payment", "payments",
		"billing", "invoice", "invoices", "account", "accounts", "login", "signin",
		"sso", "auth", "identity", "id", "oauth", "secure", "ssl", "tls", "cert",
		"crm", "erp", "hr", "finance", "sales", "marketing", "blog", "news", "forum",
		"community", "social", "chat", "meet", "video", "stream", "live", "tv", "radio",
		"ftp", "sftp", "ssh", "telnet", "ldap", "ldaps", "radius", "ntp", "time",
		"backup", "backups", "bak", "archive", "old", "new", "legacy", "v1", "v2",
		"v3", "beta1", "beta2", "edge", "origin", "lb", "load", "loadbalancer",
		"ingress", "egress", "service", "services", "micro", "microservice", "grpc",
		"graphql", "rest", "soap", "ws", "websocket", "socket", "mqtt", "iot",
		"office", "owa", "exchange", "autodiscover", "lync", "skype", "teams", "zoom",
		"conference", "calendar", "cal", "contacts", "addressbook", "drive", "cloud",
		"storage", "s3", "blob", "bucket", "backup1", "backup2", "scan", "scanner",
		"security", "sec", "soc", "siem", "waf", "ids", "ips", "av", "antivirus",
		"proxy1", "proxy2", "squid", "nginx", "apache", "httpd", "tomcat", "jboss",
		"weblogic", "glassfish", "nodejs", "python", "php", "java", "dotnet", "iis",
		"cpanel", "whm", "plesk", "webmin", "phpmyadmin", "adminer", "pma", "mysqladmin",
		"phpinfo", "info", "health", "healthcheck", "ping", "trace", "debug", "console",
		"terminal", "shell", "cmd", "run", "exec", "cron", "job", "jobs", "worker",
		"workers", "scheduler", "task", "tasks", "flow", "workflow", "etl", "data",
		"dataset", "warehouse", "analytics", "report", "reports", "bi", "tableau",
		"powerbi", "looker", "ml", "ai", "model", "models", "inference", "train",
		"training", "notebook", "jupyter", "lab", "labs", "research", "rnd", "eng",
		"engineering", "ops", "devops", "sre", "platform", "infra", "infrastructure",
		"terraform", "ansible", "puppet", "chef", "salt", "nagios", "zabbix", "pager",
		"pagerduty", "opsgenie", "victor", "victorops", "slack", "discord", "telegram",
		"bot", "bots", "webhook", "webhooks", "hook", "hooks", "callback", "callbacks",
		"ip", "ipv4", "ipv6", "v4", "v6", "whois", "rdns", "ptr", "reverse",
	}
}
