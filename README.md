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

## Features

- **Federation (ActivityPub)**: follow / unfollow local and remote accounts (Mastodon, Pleroma/Akkoma, Misskey, GoToSocial, …), auto-accepted incoming follows, signed delivery with retry queue, shared inbox, incoming `Create` / `Update` / `Delete` / `Like` / `Announce` / `Undo` / `Accept` / `Reject`.
- **Timelines**: Following (home), Local, Federated — with "Load more" pagination.
- **Notes**: visibility `public` / `unlisted` / `followers`, content warnings, replies (also to remote notes), `@user@domain` mentions (linked + delivered), auto-linked URLs, delete (federated as `Delete`/`Tombstone`).
- **Interactions**: like and boost (with counts), thread view (ancestors + replies).
- **Notifications**: follow, like, boost, mention, reply — with unread badge.
- **Profiles**: follower / following counts and lists, "follows you", profile editing (display name, bio; sent as `Update`).

Not yet implemented (later phases): media attachments, direct messages, Mastodon client API compatibility, blocks / mutes / reports, hashtags & search, polls, emoji reactions, admin/moderation tools, relays, locked accounts.

## Web routes

| Path | Page |
| :--- | :--- |
| `/` | Timelines (Following / Local / Federated) + composer |
| `/login/` | Sign in / create account (`?next=` supported) |
| `/search/` | Find accounts: `@user` (local) or `@user@domain` (any fediverse server) |
| `/notifications/` | Notifications |
| `/settings/` | Edit profile, theme |
| `/@{username}`, `/@{user}@{domain}` | Profile with follow button, notes, followers / following |
| `/@{username}/{id}`, `/notes/?uri=…` | Thread view (local or remote note) |

The Astro build is fully static (`web/dist`). The Go server serves it and maps the dynamic routes above to `profile/index.html` / `note/index.html`. Hashed assets under `/_astro/` are sent with `Cache-Control: immutable`.

## API & ActivityPub Endpoints

- `GET /healthz` — MariaDB & Redis readiness check
- `GET /metrics` — Prometheus metrics (`komunikasi_http_requests_total`, Go & process collectors)
- `GET /api/v1/instance` — domain, version, registration status
- Auth: `POST /api/v1/auth/register`, `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`, `GET /api/v1/auth/me`, `PATCH /api/v1/auth/me` (`display_name`, `bio`)
- Timelines: `GET /api/v1/timelines/home`, `GET /api/v1/timelines/public?local=1|0` (`before=<sort_at>`, `limit=`)
- Notes: `POST /api/v1/posts` (`content`, `visibility`, `content_warning`, `in_reply_to` URI), `GET /api/v1/posts/{id}`, `DELETE /api/v1/posts/{id}`, `GET /api/v1/statuses?uri=|id=` (status + thread)
- Interactions: `POST|DELETE /api/v1/statuses/like?uri=`, `POST|DELETE /api/v1/statuses/boost?uri=`
- Accounts: `GET /api/v1/accounts/lookup?acct=` (profile, relationship, notes), `GET /api/v1/accounts/followers?acct=`, `GET /api/v1/accounts/following?acct=`, `POST|DELETE /api/v1/follows?acct=`
- Notifications: `GET /api/v1/notifications?before_id=`, `GET /api/v1/notifications/unread`, `POST /api/v1/notifications/read`
- Discovery: `GET /.well-known/webfinger`, `GET /.well-known/nodeinfo`, `GET /nodeinfo/2.1`
- ActivityPub: `GET /users/{username}` (Person; browsers are redirected to `/@username`), `/outbox`, `/followers`, `/following`, `POST /users/{username}/inbox`, `POST /inbox` (shared), `GET /users/{username}/posts/{postId}`, `GET /notes/{id}` (with `Accept: application/activity+json`)

### Federation notes

- Incoming activities must carry a valid HTTP Signature (`rsa-sha256`/`hs2019`, `Digest` required, ±12 h clock skew); the key is refetched once on failure to handle key rotation. Activities whose actor differs from the signer are rejected.
- Outgoing requests are HTTPS-only, refuse private/loopback addresses (SSRF guard), are size/time limited and signed with the acting user's RSA key. Servers with *authorized fetch* (e.g. mastodon.social) verify signatures by fetching `https://APP_DOMAIN/users/{username}`, so federation with them only works when the node is publicly reachable at `APP_DOMAIN`.
- Deliveries are queued in MariaDB (`deliveries`) and retried with backoff (1 m → 24 h); permanent 4xx responses are dropped.
- Remote HTML is converted to plain text and remote avatars are not loaded.
- Schema changes are versioned migrations in `internal/infrastructure/db/migrations/`, applied once at startup (`schema_migrations`).
- `FEDERATION_DEV_INSECURE=true` lets two local nodes federate (private IPs, self-signed TLS). It is refused when `APP_ENV=production`.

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
