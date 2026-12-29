# Decisions — milestone 1

This file explains what was built, why it was built this way, and what the alternatives were. Use it for the review session.

## What milestone 1 includes

- Go API: create, list and get captures, and download original files.
- PostgreSQL schema with migrations.
- A content-addressed file store on the local filesystem.
- A React web app: token login, quick-capture form, list with image previews, open and download.
- iOS host app and Share Extension source (not compiled yet, see "Known gaps").
- Unit tests, integration tests against a real PostgreSQL, and one browser end-to-end run.

Not included on purpose: AI extraction, search, embeddings, background jobs, edit or delete, corrections, relationships, integrations.

## Decisions

### D1. Modular monolith, packages by domain

One binary (`cmd/api`). Code is grouped by what it is about (`internal/capture`), not by technical layer (`handlers/`, `models/`).

- Alternative: layer packages (`internal/handlers`, `internal/repositories`). This spreads one feature over many folders and creates import cycles in Go.
- Revisit when a second domain appears (for example `extraction`): it gets its own package next to `capture`.

### D2. Standard library router (`net/http.ServeMux`)

Your choice. Since Go 1.22, `ServeMux` matches methods and path parameters (`GET /api/captures/{id}`). Middleware is plain functions that wrap an `http.Handler`.

- Alternative: chi. It gives route groups and ready-made middleware. Migration is cheap because chi uses the same `http.Handler` interface.

### D3. pgx with hand-written SQL, no sqlc yet

There are fewer than 10 queries. They live in `internal/capture/repository.go`.

- Alternative: sqlc generates type-safe Go from SQL files. It becomes worth it when queries grow and a typo in a column name starts to cost time.
- Alternative: an ORM (GORM). Rejected: hides SQL, which is the part you want control over for provenance and audit history.

### D4. golang-migrate, migrations embedded, applied at startup

Migrations are `.sql` files compiled into the binary with `//go:embed`. The API applies them when it starts.

- Alternative: run the `migrate` CLI as a separate deploy step. Better when several API instances start at the same time. Not a problem for one personal server.

### D5. Data model: `captures`, `capture_files`, `blobs`

```
captures       one row per share action (text, url, source, captured_at, received_at)
capture_files  the files that came with that share, in order
blobs          one row per unique file content, keyed by SHA-256
```

- One share can contain several photos, or a URL plus a page title, so a capture has 0..N files.
- The same PDF shared twice gives two captures and one blob. Exact duplicates are detected for free, and no capture is lost or merged. This is principle 3.6 at the byte level. Recognizing the same booking across different files is a later, separate feature.
- The three memory categories (information, experience, state) are not tables. They will come from extraction later and point back to captures as evidence.
- Captures are never updated or deleted in milestone 1. This keeps the originals intact (principle 3.4). Corrections (principle 3.7) will be new rows that point to the original, not updates.

### D6. UUIDv7 IDs generated in Go

UUIDv7 starts with a timestamp, so new IDs sort after old ones. The list endpoint sorts and paginates by `id` alone (`WHERE id < $before ORDER BY id DESC`).

- Alternative: `bigserial`. Leaks counts and needs a database round trip to know the ID.
- Alternative: UUIDv4. Random, so it needs a second column to sort by.
- PostgreSQL 18 has `uuidv7()` built in, but only PostgreSQL 16 is available here (see D14).

### D7. Two timestamps for provenance

- `captured_at`: when you shared it, sent by the phone or browser.
- `received_at`: when the server stored it, set by PostgreSQL.

When the underlying event happened (the flight date, for example) is a fact inside the content, not about the capture. It belongs to extraction, so there is no `occurred_at` column yet.

### D8. Idempotent create with `Idempotency-Key`

The client sends a random key per share. A retry with the same key returns the first capture (`200`) instead of making a duplicate (`201`).

- The handler checks the key before reading the body, so a retry does not upload the file again.
- A `UNIQUE` constraint with `ON CONFLICT DO NOTHING` makes two simultaneous retries safe.
- Gap: the server does not check that the retry has the same content as the first request.

### D9. Streaming uploads

- `r.MultipartReader()` reads the body part by part. `ParseMultipartForm` would buffer it in memory or temp files first.
- `http.MaxBytesReader` caps the whole request.
- Each file goes to a temp file while its SHA-256 is computed (`io.MultiWriter`), then `fsync`, then an atomic rename to `blobs/<first 2 hex>/<sha256>`.
- Rule: the file is on disk before any database row points to it. The opposite failure (a file with no row) is harmless and can be cleaned up later.

### D10. File types come from the content, not the client

The first 512 bytes are sniffed (`http.DetectContentType`, plus a small HEIC/HEIF check). Only an allowlist is accepted. A file named `photo.jpg` that is an `.exe` is rejected. Office files are ZIPs, so for them the extension decides which Office type.

- Video and audio are not on the list yet.

### D11. Files are served as downloads only

`/api/files/{id}/content` always sends `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff` and `Content-Security-Policy: sandbox`. The web app fetches the file with the token and shows it through a `blob:` URL. A malicious file can never run as a page on the API's origin.

### D12. One static bearer token

The API is single-user. The token is compared in constant time (`crypto/subtle`) after hashing both sides to the same length.

- Alternative: user accounts, sessions or OAuth. Not needed for one user. Needed before any second user or public hosting.
- Trade-off: the web app keeps the token in `localStorage`. A cross-site-scripting bug could read it. React escapes output and the app renders no HTML from captures, which keeps the risk low for now. An `HttpOnly` session cookie is the stronger option later.

### D13. Logging with `slog`

JSON logs, one line per request with a request ID, status, bytes and duration. The request ID is also sent in the `X-Request-ID` response header.

### D14. Docker Compose runs only PostgreSQL

On the development machine, Docker Hub pulls failed at first (network proxy), so only images already on the machine could be used: `postgres:16.0`. The API runs with `go run` because there is no Go base image to build a container from.

- Revisit: on your Mac, upgrade to `postgres:18` and add an `api` service with a multi-stage Dockerfile.

### D15. Web app without a router or state library

Two components and one `fetch` wrapper. The Vite dev server proxies `/api` to the Go server, so the browser sees one origin and no CORS setup is needed.

### D16. iOS: XcodeGen, Keychain sharing, upload from a file

- XcodeGen generates the `.xcodeproj` from `project.yml`. A hand-written `project.pbxproj` is unreadable in review and easy to break.
- The server URL and token are in the Keychain, shared with the extension through a keychain access group. No App Group, because nothing else needs to be shared yet.
- Items are copied out of the share sheet's temp files into the extension's own temp directory, then a multipart body is written to a file and sent with `URLSession.upload(for:fromFile:)`. Large files never load fully into memory, which matters because share extensions have a small memory limit.
- One idempotency key per share, so **Try again** never makes duplicates.
- Swift 5 language mode to avoid Swift 6 strict-concurrency errors in code that has not been compiled yet.

### D17. Integration tests use a real PostgreSQL

`internal/capture/handler_test.go` sends real multipart requests through the real handler, service, repository and database (`httptest`). No mocks. They skip when `PM_TEST_DATABASE_URL` is not set.

## Known gaps and next steps

1. **iOS is not compiled or tested.** There is no Mac or Xcode on the development machine. A review pass found no compile errors, but build it on the Mac first. On the device, check that the Share Extension also gets Local Network permission. If it does not, uploads fail with "not connected to the internet" (`-1009`).
2. The phone cannot reach an API that runs only on `127.0.0.1`. Use a home server with HTTPS through Tailscale.
3. Orphan files: a file written to disk whose request then fails stays in `data/blobs`. Needs a cleanup job.
4. Idempotency does not compare the retry payload with the original.
5. Uploads finish while the share sheet is open. For big files, a background `URLSession` would let the share sheet close sooner.
6. No search yet. A good next milestone: PostgreSQL full-text search over `text_content` and `url`.
7. Then extraction (River jobs, AI) with corrections stored as new rows that point to the original capture.

## Suggested reading order

| Order | File | Go ideas in it |
|---|---|---|
| 1 | `cmd/api/main.go` | `main` vs `run() error`, wiring, goroutine + channel + `select`, graceful shutdown with `context` |
| 2 | `internal/config/config.go` | structs, multiple return values, errors as values |
| 3 | `internal/httpx/middleware.go` | `http.Handler` interface, closures, embedding (`statusRecorder`), `defer` + `recover` |
| 4 | `internal/capture/model.go` | named types (`Source`), struct tags, pointers for optional values, custom error types |
| 5 | `internal/capture/handler.go` | streaming multipart, `errors.Is` / `errors.As`, `r.PathValue` |
| 6 | `internal/capture/service.go` | validation, `bufio.Reader.Peek`, `io.Reader` composition |
| 7 | `internal/blob/store.go` | `io.Copy`, `io.MultiWriter`, `io.LimitReader`, temp file + rename |
| 8 | `internal/capture/repository.go` | pgx, transactions, `defer tx.Rollback`, `ON CONFLICT` |
| 9 | `internal/database/database.go` | `//go:embed`, blank import for driver registration (`_ "..."`) |
| 10 | `*_test.go` | table-driven tests, `t.Run`, `t.Helper`, `t.TempDir`, generics in `decode[T]` |
