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
internal/entities        (Domain models & sentinel errors, zero external imports)
```

| Ring | `komunikasi-archived` (Next.js) | `komunikasi` (Go + Astro) |
| :--- | :--- | :--- |
| Entities | `src/lib/entities/*` | `internal/entities/{models,errors}` |
| Application | `src/lib/application/{repositories,services,use-cases}` | `internal/application/{repositories,services,usecases}` |
| Adapters | `src/lib/interface-adapters/controllers` | `internal/adapters/{http,presenter}` |
| Infrastructure | `src/lib/infrastructure/{drizzle,cache,repositories}` | `internal/infrastructure/{db,cache,repositories,security,config}` |
| Frontend | Next.js App Router | Static **Astro** (`web/`) |

## Features

- **Federation (ActivityPub)**: follow / unfollow local and remote accounts (Mastodon, Pleroma/Akkoma, Misskey, GoToSocial, …), signed delivery with retry queue, shared inbox, incoming `Create` / `Update` / `Delete` / `Like` / `EmojiReact` / `Announce` / `Undo` / `Accept` / `Reject` / `Block` / `Flag`.
- **Timelines**: Following (home), Local, Federated, hashtags and direct messages, with "Load more" pagination.
- **Notes**: visibility `public` / `unlisted` / `followers` / `direct`, content warnings, replies (also to remote notes), `@user@domain` mentions, `#hashtags`, up to 4 images with alt text and a sensitive flag, polls (2–4 options, single or multiple choice), edit with version history (federated as `Update`), delete (federated as `Delete`/`Tombstone`).
- **Interactions**: like, boost, emoji reactions (Pleroma `EmojiReact`, Misskey reactions accepted), poll votes, thread view, bookmarks, pinning up to 5 notes on your profile (federated `featured` collection).
- **Accounts**: avatars, locked accounts with follow requests, block (federated), mute, report (optionally forwarded to the remote server as `Flag`).
- **Search**: accounts (`@user@domain` via WebFinger), notes, hashtags, note URLs; trending hashtags.
- **Notifications**: follow, follow request, like, boost, reaction, mention, reply, with unread badge.
- **Moderation**: roles (user / moderator / admin), report queue, suspend accounts, delete notes, domain blocks (incl. subdomains), relays, instance actor (`/actor`).
- **Mastodon client API + OAuth 2.0**: use apps such as Tusky, Ivory, Elk, Phanpy or Mona (see below).

## Web routes

| Path | Page |
| :--- | :--- |
| `/` | Timelines (Following / Local / Federated) + composer (images, poll, CW, visibility) |
| `/login/` | Sign in / create account (`?next=` supported) |
| `/search/` | Accounts, notes and hashtags (`@user@domain`, `#tag`, text or a note URL) |
| `/tags/?tag=…` | Hashtag timeline |
| `/messages/` | Direct messages |
| `/bookmarks/` | Saved notes |
| `/notifications/` | Notifications and follow requests |
| `/settings/` | Profile, avatar, locked account, blocked and muted accounts |
| `/admin/` | Moderation (staff only): reports, users, domain blocks, relays |
| `/@{username}`, `/@{user}@{domain}` | Profile with follow / message / mute / block / report |
| `/@{username}/{id}`, `/notes/?uri=…` | Thread view (local or remote note) |

The Astro build is fully static (`web/dist`). The Go server serves it and maps the dynamic routes above to `profile/index.html` / `note/index.html`. Hashed assets under `/_astro/` are sent with `Cache-Control: immutable`.

## Mastodon apps

Clients that speak the Mastodon API can sign in with OAuth 2.0 (authorization code with optional PKCE, `urn:ietf:wg:oauth:2.0:oob`, client credentials; tokens are stored hashed and scope-checked: `read` tokens cannot write). Implemented: apps, `verify_credentials` / `update_credentials`, accounts (lookup, statuses, followers, following, relationships, follow / unfollow / block / mute), home / public / hashtag timelines with `max_id` / `min_id` pagination and `Link` headers, statuses (post with media / poll / CW / visibility, context, delete, favourite, reblog), polls, notifications, media (`/api/v1/media`, `/api/v2/media`), `/api/v2/search`, follow requests, blocks, mutes, reports, trends, instance v1/v2 and Pleroma emoji reactions. Lists, filters, bookmarks and streaming are not implemented (their endpoints answer empty lists, so apps keep working; they refresh by polling).

Paths shared by both APIs (e.g. `/api/v1/timelines/home`) answer in the Mastodon format unless the request carries `X-Komunikasi-Client` (sent by the bundled web app). CORS is open for bearer-token requests (no credentials), so browser apps like Elk and Phanpy work.

## Administration

The first account created on a fresh server becomes **admin**. Roles can also be set from the shell:

```bash
komunikasi-server admin role <username> <user|moderator|admin>
komunikasi-server admin unsuspend <username>
```

(with the same environment as the service, e.g. `set -a; source /etc/komunikasi/.env; set +a` first). Moderators handle reports, suspend users and delete notes; admins also manage roles, domain blocks and relays.

## API & ActivityPub Endpoints

- `GET /healthz`: MariaDB & Redis readiness check
- `GET /metrics`: Prometheus metrics (`komunikasi_http_requests_total`, Go & process collectors)
- `GET /api/v1/instance`: domain, version, registration status (plus Mastodon instance fields)
- Auth: `POST /api/v1/auth/register`, `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`, `GET /api/v1/auth/me`, `PATCH /api/v1/auth/me` (`display_name`, `bio`, `locked`), `POST /api/v1/auth/me/avatar` (multipart `file`)
- Timelines: `GET /api/v1/timelines/home`, `GET /api/v1/timelines/public?local=1|0`, `GET /api/v1/timelines/tag?tag=`, `GET /api/v1/timelines/direct` (`before=<sort_at>`, `limit=`)
- Notes: `POST /api/v1/posts` (`content`, `visibility`, `content_warning`, `in_reply_to` URI, `media_ids`, `sensitive`, `poll`), `GET /api/v1/posts/{id}`, `DELETE /api/v1/posts/{id}`, `GET /api/v1/statuses?uri=|id=` (status + thread)
- Media: `POST /api/v1/media` (multipart `file`, `description`), `PUT /api/v1/media/{id}` (`description`), `GET /media/{file}`
- Interactions: `POST|DELETE /api/v1/statuses/like?uri=`, `POST|DELETE /api/v1/statuses/boost?uri=`, `POST|DELETE /api/v1/statuses/react?uri=&emoji=`, `POST /api/v1/statuses/vote?uri=` (`choices`)
- Accounts: `GET /api/v1/accounts/lookup?acct=`, `GET /api/v1/accounts/followers?acct=`, `GET /api/v1/accounts/following?acct=`, `POST|DELETE /api/v1/follows?acct=`, `GET|POST|DELETE /api/v1/blocks`, `GET|POST|DELETE /api/v1/mutes`, `GET /api/v1/follow_requests`, `POST /api/v1/follow_requests/authorize|reject?acct=`, `POST /api/v1/reports` (`acct`, `statuses`, `comment`, `forward`)
- Search: `GET /api/v1/search?q=`, `GET /api/v1/tags/trending`
- Notifications: `GET /api/v1/notifications?before_id=`, `GET /api/v1/notifications/unread`, `POST /api/v1/notifications/read`
- Moderation: `GET /api/v1/admin/reports`, `POST /api/v1/admin/reports/{id}/resolve`, `GET /api/v1/admin/users`, `POST|DELETE /api/v1/admin/users/{username}/suspend`, `PUT /api/v1/admin/users/{username}/role`, `DELETE /api/v1/admin/statuses?uri=`, `GET|POST|DELETE /api/v1/admin/domain_blocks`, `GET|POST|DELETE /api/v1/admin/relays`
- OAuth: `POST /api/v1/apps`, `GET /oauth/authorize`, `POST /oauth/token`, `POST /oauth/revoke`, `GET /.well-known/oauth-authorization-server`
- Discovery: `GET /.well-known/webfinger`, `GET /.well-known/nodeinfo`, `GET /nodeinfo/2.1`
- ActivityPub: `GET /users/{username}` (Person; browsers are redirected to `/@username`), `/outbox`, `/followers`, `/following`, `POST /users/{username}/inbox`, `POST /inbox` (shared), `GET /actor` + `POST /actor/inbox` (instance actor), `GET /users/{username}/posts/{postId}`, `GET /notes/{id}` (with `Accept: application/activity+json`)

### Federation notes

- Incoming activities must carry a valid HTTP Signature (`rsa-sha256`/`hs2019`, `Digest` required, ±12 h clock skew); the key is refetched once on failure to handle key rotation. Activities whose actor differs from the signer are rejected.
- Outgoing requests are HTTPS-only, refuse private/loopback addresses (SSRF guard), are size/time limited and signed with the acting user's RSA key. Servers with *authorized fetch* (e.g. mastodon.social) verify signatures by fetching `https://APP_DOMAIN/users/{username}`, so federation with them only works when the node is publicly reachable at `APP_DOMAIN`.
- Deliveries are queued in MariaDB (`deliveries`) and retried with backoff (1 m → 24 h); permanent 4xx responses are dropped.
- Remote HTML is converted to plain text. Uploaded images are re-encoded (EXIF/GPS removed) and served from `MEDIA_DIR` (nginx serves `/media/` from disk in production).
- Blocked domains are dropped before their signing key is fetched; blocking a domain removes its follows, notes and interactions stored here.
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
/opt/komunikasi/media/                   # uploads (MEDIA_DIR), writable by the service user
/etc/komunikasi/.env                     # from .env.example (WEB_DIST_DIR=/opt/komunikasi/web/dist, APP_ENV=production)
/usr/local/bin/run-komunikasi.sh         # deploy/run-komunikasi.sh
/etc/supervisor/conf.d/komunikasi.conf   # deploy/supervisord-komunikasi.conf
/etc/nginx/sites-available/komunikasi    # deploy/nginx-komunikasi.conf
```
