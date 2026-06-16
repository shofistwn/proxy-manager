# AGENTS: Proxy Lease Service

## 1. Background & Problem

Bots running massively (multi-instance) require different proxies to avoid IP bans. Managing proxies manually per bot introduces issues:

- **Race condition**: two or more bots might use the same proxy simultaneously, increasing the risk of getting banned.
- **Manual synchronization**: the proxy list from the provider (Webshare) has to be updated manually.

## 2. Goals

- Provide a centralized API to lease proxies exclusively.
- Prevent a single proxy from being used by more than one bot at a time.
- Automatically synchronize with the Webshare API (add/remove proxies based on the account) every 1 day.
- Provide visibility into the proxy pool status (number of free and in-use proxies).

## 3. Non-goals

- Do not handle the bot logic itself (scraping, automation, etc.).
- Do not provide proxy health checks in the initial version.

### 3.1. Tech stack

- **Docker**: as the package manager
- **Language/runtime**: Go
- **Database**: PostgreSQL
- **Lease locking**: `SELECT ... FOR UPDATE SKIP LOCKED` in PostgreSQL (atomic without additional dependencies like Redis)

## 4. Users & Scenarios

**Users**: internal bots/workers running in parallel.

**Main scenario**:
1. Bot starts → requests to lease a proxy from the service.
2. Service returns one exclusive proxy (not used by other bots).
3. Bot uses the proxy for its tasks.
4. Bot releases the proxy after completion, or the lease automatically expires (TTL) if the bot crashes or forgets to release.

## 5. Data Model

### `proxies` Table

| Column | Type | Description |
|---|---|---|
| `id` | uuid/serial | internal primary key |
| `provider` | string | provider name, e.g., `webshare` (for future multi-provider support) |
| `provider_ref` | string | proxy id on the provider's side, unique together with `provider`, for upsert sync |
| `username` | string | proxy credentials |
| `password` | string | proxy credentials |
| `proxy_address` | string | proxy IP/host |
| `port` | integer | proxy port |
| `country_code` | string, optional | from provider |
| `city_name` | string, optional | from provider |
| `in_use` | boolean, default false | lease flag |
| `lease_id` | uuid, optional | unique id for the lease session (UUIDv4), null if free |
| `lease_expires_at` | timestamp, optional | lease TTL, null if free |
| `last_used_at` | timestamp, optional | for LRU rotation strategy |
| `pending_delete` | boolean, default false | ONLY marked true if the proxy does not appear during Webshare sync but is still in_use |
| `created_at` | timestamp | audit |
| `updated_at` | timestamp, optional | audit, always updated on mutation (lease, release, sync) |

Unique constraint: (`provider`, `provider_ref`).

**Database Indexes (Optimization):**
- B-Tree Index on `(pending_delete, in_use, country_code, last_used_at)`: Accelerates candidate search operations in the Lease API (*avoids full table scan*).
- Hash/B-Tree Index on `(lease_id)`: Accelerates proxy data search during Release API requests.
- B-Tree Index on `(lease_expires_at)`: Accelerates *Auto-expiry* background job filtering.

## 6. Functional Requirements

**API Authentication**: All API endpoints must include the HTTP Header `Authorization: Bearer <INTERNAL_API_KEY>`. If the header is missing or invalid, the server will return an HTTP `401 Unauthorized` status.

### 6.1 Lease API

**`POST /v1/proxies/lease`**

Request (optional filters):
```json
{
  "country_code": "US",
  "ttl_seconds": 600
}
```

Successful response (200):
```json
{
  "success": true,
  "lease_id": "123e4567-e89b-12d3-a456-426614174000",
  "expires_at": "2026-06-15T10:30:00Z",
  "proxy": {
    "username": "username",
    "password": "password",
    "proxy_address": "1.2.3.4",
    "port": 8168,
    "country_code": "US",
    "city_name": "New York"
  }
}
```

Failed response (404/503) if no free proxy is available:
```json
{
  "success": false,
  "message": "no_available_proxy"
}
```

**Rules**:
- Selection and marking `in_use=true` must be atomic using `SELECT ... FOR UPDATE SKIP LOCKED` in PostgreSQL within a single transaction.
- Only proxies with `pending_delete=false` AND (`in_use=false` or `lease_expires_at < now()`) become candidates.
- Default strategy: least recently used (`last_used_at ASC`).
- If `country_code` is provided but no matching candidates are found, fallback to selecting all candidates without the `country_code` filter using the default strategy (LRU).

### 6.2 Release API

**`POST /v1/proxies/release`**

Request:
```json
{ "lease_id": "123e4567-e89b-12d3-a456-426614174000" }
```

Response: `200 OK`, sets `in_use=false`, `lease_id=null`, `lease_expires_at=null`, updates `last_used_at`. If `pending_delete=true`, delete the proxy data from the database.

If `lease_id` is not found/already expired → still return `200 OK` (idempotent).

### 6.3 Auto-expiry Lease

- A background job runs at short intervals (e.g., 1 minute), finding proxies with `in_use=true` and `lease_expires_at < now()`, then resetting them to a free status. If the proxy has `pending_delete=true`, delete the proxy data from the database.
- Prevents proxies from getting "stuck" if a bot crashes without calling release.

### 6.4 Webshare Synchronization

- A scheduled job runs **every 1 day** calling the Webshare API `GET /proxy/list`, with pagination (`next`).
- Includes **Exponential Backoff Retry Strategy** (2s, 4s, 8s, up to 5 attempts) to guarantee reliability if the Webshare API is temporarily down.
- Upsert based on `provider_ref`:
  - Insert new proxies.
  - Update `username`, `password`, `proxy_address`, `port`, `country_code`, `city_name` fields.
- Proxies that exist in the pool but no longer appear in the sync results:
  - If `in_use=false` → delete from the pool.
  - If `in_use=true` → mark `pending_delete=true`, the proxy will be deleted upon release or auto-expiry.

### 6.5 Monitoring/Status API (optional, nice-to-have)

**`GET /v1/proxies/stats`**
```json
{
  "total": 100,
  "in_use": 40,
  "free": 60
}
```

### 6.6 Healthcheck API

**`GET /health`**
A lightweight endpoint for Kubernetes/Docker *Liveness* and *Readiness Probes*. Executes `SELECT 1` on PostgreSQL to validate the DB connection.
Response: `200 OK` (healthy), or `503 Service Unavailable` (DB connection dropped). Does not require an authentication header.

## 7. Non-functional Requirements

- **Consistency**: lease operations must be atomic to prevent race conditions under high concurrency (hundreds of requests/second).
- **Latency**: lease API response < 100ms.
- **Reliability**: the sync job must retry with backoff if the Webshare API fails.
- **Security**: the Webshare API key and proxy credentials are stored encrypted/in a secret manager, and are not logged.
- **Observability**: log every lease/release with `lease_id`, proxy id, and timestamp for auditing.
- **Graceful Shutdown**: Upon receiving a *shutdown* signal (`SIGTERM`), the service must stop accepting new *requests*, and wait for active *HTTP requests* and *background jobs* to finish processing before completely terminating.

## 8. Configuration

| Variable | Default | Description |
|---|---|---|
| `DATABASE_URL` | - | PostgreSQL connection string (Fail-fast on boot if missing) |
| `WEBSHARE_API_KEY` | - | Webshare API key |
| `INTERNAL_API_KEY` | - | Secret key for API authentication (Fail-fast on boot if missing or empty) |
| `DEFAULT_LEASE_TTL_SECONDS` | 1800 | Default TTL if not set in the request (30 minutes) |
| `SYNC_INTERVAL_HOURS` | 24 | Webshare sync interval |
| `LEASE_EXPIRY_CHECK_INTERVAL_SECONDS` | 60 | Expired lease cleanup interval |
| `DB_MAX_OPEN_CONNS` | 50 | Maximum active connections to PostgreSQL (connection pool limit) |
| `DB_MAX_IDLE_CONNS` | 25 | Maximum *idle/standby* connections to PostgreSQL |

## 9. Success Metrics

- 0 cases of two bots holding an active `lease_id` for the same proxy (verified via concurrency testing).

## 10. Directory Structure

This application uses the Go *Clean Architecture* standard, with the following structure:

```text
proxy-manager/
├── cmd/
│   └── server/
│       └── main.go           # Application entry point & HTTP server initialization
├── internal/                 # Core logic isolated from the outside
│   ├── config/
│   │   └── config.go         # Env config parser (DATABASE_URL, WEBSHARE_API_KEY)
│   ├── handler/
│   │   ├── health.go         # HTTP Handler for Liveness Probe (GET /health)
│   │   └── proxy.go          # HTTP Handlers (POST /lease, POST /release)
│   ├── job/
│   │   ├── auto_expiry.go    # 1-minute interval background job (Auto-expiry lease)
│   │   ├── sync_webshare.go  # 1-day scheduled sync job (Webshare API)
│   │   └── sync_webshare_test.go # Unit test for Exponential Backoff logic
│   ├── middleware/
│   │   └── auth.go           # HTTP Interceptor for INTERNAL_API_KEY validation
│   ├── model/
│   │   └── proxy.go          # Struct / Data Model Definitions
│   ├── repository/
│   │   └── proxy.go          # Raw SQL queries (SELECT FOR UPDATE SKIP LOCKED, Upsert)
│   └── service/
│       └── proxy.go          # Lease business logic, pending_delete removal, etc.
├── pkg/                      # Internal modules re-usable across various projects
│   └── database/
│       └── postgres.go       # PostgreSQL database connection pool initialization
├── migrations/               # Folder for storing SQL table migration files (proxies)
├── scripts/                  # E2E test scripts
│   ├── logictest.go          # Verification script for proxy logic (LRU, Fallback, etc)
│   └── stresstest.go         # Concurrency test script for locking and deadlocks
├── .env.example              # Example of required configuration variables
├── docker-compose.yml        # Local container configuration (e.g., PostgreSQL database)
├── Dockerfile                # Instructions to build the application into a docker image
├── Makefile                  # Collection of commands (build, run, test, docker-up)
└── go.mod                    # Go module file (proxy-manager initialization, go 1.26)
```

## 11. Coding Rules & Guidelines (AI Agent Instructions)

As an AI Agent (or *Engineer*) writing code in this repository, ensure strict adherence to the following rules:

1. **Strict Clean Architecture**:
   - **Handler** (`internal/handler`): Strictly prohibited from containing *business logic* or *DB queries*. Handlers are only responsible for parsing HTTP *requests*, reading authentication, calling *Services*, and formatting JSON *Responses*.
   - **Service** (`internal/service`): The control center for business logic (domain validation, filtering, core business rules).
   - **Repository** (`internal/repository`): The only layer permitted to import and execute PostgreSQL operations (including raw queries like `SELECT FOR UPDATE SKIP LOCKED`).
2. **Dependency Injection**:
   - Use dependency injection via *structs* (e.g., `NewProxyHandler(svc ProxyService)`). Strictly prohibited from using *global* DB connection variables accessed directly from within *Services/Handlers*.
3. **Graceful Error Handling**:
   - Strictly prohibited from triggering `panic()` for *runtime* application errors. All errors must be returned as `error` to the *caller* to be safely logged.
4. **Golang Best Practices**:
   - Implement *early returns* (returning values as quickly as possible to avoid deep *nested* `if` statements).
   - Always pass `context.Context` from the HTTP layer down to the Service and Repository, so if the connection is cancelled/times out, the related DB operations can be stopped (*query cancellation*).