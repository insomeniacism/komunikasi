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

## Web routes

| Path | Page |
| :--- | :--- |
| `/` | Home timeline (public / my notes) + composer |
| `/login/` | Sign in / create account (`?next=` supported) |
| `/search/` | Find accounts: `@user` (local) or `@user@domain` (any fediverse server) |
| `/@{username}` | Profile |
| `/@{user}@{domain}` | Remote profile + recent public notes (signed-in users) |
| `/@{username}/{id}`, `/notes/{id}` | Single note |

The Astro build is fully static (`web/dist`, ~100 KB, ~10 KB JS). The Go server serves it and maps the dynamic routes above to `profile/index.html` / `note/index.html`. Hashed assets under `/_astro/` are sent with `Cache-Control: immutable`.

## API & ActivityPub Endpoints

- `GET /healthz` — MariaDB & Redis readiness check
- `GET /metrics` — Prometheus metrics (`komunikasi_http_requests_total`, Go & process collectors)
- `GET /api/v1/instance` — domain, version, registration status
- `GET /api/v1/lookup?acct=user@domain` — resolve a remote account via WebFinger and fetch its actor + recent outbox notes (auth required; cached 10 min in Redis)
- `POST /api/v1/auth/register`, `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`, `GET /api/v1/auth/me`
- `GET /api/v1/timeline`, `POST /api/v1/posts`, `GET /api/v1/posts/{id}`, `GET /api/v1/users/{username}/posts`
- `GET /.well-known/webfinger`, `GET /.well-known/nodeinfo`, `GET /nodeinfo/2.1`
- `GET /users/{username}` (Person; browsers are redirected to `/@username`), `GET /users/{username}/outbox` (`Create` activities), `GET /users/{username}/followers`, `GET /users/{username}/following`, `POST /users/{username}/inbox`, `GET /users/{username}/posts/{postId}`, `GET /notes/{id}` (with `Accept: application/activity+json`)

### Remote lookup

Outgoing requests are HTTPS-only, refuse private/loopback addresses (SSRF guard), are size/time limited, and are signed with the requesting user's RSA key (HTTP Signatures, `rsa-sha256`). Servers with *authorized fetch* (e.g. mastodon.social) verify that signature by fetching `https://APP_DOMAIN/users/{username}`, so lookups to them only work when the node is publicly reachable at `APP_DOMAIN`. Remote HTML is converted to plain text and remote avatars are not loaded.

Visibility: `public` (timeline + profile), `unlisted` (profile/permalink only), `followers` (only visible to the author until follower delivery is implemented).

## Local Development

```bash
cp .env.example .env
set -a; source .env; set +a
go test ./...
pnpm --dir web install && pnpm --dir web build   # build the UI once
go run ./cmd/server                             # http://127.0.0.1:8083
```

## Build & Deploy (Linux `amd64`)

```bash
make package   # builds web + binary → bin/komunikasi-<version>-linux-amd64.tar.gz
```

Server layout expected by the templates in `deploy/`:

```text
/opt/komunikasi/komunikasi-server        # bin/komunikasi-linux-amd64
/opt/komunikasi/web/dist/                # web/dist
/etc/komunikasi/.env                     # from .env.example (WEB_DIST_DIR=/opt/komunikasi/web/dist, APP_ENV=production)
/usr/local/bin/run-komunikasi.sh         # deploy/run-komunikasi.sh
/etc/supervisor/conf.d/komunikasi.conf   # deploy/supervisord-komunikasi.conf
/etc/nginx/sites-available/komunikasi    # deploy/nginx-komunikasi.conf
```
