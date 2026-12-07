<p align="center">
  <img src="axiomnizam-logo-minimal.svg" alt="AxiomNizam" width="140" />
</p>

<h1 align="center">AxiomNizam</h1>

<p align="center">
  <strong>Enterprise Data Control Plane</strong>
</p>

<p align="center">
  <a href="https://github.com/shafiunmiraz0/AxiomNizam/actions"><img alt="Build" src="https://img.shields.io/badge/build-passing-brightgreen" /></a>
  <a href="https://go.dev/"><img alt="Go" src="https://img.shields.io/badge/go-1.25-blue" /></a>
  <a href="https://github.com/shafiunmiraz0/AxiomNizam/blob/main/LICENSE"><img alt="License" src="https://img.shields.io/badge/license-proprietary-red" /></a>
  <a href="https://shafiunmiraz0.github.io/AxiomNizam/charts"><img alt="Helm" src="https://img.shields.io/badge/helm-v0.1.0-blueviolet" /></a>
</p>

---

AxiomNizam is a self-hosted data control plane built in Go. It provides IAM, object storage, file scanning, ETL/CDC pipelines, API management, and zero-trust security — all in a single binary with embedded Raft consensus.

## Key Features

- **IAM & Zero Trust** — JWT auth, RBAC, risk-based MFA (TOTP), session revocation, continuous verification, field-level encryption
- **Object Storage** — S3-compatible native storage with SafeGate 6-stage file scanner (metadata, MIME, SVG XSS, macros, archive bombs, native AV)
- **Data Platform** — API Builder, CSV upload, dashboard generation, GIS conversion, SQL assistant (OpenClaw/Ollama)
- **ETL/CDC Pipelines** — Declarative pipeline orchestration with K8s-style reconcilers
- **Gatekeeper 2FA** — TOTP enrollment, challenge/verify flow, trusted devices, backup codes, adaptive risk scoring
- **Embedded Raft** — Single-binary deployment with HashiCorp Raft consensus, no external etcd required
- **ANONT Recon / OSINT** — Allowlisted attack-surface discovery scans with a web console, REST API, and `axiomnizamctl anont` commands
- **118 Internal Modules** — Catalog, quality, schema registry, governance, federation, feature store, ML pipelines, and more

## Codebase

| Metric | Count |
|--------|-------|
| Total code files | 1,177 |
| Total code lines | 314,455 |
| Go files | 1,092 |
| Go lines | 257,233 |
| Internal modules | 118 |
| Internal Go files | 1,041 |
| Internal Go lines | 242,335 |

## Quick Start

### Helm (recommended for K8s)

```bash
helm repo add axiomnizam https://shafiunmiraz0.github.io/AxiomNizam/charts
helm repo update

helm install axiomnizam axiomnizam/axiomnizam \
  -n axiomnizam --create-namespace \
  --set postgresql.password=<password> \
  --set iam.sysadminPassword=<password>
```

### Docker Compose

```bash
docker compose up -d --build
```

| Service | URL |
|---------|-----|
| API + Frontend | https://localhost:8000 |
| Keycloak | http://localhost:8080 |

### From Source

```bash
# Build
go build -o axiomnizam .

# Run (Raft mode, no etcd needed)
STORAGE_BACKEND=raft ./axiomnizam
```

## Architecture

```
┌─────────────────────────────────────────────────┐
│                   Clients                        │
│         (Browser, CLI, API Consumers)            │
└──────────────────────┬──────────────────────────┘
                       │
┌──────────────────────▼──────────────────────────┐
│              Gin HTTP Server (:8000)              │
│  ┌─────────┐ ┌─────────┐ ┌────────┐ ┌────────┐ │
│  │  Auth   │ │  RBAC   │ │ Policy │ │  Rate  │ │
│  │  JWT    │ │  Engine │ │ Engine │ │ Limit  │ │
│  └────┬────┘ └────┬────┘ └───┬────┘ └────────┘ │
│       └───────────┼──────────┘                  │
│                   ▼                              │
│  ┌──────────────────────────────────────────┐   │
│  │           API Handlers (111 modules)      │   │
│  │  IAM · Storage · Jobs · CDC · ETL · GIS  │   │
│  │  Builder · Scanner · Gatekeeper · More   │   │
│  └──────────────────┬───────────────────────┘   │
│                     ▼                            │
│  ┌──────────────────────────────────────────┐   │
│  │     K8s-Style Reconcilers (30+)          │   │
│  │   GenericController + WorkQueue          │   │
│  └──────────────────┬───────────────────────┘   │
└─────────────────────┼───────────────────────────┘
                      ▼
┌─────────────────────────────────────────────────┐
│          Storage Backend (pluggable)             │
│   ┌──────────────┐   ┌─────────────────────┐   │
│   │ Embedded Raft │   │ External etcd       │   │
│   │ (default)     │   │ (optional)          │   │
│   └──────────────┘   └─────────────────────┘   │
│                    + PostgreSQL                  │
└─────────────────────────────────────────────────┘
```

## Configuration

Core environment variables (see [docs/HELM_VALUES_REFERENCE.md](docs/HELM_VALUES_REFERENCE.md) for full list):

| Variable | Default | Description |
|----------|---------|-------------|
| `API_PORT` | `8000` | Server port |
| `STORAGE_BACKEND` | `raft` | `raft` (embedded) or `etcd` |
| `TLS_ENABLED` | `true` | Enable HTTPS |
| `TLS_AUTO_GENERATE` | `true` | Auto-generate self-signed certs |
| `POSTGRES_HOST` | `localhost` | PostgreSQL host |
| `POSTGRES_PASSWORD` | — | **Required** |
| `IAM_SYSADMIN_EMAIL` | — | **Required** bootstrap admin email |
| `IAM_SYSADMIN_PASSWORD` | — | **Required** bootstrap admin password |

All config is via environment variables or `.env` file. See `.env.example` for the full list.

### System Audit Logging (Kubernetes-style)

`internal/systemaudit` records every request as an `audit.k8s.io/v1` `Event`
and writes newline-delimited JSON to date-wise files (dates are UTC):

```
/data/audit_logs/
├── audit-2026-12-02.log
├── audit-2026-12-02.1.log      # same-day size rotation
└── audit-2026-12-01.log
```

Docker Compose mounts this directory as the `audit-logs` volume; the Helm
chart provisions an `audit-logs` PVC. Key environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `SYSTEM_AUDIT_ENABLED` | `true` | Enable request auditing |
| `SYSTEM_AUDIT_LOG_DIR` | `./data/audit_logs` | Date-wise `.log` output directory |
| `SYSTEM_AUDIT_LEVEL` | `Metadata` | `None`, `Metadata`, `Request`, or `RequestResponse` |
| `SYSTEM_AUDIT_POLICY_FILE` | — | Optional Kubernetes-style audit policy |
| `SYSTEM_AUDIT_MAX_AGE_DAYS` | `30` | Delete files older than this |
| `SYSTEM_AUDIT_MAX_BACKUPS` | `10` | Keep at most this many files |
| `SYSTEM_AUDIT_MAX_SIZE_MB` | `100` | Rotate within a day at this size |

Inspect logs through the authenticated API:

- `GET /api/v1/audit/system/status`
- `GET /api/v1/audit/system/files`
- `GET /api/v1/audit/system/events?date=YYYY-MM-DD&limit=100`

A custom policy uses the same shape as the Kubernetes audit policy:

```yaml
apiVersion: audit.k8s.io/v1
kind: Policy
rules:
  - level: Request
    nonResourceURLs:
      - /auth/*
    omitStages:
      - RequestReceived
  - level: Metadata
    omitStages:
      - RequestReceived
```

Request and response bodies are captured only at `Request` /
`RequestResponse` levels and sensitive fields (password, token, secret,
private key, API key, and similar) are redacted before writing.

### ANONT Recon / OSINT

ANONT (Axiom Nizam OSINT) is the `internal/anont` module for attack-surface
discovery. It runs an embedded native Go port of the
[BBOT](https://github.com/blacklanternsecurity/bbot) event engine and module
set in-process, streams events into a bounded per-scan ring, and persists
artifacts under `ANONT_OUTPUT_DIR`. No Python, BBOT, masscan, or external
scanner binary is required at runtime.

The engine mirrors BBOT's core concepts: typed events (`DNS_NAME`,
`IP_ADDRESS`, `OPEN_TCP_PORT`, `URL`, `HTTP_RESPONSE`, `FINDING`, ...),
scope distance, target/blacklist matching, presets, and flag-driven module
selection. The first ported module batch covers DNS resolution, subdomain
brute-force, common SRV records, HTTP probing, native TCP port scanning,
certificate transparency (`crt.sh`), Wayback Machine CDX, `robots.txt`,
TLS certificate extraction, technology fingerprinting, `security.txt`,
takeover detection, speculation, and excavation. Passive DNS sources include
`crt.sh`, Cert Spotter, AnubisDB, HackerTarget, RapidDNS, subdomain.center,
urlscan.io, and AlienVault OTX (with an API key); DNS record modules cover CAA,
BIMI, and TLS-RPT.

Configuration:

| Variable | Default | Description |
|----------|---------|-------------|
| `ANONT_ENABLED` | `true` | Enable the module and its routes |
| `ANONT_OUTPUT_DIR` | `./data/anont_scans` | Directory for `events.ndjson` and scan artifacts |
| `ANONT_TIMEOUT` | `30m` | Default per-scan timeout |
| `ANONT_MAX_TIMEOUT` | `2h` | Upper bound for a requested timeout |
| `ANONT_MAX_CONCURRENT` | `2` | Maximum simultaneous scans |
| `ANONT_MAX_TARGETS` | `100` | Maximum targets per scan |
| `ANONT_MAX_EVENTS_PER_SCAN` | `5000` | Events retained in memory per scan |
| `ANONT_DEFAULT_PRESET` | `subdomain-enum` | Preset used when a request omits one |
| `ANONT_WORKERS` | `8` | Concurrent engine workers |
| `ANONT_WORDLIST` | *(embedded)* | Filesystem path or URL for the subdomain wordlist |
| `ANONT_HTTP_TIMEOUT` | `10s` | Per-request HTTP timeout |
| `ANONT_DNS_TIMEOUT` | `5s` | Per-lookup DNS timeout |
| `ANONT_DNS_NAMESERVERS` | *(system)* | Comma-separated DNS resolvers |
| `ANONT_PORTSCAN_PORTS` | *(top 100)* | Comma-separated TCP ports for the portscan module |
| `ANONT_CERTSPOTTER_API_KEY` | — | Optional Cert Spotter API key |
| `ANONT_OTX_API_KEY` | — | Optional AlienVault OTX API key (enables the `otx` module) |
| `ANONT_CHAOS_API_KEY` | — | Optional ProjectDiscovery Chaos key |
| `ANONT_SECURITYTRAILS_API_KEY` | — | Optional SecurityTrails key |
| `ANONT_VIRUSTOTAL_API_KEY` | — | Optional VirusTotal key |
| `ANONT_FULLHUNT_API_KEY` | — | Optional FullHunt key |
| `ANONT_C99_API_KEY` | — | Optional c99.nl key |
| `ANONT_LEAKIX_API_KEY` | — | Optional LeakIX key |
| `ANONT_BUFFEROVERRUN_API_KEY` | — | Optional BufferOverrun key |
| `ANONT_CENSYS_API_KEY` | — | Optional Censys `key:secret` |
| `ANONT_SHODAN_API_KEY` | — | Optional Shodan key |
| `ANONT_OTILABS_API_KEY` | — | Optional OTI Labs RapidAPI key |
| `ANONT_DNSDUMPSTER_API_KEY` | — | Optional DNSDumpster key |
| `ANONT_TRICKEST_API_KEY` | — | Optional Trickest key |
| `ANONT_BEVIGIL_API_KEY` | — | Optional BeVigil key |
| `ANONT_SUBDOMAINRADAR_API_KEY` | — | Optional SubDomainRadar key |
| `ANONT_GITHUB_API_KEY` | — | Optional GitHub token (raises rate limits) |
| `ANONT_URLSCAN_URLS` | `false` | Emit `URL_UNVERIFIED` events from urlscan.io |
| `ANONT_EMIT_RAW_DNS` | `false` | Emit `RAW_DNS_RECORD` events from BIMI/TLS-RPT lookups |
| `ANONT_ALLOWED_PRESETS` | `subdomain-enum,web,...` | Comma-separated preset allowlist |
| `ANONT_ALLOWED_MODULES` | *(empty)* | Comma-separated module allowlist |
| `ANONT_ALLOWED_FLAGS` | `safe,passive,...` | Comma-separated flag allowlist |

Only allowlisted presets, modules, and flags are accepted; the server also
enforces the timeout, concurrency, and target limits above. Scans are kept in
memory and mirrored to the platform KV store when available.

REST API (all routes require authentication):

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/api/v1/anont/status` | Module status, engine availability, limits |
| `GET` | `/api/v1/anont/presets` | Allowlisted presets |
| `GET` | `/api/v1/anont/modules` | Allowlisted modules and flags |
| `GET` | `/api/v1/anont/stats` | Scan and event counters |
| `GET` | `/api/v1/anont/scans?status=&limit=` | List scans |
| `POST` | `/api/v1/anont/scans` | Start a scan |
| `GET` | `/api/v1/anont/scans/:id` | Scan detail |
| `GET` | `/api/v1/anont/scans/:id/events?limit=&type=` | Retained events |
| `POST` | `/api/v1/anont/scans/:id/cancel` | Cancel a scan |
| `DELETE` | `/api/v1/anont/scans/:id` | Delete a terminal scan |

Start a scan with `curl`:

```bash
curl -sk https://localhost:8000/api/v1/anont/scans \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"targets":["example.com"],"preset":"subdomain-enum","fast_mode":true}'
```

CLI:

```bash
axiomnizamctl anont status
axiomnizamctl anont presets
axiomnizamctl anont modules
axiomnizamctl anont stats

# Start a scan and wait for the result
axiomnizamctl anont scan example.com --preset subdomain-enum --wait

# Multiple targets, extra presets, modules, and flags
axiomnizamctl anont scan example.com api.example.com \
  --preset subdomain-enum --presets web --module httpx --flag safe

axiomnizamctl anont scans --status running
axiomnizamctl anont get <scan-id>
axiomnizamctl anont events <scan-id> --type DNS_NAME --limit 500
axiomnizamctl anont watch <scan-id> --interval 5s
axiomnizamctl anont cancel <scan-id>
axiomnizamctl anont delete <scan-id> --yes
```

Add `--output json` or `--output yaml` for machine-readable output.

Web UI: signed-in admins, system managers, and managers can open `/anont` for
an overview dashboard, a scan launcher, scan history, and an event explorer
with log tails and per-type counts. The sidebar links jump to
`#overview`, `#new-scan`, `#scans`, and `#detail`.

## Project Structure

```
├── main.go                          # Server entry point
├── cmd/
│   ├── axiomnizam-server/           # Server CLI
│   └── axiomnizamctl/               # CLI tool
├── internal/
│   ├── iam/                         # Identity & Access Management
│   ├── gatekeeper/                  # 2FA (TOTP, risk engine, challenges)
│   ├── storage/                     # Object storage + SafeGate scanner
│   ├── scanner/                     # 6-stage file scanning pipeline
│   ├── antivirus/                   # Native AV engine
│   ├── apibuilder/                  # API Builder + SQL assistant
│   ├── frontend/                    # HTML/JS/CSS dashboards
│   ├── platform/                    # Raft, controllers, store, GC
│   ├── encryption/                  # AES-256-GCM, auto-encrypt, KMS
│   ├── rbac/                        # Role-based access control
│   ├── auth/                        # JWT validation
│   ├── apigateway/                  # Rate limiting, API keys, validation
│   ├── securitymon/                 # Anomaly detection, threat response
│   ├── systemaudit/                 # Kubernetes-style audit logs (date-wise .log)
│   ├── anont/                        # ANONT recon / OSINT scans (API, runner, storage)
│   └── ...                          # 111 modules total
├── helm/axiomnizam/                 # Helm chart
├── docs/                            # Documentation
├── Dockerfile                       # Multi-stage build
└── docker-compose.yml               # Local dev stack
```

## Security

AxiomNizam implements zero-trust architecture across 19 phases:

- RSA-256 JWT signatures with JTI revocation
- Risk-based authentication with IP/device fingerprinting
- TOTP MFA with step-up challenges on sensitive operations
- RBAC + policy engine with IP/time conditions
- TLS everywhere (auto-generated or cert-manager)
- Pre-commit file scanning (malicious objects never written)
- Field-level AES-256-GCM encryption via struct tags
- Hash-chain sealed audit logs in PostgreSQL
- K8s NetworkPolicies for micro-segmentation

See [docs/ZERO_TRUST_ARCHITECTURE.md](docs/ZERO_TRUST_ARCHITECTURE.md) for the full security model.

## Documentation

| Document | Description |
|----------|-------------|
| [HELM_RELEASE_GUIDE.md](docs/HELM_RELEASE_GUIDE.md) | How to package and publish the Helm chart |
| [HELM_VALUES_REFERENCE.md](docs/HELM_VALUES_REFERENCE.md) | All configurable Helm values |
| [ZERO_TRUST_ARCHITECTURE.md](docs/ZERO_TRUST_ARCHITECTURE.md) | Security model and implementation |
| [RAFT_STORAGE_GUIDE.md](docs/RAFT_STORAGE_GUIDE.md) | Embedded Raft storage operations |
| [SECURITY_AUDIT.md](docs/SECURITY_AUDIT.md) | Security audit findings |
| [MODULE_ENRICHMENT_PLAN.md](docs/MODULE_ENRICHMENT_PLAN.md) | Module standardization plan |
| [CODING_PRACTICES.md](docs/CODING_PRACTICES.md) | Code standards reference |

## Contributing

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/my-change`)
3. Commit your changes (`git commit -m "Add my feature"`)
4. Push to the branch (`git push origin feature/my-change`)
5. Open a Pull Request

## License

Proprietary. See [LICENSE](LICENSE) for details.
