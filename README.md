# Personal Memory

A personal "external memory". Milestone 1 is the capture pipeline:

```
iPhone Share Sheet -> Share Extension -> Go API -> PostgreSQL + file store -> React web app
```

Every capture keeps the original text, URL and files exactly as received. Files are stored once per unique content (SHA-256), but every capture that referenced them is kept.

## Layout

```
cmd/api/                 entry point: config, wiring, HTTP server, graceful shutdown
internal/config/         environment variables
internal/database/       pgx pool and embedded SQL migrations (golang-migrate)
internal/blob/           content-addressed file store on the local filesystem
internal/capture/        capture domain: model, validation, Postgres repository, search, HTTP handlers
internal/extraction/     text extractors (text, PDF, Office) and the background worker
internal/httpx/          JSON helpers and middleware (auth, request log, panic recovery)
web/                     React + TypeScript (Vite) web app
ios/                     iOS host app + Share Extension (XcodeGen project spec)
docs/DECISIONS.md        why things are built this way, alternatives, known gaps
```

## Run locally (Windows PowerShell)

Requirements: Go 1.27+, Docker, Node 22+.

```powershell
docker compose up -d

$bytes = New-Object byte[] 32
[Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
$env:PM_API_TOKEN = ([BitConverter]::ToString($bytes) -replace '-', '')
$env:PM_API_TOKEN

go run ./cmd/api
```

In a second terminal:

```powershell
cd web
npm install
npm run dev
```

Open http://localhost:5173 and paste the token.

## Run as a home server (one process, phone access through Tailscale)

The API can serve the built web app itself, so the server runs one process on one port.

```powershell
cd web
npm ci
npm run build
cd ..

$env:PM_API_TOKEN = "<your token>"
$env:PM_WEB_DIR = "web/dist"
go run ./cmd/api
```

Open http://localhost:8080. Then publish it privately to your own devices:

```powershell
tailscale serve --bg 8080
tailscale serve status
```

On the iPhone, install Tailscale, sign in with the same account and open the `https://<machine>.<tailnet>.ts.net` address that `tailscale serve status` shows. The API keeps listening on `127.0.0.1` only. Tailscale forwards to it, so no firewall rule or port forwarding is needed.

### Configuration

| Variable | Default | Purpose |
|---|---|---|
| `PM_API_TOKEN` | required, 32+ chars | Bearer token for every `/api/*` request |
| `PM_HTTP_ADDR` | `127.0.0.1:8080` | Listen address. Use `0.0.0.0:8080` so a phone on the same network can connect |
| `PM_DATABASE_URL` | `postgres://memory:memory@localhost:5433/memory?sslmode=disable` | PostgreSQL connection |
| `PM_STORAGE_DIR` | `./data` | Where original files are stored |
| `PM_MAX_UPLOAD_MB` | `200` | Maximum request and file size |
| `PM_WEB_DIR` | empty | Folder with the built web app (`web/dist`). When set, the API serves it at `/` |

Migrations run automatically when the API starts.

## API

All `/api/*` routes need `Authorization: Bearer <PM_API_TOKEN>`.

| Method and path | Purpose |
|---|---|
| `GET /health` | Liveness and database check, no auth |
| `POST /api/captures` | Create a capture (`multipart/form-data`) |
| `GET /api/captures?limit=50&before=<id>` | Newest first, keyset pagination |
| `GET /api/captures/{id}` | One capture |
| `GET /api/files/{id}/content` | Original file bytes |
| `GET /api/search?q=<words>` | Full-text search over capture text, URLs and text extracted from files |

Search uses PostgreSQL full-text search with English stemming (`coupons` finds `coupon`). It supports `"exact phrase"`, `or` and `-exclude`. Queries of 3 or more characters also match as a substring anywhere (`SAVE` finds `SAVE20`). Whole-word matches rank first. Each result has a `snippet` with matches wrapped in U+E000 / U+E001 and `matched_file` when the match was inside a file.

After a file is saved, a background worker extracts its text: plain text, PDFs with a text layer, and DOCX/XLSX/PPTX. Each file shows `extraction_status`: `pending`, `succeeded`, `empty` (no text found, for example a scanned PDF), `failed` or `unsupported` (images, until OCR exists).

`POST /api/captures` fields, all optional, but at least one of `text`, `url`, `file` is required:

| Field | Notes |
|---|---|
| `text` | Any UTF-8 text, up to 1 MiB, stored exactly as sent |
| `url` | Absolute `http` or `https` URL |
| `file` | Repeat for several files, up to 20. JPEG, PNG, GIF, WebP, HEIC/HEIF, PDF, plain text, DOCX/XLSX/PPTX |
| `source` | `ios_share`, `web` or `api` (default) |
| `captured_at` | RFC 3339 time the user shared it on the device. Defaults to the time the server received it |

Send an `Idempotency-Key` header to make retries safe: the same key returns the first capture with `200` instead of creating a new one (`201`).

```powershell
curl.exe -H "Authorization: Bearer $env:PM_API_TOKEN" -H "Idempotency-Key: demo-1" `
  -F "text=CRED code SAVE20" -F "file=@receipt.pdf" http://127.0.0.1:8080/api/captures
```

## Tests

Unit tests run anywhere. The capture tests need a real PostgreSQL database and skip without one.

```powershell
docker compose exec postgres createdb -U memory memory_test
$env:PM_TEST_DATABASE_URL = "postgres://memory:memory@localhost:5433/memory_test?sslmode=disable"
go test ./...

cd web
npm run build
```

## iOS app and Share Extension

Needs a Mac with Xcode. The Xcode project is generated from `ios/project.yml`.

1. `brew install xcodegen`
2. In `ios/project.yml`, change `com.example.personalmemory` to a bundle ID prefix you own (keep `SHARED_KEYCHAIN_GROUP` matching it).
3. `cd ios && DEVELOPMENT_TEAM=<your 10-character team ID> xcodegen generate && open PersonalMemory.xcodeproj`. Without a team ID, signing fails and the shared Keychain does not work.
4. Run the `PersonalMemory` scheme on your iPhone.
5. In the app, enter the server URL (for example `http://192.168.1.10:8080`) and the API token, then tap **Save** and **Test connection**.
6. In any app, tap Share and choose **Save to Memory**.

The phone must reach the API. On a home network, start the API with `PM_HTTP_ADDR=0.0.0.0:8080` and allow port 8080 in the firewall. Outside the local network, put the API behind HTTPS (for example Tailscale) before you use it.
