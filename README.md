# Proxy Manager

Proxy Manager is a high-performance, centralized proxy lease service built in Go. It provides an exclusive leasing mechanism for bots or automated workers to acquire proxies safely without race conditions.

## Features

- **Exclusive Leasing**: Prevents multiple bots from using the same proxy simultaneously using pessimistic locking (`SELECT FOR UPDATE SKIP LOCKED`).
- **Fair Rotation (LRU)**: Proxies are rotated fairly based on the least recently used strategy.
- **Geolocation Fallback**: Gracefully falls back to other countries when the requested `country_code` is depleted.
- **Auto-Sync with Webshare**: Automatically synchronizes proxy lists from Webshare every 24 hours with exponential backoff retries.
- **Auto-Expiry**: Background job to release proxies if a bot crashes or forgets to release its lease (TTL-based).
- **Graceful Shutdown**: Properly terminates active HTTP requests and background jobs upon receiving a shutdown signal.
- **Auto-Migration**: Self-contained database migrations executed automatically upon startup.

## Tech Stack

- **Language**: Go 1.26
- **Database**: PostgreSQL (with built-in `golang-migrate`)
- **Architecture**: Clean Architecture

## Quick Start (Docker)

Ensure you have Docker and Docker Compose installed.

1. Clone this repository.
2. Create `.env` file from the example:
   ```bash
   cp .env.example .env
   ```
   *Edit `.env` to set your `INTERNAL_API_KEY`, `DATABASE_URL`, and `WEBSHARE_API_KEY`.*
3. Run the application:
   ```bash
   make start
   ```

## 1Panel Deployment

Proxy Manager is fully compatible with 1Panel's Go Runtime, eliminating the need for complex docker orchestration.

1. Upload the entire project directory (including `migrations/`) to your 1Panel server.
2. In the 1Panel Dashboard, go to **Websites > Runtime** and create a new **Go App**.
3. Set the following parameters:
   - **Application**: Go `1.26`
   - **Directory**: The uploaded project folder.
   - **Run script**: `go run cmd/server/main.go`
4. Add the following **Environment Variables**:
   - `DATABASE_URL=postgres://user:pass@host:5432/db?sslmode=disable`
   - `INTERNAL_API_KEY=your_secret_key`
   - `WEBSHARE_API_KEY=your_webshare_key`
5. Click **Deploy**. The application will automatically run its PostgreSQL migrations and start serving requests.

## API Endpoints

All endpoints (except healthcheck) require the `Authorization: Bearer <INTERNAL_API_KEY>` header.

### 1. Lease a Proxy
`POST /v1/proxies/lease`
```json
// Request (Optional filters)
{
  "country_code": "US",
  "ttl_seconds": 600
}
```

### 2. Release a Proxy
`POST /v1/proxies/release`
```json
// Request
{
  "lease_id": "123e4567-e89b-12d3-a456-426614174000"
}
```

### 3. Check Proxy Stats
`GET /v1/proxies/stats`

### 4. Health Check (No Auth Required)
`GET /health`

## Testing & Quality Assurance

Proxy Manager includes extensive logic and comprehensive stress testing scripts to guarantee zero deadlocks under high concurrency.

Run all tests via Makefile:
```bash
make test
```

## Internal Architecture Details
For detailed system specifications, data modeling, and clean architecture rules, please see [AGENTS.md](AGENTS.md).
