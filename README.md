# Pequod Media Server

A free, open-source, self-hosted media server built from the ground up in Go — fast, self-contained, and compatible with existing Jellyfin clients.

## Why Pequod?

Pequod is a modern alternative to legacy media servers, combining a clean Go 1.26 backend, an embedded Svelte web UI, hardware-accelerated transcoding, Plex-style OAuth2/OIDC & invite onboarding, and a built-in Jellyfin 10.10+ compatibility API in a single binary.

## Features

- **Movies, TV Series, Collections & Playlists** — Supports both folder-based and loose single-file movie layouts plus full `Series → Season → Episode` hierarchies, collections, and user playlists.
- **Smart Playback & Adaptive HLS Transcoding** — Automatic Direct Play, Remux (stream copy), or Adaptive HLS transcoding via `ffmpeg` with resolution/bitrate scaling, audio track selection, and automatic idle session reaping.
- **Hardware Transcoding** — Configurable `vaapi`, `nvenc`, `qsv`, and `videotoolbox` acceleration with automatic software `libx264` fallback.
- **Subtitles** — External sidecar discovery (`.srt`, `.vtt`, `.ass`, `.ssa` with `.forced`, `.sdh`, `.default` tags), embedded subtitle extraction/conversion (`vtt`, `srt`, `ass`), and burn-in fallback for image-based subtitles (PGS/VobSub).
- **Rich Metadata & Local Image Caching** — Automatic [TMDB](https://www.themoviedb.org/) matching (graceful no-op if `TMDB_READ_TOKEN` is unset), local artwork indexing (`poster.*`, `backdrop.*`, `logo.*`, etc.), `ffmpeg` frame-thumbnail fallback, and on-demand resized image serving with ETags.
- **Live Directory Watching** — Recursive `fsnotify` filesystem watcher with debouncing, deleted-file/empty-container pruning, periodic fallback scans, and manual scan triggers.
- **Watch Progress & Discovery** — Resume positions, played/unplayed toggles, favorites, Continue Watching, Next Up, Recently Added, and cross-library search.
- **Plex-Style Onboarding & Access Control** — Local auth + Google, GitHub, Discord, and Generic OIDC; `invite_only` (default) or `approval_required` registration modes; granular user permissions (`allow_direct_play`, `allow_transcoding`, `allow_download`, `max_bitrate`) and per-user library ACLs.
- **Jellyfin 10.10+ API Compatibility (`/jellyfin`)** — Headless REST + WebSocket (`/jellyfin/socket`) compatibility layer secured by **strict, revocable Jellyfin App Passwords** (primary Pequod passwords are never accepted on `/jellyfin`).
- **Activity Logs & Playback Analytics** — Audit logging, per-user watch history, aggregated playback statistics, and live transcoding session monitoring.
- **Embedded Web UI** — Lightweight Svelte SPA embedded directly into the Go binary via `embed.FS`.

## Tech Stack

| Layer | Technology |
|---|---|
| Language | Go 1.26 |
| HTTP & WebSocket | [Echo v4](https://github.com/labstack/echo) + [gorilla/websocket](https://github.com/gorilla/websocket) |
| Database | SQLite ([go-sqlite3](https://github.com/mattn/go-sqlite3), WAL mode, 18-table schema) |
| Query Gen | [sqlc](https://sqlc.dev/) |
| Auth & OAuth2 | JWT ([golang-jwt](https://github.com/golang-jwt/jwt)) + bcrypt + `golang.org/x/oauth2` |
| Transcoding & Imaging | `ffmpeg` / `ffprobe` + `golang.org/x/image` |
| File Watching | [fsnotify](https://github.com/fsnotify/fsnotify) |
| Config | TOML ([BurntSushi/toml](https://github.com/BurntSushi/toml)) |
| Metadata | [TMDB API v3](https://developer.themoviedb.org/docs) |
| Web UI | Svelte 5 + Vite + `hls.js` |

## Getting Started

### Prerequisites

- Go 1.26+ with CGO enabled (C compiler required by `go-sqlite3`)
- Node.js 22+ & npm (for building the embedded `web/` UI)
- `ffmpeg` & `ffprobe` on `PATH`
- Optional: `sqlc` (`v1.31+`) for regenerating SQLite queries
- Optional: A [TMDB Read Access Token](https://developer.themoviedb.org/docs/getting-started) for online metadata & artwork

### Environment Variables

| Variable | Default | Description |
|---|---|---|
| `PEQUOD_DATA` | `/data` | Persistent directory for `config.toml`, `storage.db`, and default `cache/` (falls back to `PERSISTENT_DATA` if set) |
| `CACHE_DIR` | `<PEQUOD_DATA>/cache` | Override directory for cached images and HLS transcode segments |
| `TMDB_READ_TOKEN` | `""` | TMDB API v3 Read Access Token (scanning still works locally without it) |
| `PEQUOD_VERSION` | `0.2.0` | Reported server version |

### Configuration (`config.toml`)

On first run, Pequod creates `$PEQUOD_DATA/config.toml` with generated `server_id` and `secret_key` values. See [`configs/config.example.toml`](configs/config.example.toml) for all options:

- **Server**: `port` (`8080`), `server_name` (`"Pequod"`), `public_url`, `jellyfin_base_path` (`"/jellyfin"`), `registration_mode` (`"invite_only"` or `"approval_required"`), `scan_interval_minutes` (`60`).
- **Hardware Transcoding (`[transcoding]`)**:
  ```toml
  [transcoding]
  hw_accel = "none" # "none" | "vaapi" | "nvenc" | "qsv" | "videotoolbox"
  hw_device = "/dev/dri/renderD128"
  default_preset = "veryfast"
  idle_timeout_minutes = 10
  ```
  If hardware initialization fails, Pequod automatically falls back to software `libx264`.
- **OAuth2 / OIDC (`[oauth.google]`, `[oauth.github]`, `[oauth.discord]`, `[oauth.oidc]`)**:
  Enable any provider with `enabled = true`, `client_id`, `client_secret`, and optional `redirect_url` (defaults to `<public_url>/api/v1/auth/oauth/<provider>/callback`). Generic OIDC also uses `issuer_url` (discovered via `/.well-known/openid-configuration`) and `display_name`.

### Build & Run Locally

```sh
# Optional: regenerate sqlc database code
make sqlc

# Build Svelte SPA (web/dist) and Go binary (./pequod)
make build

# Run the server
PEQUOD_DATA=./data ./pequod
```

Or run the test suite:

```sh
make test
```

### Run with Docker

The multi-stage [`Dockerfile`](Dockerfile) builds the Svelte frontend (`node:22-alpine`), compiles the CGO Go binary (`golang:1.26-bookworm`), and packages a slim runtime image (`debian:bookworm-slim`) with `ffmpeg` and `ca-certificates`:

```sh
docker build -t pequod .
docker run -d \
  --name pequod \
  -p 8080:8080 \
  -v /path/to/pequod-data:/data \
  -v /path/to/media:/media:ro \
  -e PEQUOD_DATA=/data \
  -e TMDB_READ_TOKEN=your_token \
  pequod
```

Open `http://localhost:8080/` to complete the first-run setup wizard, create your admin account, and add your media libraries.

## Jellyfin Compatibility & App Passwords

Pequod exposes a Jellyfin 10.10+ compatible API under `jellyfin_base_path` (default `/jellyfin`), including WebSocket keepalive at `/jellyfin/socket`.

1. Sign in to the Pequod web UI and open **Account → Jellyfin App Passwords**.
2. Create a named app password (either auto-generated or custom) and copy it once.
3. Point your Jellyfin client (Jellyfin Web, Swiftfin, Findroid, Jellyfin Media Player, etc.) to `http://<host>:8080/jellyfin` and sign in with your Pequod username and the **App Password**.

> **Security Note:** Primary Pequod account passwords are never accepted by `/jellyfin/Users/AuthenticateByName`. Revoking an app password immediately invalidates all Jellyfin sessions issued under it.

## Native API Overview (`/api/v1`)

| Group | Key Endpoints |
|---|---|
| **Wizard & Server** | `GET /api/v1/server/info`, `GET /api/v1/server/folders`, `POST /api/v1/wizard/setup`, `POST /api/v1/wizard/finish` |
| **Auth & OAuth** | `POST /api/v1/auth/login`, `POST /api/v1/auth/refresh`, `POST /api/v1/auth/logout`, `POST /api/v1/auth/register`, `GET /api/v1/auth/invites/:token`, `GET /api/v1/auth/oauth/providers`, `GET /api/v1/auth/oauth/:provider/start`, `GET /api/v1/auth/oauth/:provider/callback` |
| **Current User** | `GET/PATCH /api/v1/users/me`, `POST /api/v1/users/me/password`, `GET/DELETE /api/v1/users/me/oauth/:provider`, `GET/POST/DELETE /api/v1/users/me/jellyfin-passwords`, `GET/DELETE /api/v1/users/me/sessions`, `GET /api/v1/users/me/history` |
| **Admin** | `GET/POST/PATCH/DELETE /api/v1/admin/users`, `PUT /api/v1/admin/users/:id/libraries`, `POST /api/v1/admin/users/:id/approve`, `GET/POST/DELETE /api/v1/admin/invites`, `GET /api/v1/admin/activity`, `GET /api/v1/admin/stats`, `GET/DELETE /api/v1/admin/streaming/sessions` |
| **Libraries & Items** | `GET/POST/PATCH/DELETE /api/v1/libraries`, `POST /api/v1/libraries/:id/scan`, `GET /api/v1/items`, `GET /api/v1/items/:id`, `GET /api/v1/items/:id/children`, `GET /api/v1/items/continue-watching`, `GET /api/v1/items/next-up`, `GET /api/v1/items/latest`, `GET /api/v1/search` |
| **User State & Lists** | `PUT /api/v1/items/:id/progress`, `POST/DELETE /api/v1/items/:id/played`, `POST/DELETE /api/v1/items/:id/favorite`, `GET/POST/DELETE /api/v1/collections`, `GET/POST/DELETE /api/v1/playlists` |
| **Streaming & Media** | `POST /api/v1/media/:id/playback`, `GET /api/v1/media/:id/streams/:sessionId/master.m3u8`, `GET /api/v1/media/:id/streams/:sessionId/:segment/stream.ts`, `DELETE /api/v1/media/streams/:sessionId`, `GET /api/v1/media/:id/direct/:fileName`, `GET /api/v1/media/:id/subtitles/:streamSpec`, `GET /api/v1/media/:id/images/:type` |

## Architecture

```text
cmd/server/main.go               Entrypoint, SQLite init, service DAG, signal-safe shutdown
internal/config/                 TOML configuration, env resolution (PEQUOD_DATA), defaults
internal/domain/                 Core domain models, 32-char hex UUIDs, typed errors
internal/repository/sqlite/      18-table SQLite schema, sqlc queries, dynamic ItemFilter query builder
internal/services/               Auth, OAuth2/OIDC, Users, Activity, Server, Image, Scanner, Watcher, Library, Media
internal/middleware/             JWT Bearer/stream auth & Jellyfin MediaBrowser token middleware
internal/handlers/               Native /api/v1/* Echo handlers
internal/handlers/jellyfin/      Jellyfin 10.10+ REST & WebSocket compatibility handlers
internal/server/                 Echo server wiring, CORS, /api/v1 + /jellyfin + embedded SPA fallback
pkg/content/                     Filename parsers & TMDB v3 client
pkg/transcoder/                  ffprobe, ffmpeg HLS/Remux/HW-accel, subtitle conversion, thumbnails
web/                             Embedded Svelte 5 SPA (dist embedded via web/embed.go)
```

## Roadmap

- [x] JWT auth with access/refresh tokens & session tracking
- [x] OAuth2 / OIDC login & account linking (Google, GitHub, Discord, Generic OIDC)
- [x] Invite-only & administrator approval onboarding modes
- [x] Admin user creation via setup wizard & secondary users with granular permissions
- [x] Per-user library access control (ACLs)
- [x] Adaptive HLS transcoding, Direct Play, Remux & configurable HW acceleration with software fallback
- [x] Library scanning (movies & `Series → Season → Episode` TV hierarchy) with pruning
- [x] Live directory change detection (`fsnotify` recursive watcher + periodic fallback)
- [x] TMDB metadata matching, local artwork indexing, disk image cache/resizing & video frame thumbnails
- [x] Subtitle support (sidecar discovery, embedded extraction/conversion, PGS/VobSub burn-in)
- [x] Watch progress/resume, favorites, Continue Watching, Next Up, Collections & Playlists
- [x] Activity logging & playback analytics
- [x] Jellyfin 10.10+ API + WebSocket compatibility with strict Jellyfin App Passwords
- [x] Embedded Svelte web UI & multi-stage Docker packaging

## Contributing

Bug reports and feature requests are welcome via [GitHub Issues](../../issues) — templates are provided for both.

## Security

Please do not open public issues for security vulnerabilities. See [SECURITY.md](SECURITY.md) for how to report issues privately and our disclosure policy.

## License

[GPL-3.0](LICENSE)
