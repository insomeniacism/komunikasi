# komunikasi

Lightweight microblogging + ActivityPub engine built with **Go**, **Astro**, and **Clean Architecture** (inspired by [`thirapi/komunikasi-archived`](https://github.com/thirapi/komunikasi-archived)), engineered for low-footprint VPS / container deployments (**MariaDB 11.8 + Redis 8.0 + Prometheus `/metrics`**).

## Clean Architecture Layers

Dependencies strictly point **inward**:

```text
internal/infrastructure  (MariaDB, Redis, bcrypt, RSA-2048, env config)
        │
        ▼
internal/adapters        (HTTP controllers, ActivityPub JSON-LD presenter, Prometheus middleware)
        │
        ▼
internal/application     (Repository/Service interfaces & UseCases: auth, timeline, posts)
        │
        ▼
internal/entities        (Domain models & sentinel errors — zero external imports)
```

| Ring | `komunikasi-archived` (Next.js) | `komunikasi` (Go + Astro) |
| :--- | :--- | :--- |
| Entities | `src/lib/entities/*` | `internal/entities/{models,errors}` |
| Application | `src/lib/application/{repositories,services,use-cases}` | `internal/application/{repositories,services,usecases}` |
| Adapters | `src/lib/interface-adapters/controllers` | `internal/adapters/{http,presenter}` |
| Infrastructure | `src/lib/infrastructure/{drizzle,cache,repositories}` | `internal/infrastructure/{db,cache,repositories,security,config}` |
| Frontend | Next.js App Router | Static **Astro** (`web/`) |

## API & ActivityPub Endpoints

- `GET /healthz` — MariaDB & Redis readiness check
- `GET /metrics` — Prometheus metrics (`komunikasi_http_requests_total`, Go & process collectors)
- `POST /api/v1/auth/register`, `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`, `GET /api/v1/auth/me`
- `GET /api/v1/timeline`, `POST /api/v1/posts`, `GET /api/v1/posts/{id}`, `GET /api/v1/users/{username}/posts`
- `GET /.well-known/webfinger`, `GET /users/{username}`, `GET /users/{username}/outbox`, `POST /users/{username}/inbox`, `GET /users/{username}/posts/{postId}`

## Local Development

```bash
cp .env.example .env
go test ./...
go run ./cmd/server

# Astro frontend dev (in another terminal)
pnpm --dir web install
pnpm --dir web dev
```

## Build & Deploy to Altare Linux (`amd64`)

```bash
make build-web
make build-linux
```

Deployment templates for `supervisord` + Nginx Virtual Host are included in `deploy/`.
