# FIM (Fengfeng Instant Messaging)

English | [中文](README.md)



## Introduction

- An instant messaging microservice project. The goal is to build an instant messaging system on a Go microservice stack, organize Go concurrency and the project structure along the way, and get hands-on with middleware usage.
- The core is on the backend, not the frontend.



## Core Features

- At its core, FIM provides microservice-based messaging similar to chat features in WeChat, Douyin, and the like.

**Account & Authentication (auth)**: registration, login, refresh token rotation with replay detection, logout, multi-device sessions, account banning, WebSocket ticket issuance.

**Users & Friends (user)**: user profiles and profile updates, user search, friend requests and approval, mutual friendship, blocking, account status sync events.

**Conversations & Messages (conversation)**: direct conversations, idempotent sending, cursor-based history, sync catch-up, recall, read receipts, pinning; group events generate system messages, and group send permissions are strictly validated.

**Groups (group)**: group creation, search, my groups, member management, invitations, join requests and approval, roles, mute and mute-all, announcements, disbanding, plus admin ban / unban.

**Gateway & Push (gateway)**: unified response envelope, JWT and session authentication, rate limiting, CORS, `/healthz`; the `/ws` WebSocket Hub handles handshake, heartbeats, session probing, and graceful shutdown; consumes message events from Kafka and pushes them, maintains the Redis connection registry and presence, and supports cross-node PushRPC.

**Real-time Chat Frontend (web/)**: login page, conversation list, message stream, input box, connection status bar; supports ticket-based reconnect, heartbeats, ACK resend, REST fallback, deduplication, gap filling, and read / pin sync; also includes a contacts page (`/contacts`) and group management UI (`/groups`, `GroupManageDrawer`).

**CLI (fim)**: `version`, `config check`, `health`, covering config validation and service health probing.



- IM services covering account authentication, direct and group chat, friend relationships, online push, and WebSocket real-time communication

| Service | Responsibility |
| --- | --- |
| user | User info, friend search and friend relationships |
| auth | Login authentication, sessions and authorization |
| conversation | Direct conversations, message send/receive, conversation list and pinning |
| group | Group chat, members, mutes and group search |
| file | File upload, download and secure access |
| log | Unified log collection and service |
| system | Admin backend and operational statistics |
| gateway | API gateway, WebSocket access and routing |





## Tech Stack

- Backend: go-zero, gorm, Redis, MySQL, Kafka, WSL2 (Ubuntu-26.04) native systemd deployment (no Docker)

  Frontend: Vue 3 / TypeScript, Element Plus, WebSocket, WebRTC



- Languages & frameworks: Go 1.26, go-zero (`rest` / `zrpc`), gorm, gorilla/websocket

Middleware: MySQL 8.4, Redis 8, Kafka (single-node KRaft), etcd

Auth & security: RS256 JWT, refresh token rotation, Redis session validation, one-time WS tickets, bcrypt

Reliability: transactional Outbox to Kafka, consumer-side local retry + exponential backoff + DLQ (`im.event.dlq`), dedup key written after success (at-least-once)

Frontend tooling: Vite, Pinia, Vue Router, axios, dayjs, ulid; tests with Vitest and Playwright; pnpm and Node 22

Toolchain: Python 3 (`scripts/ci.py` unified gate), GitHub Actions



## Quick Start



### Requirements

- WSL2 distro `Ubuntu-26.04` (systemd enabled)

Go 1.26 (backend build; cross-compile with `GOOS=linux`)

Node 22 + pnpm 10 (frontend)

Python 3 (CI gate scripts)



- Initialize and start middleware and services on WSL2

```bash
# Run inside WSL2 (--group core installs only mysql/redis/etcd; full adds kafka/minio/coturn)
bash deploy/wsl/setup.sh --group full

# Build and start fim-* systemd units in dependency order
bash deploy/wsl/start.sh --group full

# Check unit status, listening ports and gateway health
bash deploy/wsl/status.sh --group full

# On first use of the full group, pre-create Kafka topics (idempotent)
bash deploy/sql/kafka-topics.sh
```



- **Start the frontend**

- On Windows, start the dev server directly in the `web` directory, then open the browser:

```
cd D:\go_project\fim\web
pnpm dev
```

Open **http://localhost:5173**. `pnpm dev` starts the Vite dev server, which proxies `/api` and `/ws` requests to the running gateway.



-  CLI self-check

```powershell
go build -o bin\fim.exe .\cmd\fim
.\bin\fim.exe version
.\bin\fim.exe config check -f configs\gateway.yaml --service gateway
.\bin\fim.exe health --url http://127.0.0.1:8888 --timeout 3s
```



## Directory Layout

```text
.
├── app/         # auth / user / conversation / group / gateway service implementations
├── cmd/         # CLI entry (cmd/fim)
├── pkg/         # shared libraries (errno, jwtx, redisx, ratelimit, wsproto, imdto, outbox, kafka, lifecycle, safe, ...)
├── configs/     # service YAML configs (secrets and DSNs come from env vars) + defaults.example.yaml
├── deploy/      # WSL2 / systemd / SQL / load-test scripts
│   ├── wsl/     # setup.sh / start.sh / stop.sh / status.sh / lib.sh
│   ├── systemd/ # fim-*.service unit definitions
│   ├── sql/     # 00_schemas.sql, 10_auth.sql, 20_user.sql, 30_conversation.sql, 40_group.sql
│   ├── conf/    # etcd / Kafka / coturn configs
│   └── bench/   # m2load load-test tool and baseline records
├── web/         # fim-web frontend project (src / tests/unit / e2e)
├── build/       # build artifacts (gitignored, not committed)
├── docs/        # only docs/testing.md and docs/cli.md are tracked
├── logs/        # runtime logs (not committed; .gitkeep placeholder only)
├── scripts/     # repo maintenance scripts and CI gate (ci.py, gen_testing.py)
├── test/        # tests (unit / integration / e2e / regression)
└── README.md    # repository README
```

- Test strategy and test counts are sourced solely from [docs/testing.md](docs/testing.md).
- Other files under `docs/` and other root-level docs are gitignored, including future additions.
- Build outputs go to `build/` and runtime logs go to `logs/`; neither nor temporary files are tracked by Git.



## How to Run



- Service ports

| Component | Address | Notes |
| --- | --- | --- |
| gateway | `127.0.0.1:8888` | HTTP REST + WebSocket, accessed from Windows via localhost forwarding |
| gateway RPC | `127.0.0.1:9094` | Cross-node push (PushRPC) |
| auth | `127.0.0.1:9090` | zRPC |
| user | `127.0.0.1:9091` | zRPC |
| group | `127.0.0.1:9094` | zRPC |
| conversation | `127.0.0.1:9095` | zRPC |
| MySQL / Redis / etcd / Kafka | `3306` / `6379` / `2379` / `9092` | Running inside WSL2 |



- Test commands

```bash
# Regenerate test counts in docs/testing.md
python3 scripts/gen_testing.py

# Verify test counts match the actual test/ content (used by CI)
python3 scripts/gen_testing.py --check

# Layered tests (run by CI)
go test -tags=unit -count=1 ./test/unit/...
go test -tags=integration -p 1 -count=1 ./test/integration/...   # real MySQL cases need FIM_TEST_MYSQL_DSN; packages sharing the outbox table run serially
go test -tags=e2e -count=1 ./test/e2e/...

# CLI self-check
go run ./cmd/fim version
go run ./cmd/fim health --url http://127.0.0.1:8888

# Frontend typecheck, unit tests, build, bundle budget and E2E (or run python scripts/ci.py web)
cd web
pnpm typecheck
pnpm test:unit
pnpm build
pnpm check:budget
pnpm test:e2e
```



## Usage



- **CLI commands**

Entry point: `fim` (`cmd/fim`). Exit codes: `0` success, `1` execution failure, `2` usage error. Full docs in `docs/cli.md`.

| Command | Purpose | Example |
| --- | --- | --- |
| `fim version` | Print version / commit / build time | `.\bin\fim.exe version` |
| `fim config check` | Validate service config (`Load → ApplyEnv → Check`, no DB connection) | `.\bin\fim.exe config check -f configs\group.yaml --service group` |
| `fim health` | Probe `/healthz` | `.\bin\fim.exe health --url http://127.0.0.1:8888 --timeout 3s` |
| `fim help` | Print usage | `.\bin\fim.exe help` |



- **Frontend scripts (web/)**

| Command | Purpose |
| --- | --- |
| `pnpm dev` | Start dev server (5173, proxied to 8888) |
| `pnpm build` | Typecheck and build to `build/web` |
| `pnpm preview` | Preview the build output |
| `pnpm typecheck` | Typecheck only (no JS emitted) |
| `pnpm test:unit` | Vitest unit tests |
| `pnpm test:e2e` | Playwright end-to-end tests |
| `pnpm check:budget` | First-screen gzip bundle budget check |





## Deployment

The project uses **native systemd deployment on WSL2 (Ubuntu-26.04)**; no Dockerfile or docker-compose is provided. Windows only acts as the access/browser host.

- **Middleware & environment**: `deploy/wsl/setup.sh --group core|full` installs and initializes MySQL, Redis, etcd (core) plus Kafka, MinIO, coturn (full); service units live in `deploy/systemd/fim-*.service`.
- **Backend release**: `deploy/wsl/start.sh` cross-compiles `GOOS=linux GOARCH=amd64` binaries into `build/bin`, then runs `systemctl start` on each unit in dependency order (mysql → redis → etcd → user → auth → group → conversation → gateway; the full group adds kafka / minio / coturn).
- **Lifecycle**: `deploy/wsl/stop.sh --group full` stops units in reverse order; services shut down gracefully (background loops `cancel → wait → cleanup`; the gateway sends a WebSocket `server.reconnect` frame and waits for connections to drain).
- **Database**: schema scripts live in `deploy/sql/` (`00_schemas.sql`, `10_auth.sql`, `20_user.sql`, `30_conversation.sql`, `40_group.sql`, `50_file.sql`, `60_log_system.sql`); `90_demo_cheese_family.sql` is local demo data and not part of the deliverable.



- **Kafka**: after the first full-group startup, run `bash deploy/sql/kafka-topics.sh` to create all topics (including `im.event.dlq`).
- **Frontend release**: `cd web && pnpm build` outputs to `build/web/`, served by any static server; use `pnpm dev` (5173) or `pnpm preview` for development and integration.
- **Access & reverse proxy**: listens on `127.0.0.1` by default; Windows accesses it via WSL localhost forwarding. For production, adjust `AllowOrigins`, `Host` / `Port`, `JWT.PublicKeyPath` and other settings in `configs/gateway.yaml` to match your domain.
- **Benchmarks & baselines**: `deploy/bench/` holds the `m2load` load-test tool plus M1 / M2 stress baselines, security scans, and environment self-check reports.
- **Pre-deploy checks**: run `fim config check` to validate config and `fim health` to confirm the gateway is up; changes involving database migrations must be reviewed separately before execution.



## License

Apache License 2.0, see [LICENSE](LICENSE).
