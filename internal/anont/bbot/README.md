# Native Go BBOT engine

This package is the in-process Go port of the
[BBOT](https://github.com/blacklanternsecurity/bbot) recon engine. ANONT uses
it directly; there is no Python/`bbot` child process, `masscan`, or external
scanner binary at runtime.

## Layout

| Go package | BBOT source | Purpose |
|------------|-------------|---------|
| `event` | `core/event/` | Typed events, inference, seed parsing, JSON schema |
| `scope` | `scanner/target.py` | Targets, blacklists, strict/subdomain scope, CIDR/regex |
| `preset` | `presets/*.yml` | Preset resolution (flags, modules, excludes, engine settings) |
| `module` | `modules/base.py` | Module contract and metadata |
| `modules` | `modules/*.py` | Ported modules and selection logic |
| `engine` | `scanner/manager.py`, dispatcher | Concurrent queue, dedupe, scope distance, module dispatch |
| `config` | `defaults.yml` | Engine defaults |
| `util` | `core/helpers/` | Host/URL/domain helpers |

## Ported modules

- `dnsresolve` — `modules/internal/dnsresolve.py`
- `speculate` — `modules/internal/speculate.py`
- `excavate` — `modules/internal/excavate.py` (regex extraction; YARA rules not yet ported)
- `dnsbrute` — `modules/dnsbrute.py`
- `dnscommonsrv` — `modules/dnscommonsrv.py`
- `http` — `modules/http.py`
- `portscan` — `modules/portscan.py` (native TCP connect scan instead of masscan)
- `robots` — `modules/robots.py`
- `sslcert` — `modules/sslcert.py`
- `crt` — `modules/crt.py`
- `wayback` — `modules/wayback.py` (CDX subset)
- `baddns` — `modules/baddns.py` (dangling CNAME + service fingerprints)
- `techdetect` — native replacement for `fingerprintx`/technology modules
- `securitytxt` — `modules/securitytxt.py`
- `anubisdb` — `modules/anubisdb.py`
- `certspotter` — `modules/certspotter.py`
- `hackertarget` — `modules/hackertarget.py`
- `rapiddns` — `modules/rapiddns.py`
- `subdomaincenter` — `modules/subdomaincenter.py`
- `urlscan` — `modules/urlscan.py`
- `otx` — `modules/otx.py` (requires `ANONT_OTX_API_KEY`)
- `dnscaa` — `modules/dnscaa.py` (native RFC 1035 CAA lookup)
- `dnsbimi` — `modules/dnsbimi.py`
- `dnstlsrpt` — `modules/dnstlsrpt.py`
- `chaos` — `modules/chaos.py` (requires `ANONT_CHAOS_API_KEY`)
- `securitytrails` — `modules/securitytrails.py` (requires `ANONT_SECURITYTRAILS_API_KEY`)
- `virustotal` — `modules/virustotal.py` (requires `ANONT_VIRUSTOTAL_API_KEY`)
- `fullhunt` — `modules/fullhunt.py` (requires `ANONT_FULLHUNT_API_KEY`)
- `c99` — `modules/c99.py` (requires `ANONT_C99_API_KEY`)
- `leakix` — `modules/leakix.py` (requires `ANONT_LEAKIX_API_KEY`)
- `bufferoverrun` — `modules/bufferoverrun.py` (requires `ANONT_BUFFEROVERRUN_API_KEY`)
- `myssl` — `modules/myssl.py`
- `censys_dns` — `modules/censys_dns.py` (requires `ANONT_CENSYS_API_KEY`)
- `shodan_dns` — `modules/shodan_dns.py` (requires `ANONT_SHODAN_API_KEY`)
- `otilabs` — `modules/otilabs.py` (requires `ANONT_OTILABS_API_KEY`)
- `dnsdumpster` — `modules/dnsdumpster.py` (requires `ANONT_DNSDUMPSTER_API_KEY`)
- `trickest` — `modules/trickest.py` (requires `ANONT_TRICKEST_API_KEY`)
- `bevigil` — `modules/bevigil.py` (requires `ANONT_BEVIGIL_API_KEY`)
- `subdomainradar` — `modules/subdomainradar.py` (requires `ANONT_SUBDOMAINRADAR_API_KEY`)
- `azure_tenant` — `modules/azure_tenant.py` (azmap.dev subset)
- `pgp` — `modules/pgp.py`
- `emailformat` — `modules/emailformat.py`
- `skymem` — `modules/skymem.py`
- `viewdns` — `modules/viewdns.py`
- `ipneighbor` — `modules/ipneighbor.py`
- `social` — `modules/social.py`
- `code_repository` — `modules/code_repository.py`
- `dockerhub` — `modules/dockerhub.py`
- `github_org` — `modules/github_org.py` (optional `ANONT_GITHUB_API_KEY`)
- `bucket_amazon` — `modules/bucket_amazon.py`
- `bucket_google` — `modules/bucket_google.py`
- `bucket_microsoft` — `modules/bucket_microsoft.py`
- `bucket_digitalocean` — `modules/bucket_digitalocean.py`
- `bucket_firebase` — `modules/bucket_firebase.py`
- `bucket_hetzner` — `modules/bucket_hetzner.py`
- `bucket_file_enum` — `modules/bucket_file_enum.py`
- `graphql_introspection` — `modules/graphql_introspection.py`
- `aspnet_bin_exposure` — `modules/aspnet_bin_exposure.py`
- `url_manipulation` — `modules/url_manipulation.py`

## Porting roadmap

Subsequent phases should add the remaining BBOT modules file-by-file,
including the remaining API-gated sources (`subdomainradar`, `censys_ip`,
`shodan_enterprise`, `securitytrails` paging), the rest of the GitHub/GitLab
family (`github_usersearch`, `github_codesearch`, `github_workflows`,
`gitlab_onprem`), `git`/`git_clone`/`trufflehog`, the code and cloud modules
(`docker_pull`, `postman`, `apkpure`, `google_playstore`), the mutation and
web-bruteforce modules (`dnsbrute_mutations`, `webbrute`,
`webbrute_shortnames`, `paramminer_*`), `iis_shortnames`, `nuclei`, `nmap`,
`wafw00f`, `waf_bypass`, `byt3bl33d3r`-style injection checks, and the
YARA-backed portions of `excavate` and `wayback`. Presets and flags already
exist in `preset` so new modules only need to declare matching `Flags()`.

> Note: modules that require an API key are only selected when the matching
> key is configured. This mirrors BBOT's mandatory-key behavior and prevents
> scans from silently making unauthenticated requests.
