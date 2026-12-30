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

---

# Decisions — milestone 2: search and text extraction

## What milestone 2 adds

- `GET /api/search?q=` searches capture text, URLs, and the text inside files.
- A background worker extracts text from plain text, PDFs with a text layer, and DOCX/XLSX/PPTX files.
- Each file shows its extraction status in the API and the web app.
- The web app has a search box and shows where each match was found, with the matched words highlighted.

## Decisions

### D18. PostgreSQL full-text search, not pgvector or a search engine

A generated `tsvector` column on `captures` and on `file_extractions`, each with a GIN index. Queries use `websearch_to_tsquery('english', …)`, so `"exact phrase"`, `or` and `-word` work, and English stemming makes `coupons` match `coupon`.

- Alternative: pgvector embeddings. They find meaning ("discount code" finds "CRED offer"), but need an embedding model, cost money per capture and miss exact codes like `ZX481`. They come later and will be combined with this ("hybrid search").
- Alternative: Elasticsearch or Meilisearch. A second datastore to run, back up and keep in sync. Not justified for one person's data.
- Trade-offs: English stemming is wrong for Hindi or mixed text. Partial words do not match (`SAVE` does not find `SAVE20`). `pg_trgm` can add fuzzy and partial matching later.

### D19. Extracted text is stored separately, per blob, with the extractor's name and version

`file_extractions` has one row per unique file content, not per capture. A PDF shared 3 times is extracted once. The original blob is never changed (principle 3.4).

Each row records which extractor produced it and its version, plus a status: `succeeded`, `empty`, `failed` or `unsupported`. Extracted text is machine output, so it stays apart from what you typed. This is the first step toward "facts vs inferences" (principle 3.2).

### D20. In-process worker that derives its work from the data, not a job queue

The worker asks the database "which blobs have no extraction row yet?" and processes them. It wakes immediately when a capture with files is saved (a buffered channel with 1 slot) and also every 30 seconds.

- If the server crashes mid-extraction, nothing is lost: the blob still has no row, so the next round picks it up.
- Alternative: River, from the original plan. It adds retries with backoff, scheduling, priorities and a queue table. Not needed for one job type that is safe to re-run. Revisit when AI extraction arrives: rate limits, retries and costs make a real queue worth it.
- The worker runs as a goroutine inside the API process. `main` waits for it to stop before closing the database pool.

### D21. Search snippets use private-use Unicode markers, not HTML

`ts_headline` wraps matched words in U+E000 and U+E001 instead of `<b>`. The web app splits on those characters and renders `<mark>` elements itself. A capture that contains HTML can never inject markup into the page, and no `dangerouslySetInnerHTML` is needed.

### D22. Limits and failure handling

- Extracted text is capped at 2 MiB per file. The search index covers the first 300,000 characters. PostgreSQL limits one `tsvector` to 1 MB, and an insert above that would fail.
- The PDF library is pure Go (`ledongthuc/pdf`), so there's nothing to install. A broken PDF can make it panic; the extractor recovers and records `failed`.
- Office files are ZIPs. Reads are size-limited to protect against ZIP bombs.
- A PDF with no text layer (a scan) gives `empty`, not `succeeded`, so the web app does not claim the file is searchable.

### D23. Migration 000003 instead of editing 000002

The `empty` status came after migration 000002 had already run on two databases. Editing an applied migration would leave those databases different from new ones. Migration 000003 changes the constraint and backfills existing rows instead. Rule: once a migration has run anywhere, it is never edited.

### D24. Substring matching with `pg_trgm`, ranked below whole-word matches

Full-text search only matches whole words, so `SAVE` did not find `SAVE20`. Search now also runs a case-insensitive substring match (`ILIKE '%…%'`) over capture text, URLs and extracted file text. GIN trigram indexes (`pg_trgm`) keep it fast.

- Whole-word matches always rank above substring-only matches. Within each group, results are ordered by `ts_rank`.
- Substring matching needs at least 3 characters, because trigram indexes cannot help with shorter strings and 1–2 characters match almost everything.
- `%`, `_` and `\` in the query are escaped, so they are searched literally.
- The snippet for a substring match is a window around the first match. Go highlights every match in it case-insensitively.
- Typos are still not handled: `omething` does not find `soemthing`. `pg_trgm` similarity (`%` operator) can add fuzzy matching later.

## Known gaps after milestone 2

1. Images and scanned PDFs have no text yet. Next step: Tesseract OCR as a new extractor, which is free and runs locally.
2. `failed` extractions are not retried. A new extractor version should re-run them.
3. No typo-tolerant search yet (`pg_trgm` similarity).
4. The web app does not refresh `reading text…` by itself. Reload the page.
5. There is no endpoint to view the extracted text of a file. It would help you check extraction quality.

## Reading order for milestone 2

| Order | File | Go ideas in it |
|---|---|---|
| 1 | `internal/extraction/worker.go` | goroutine loop, `select` over context, ticker and channel; non-blocking send in `Notify` |
| 2 | `cmd/api/main.go` | starting the worker, `defer` order, waiting on a `done` channel at shutdown |
| 3 | `internal/extraction/extractors.go` | function values in structs, named results with `recover`, `encoding/xml` token streaming, `archive/zip` |
| 4 | `internal/capture/repository.go` (`Search`) | CTEs, `UNION ALL`, `DISTINCT ON`, `ts_rank`, `ts_headline` |
| 5 | `internal/database/migrations/000002…`, `000003…` | generated columns, GIN indexes, changing a constraint safely |

---

# Decisions — milestone 3: OCR and the Docker image

## What milestone 3 adds

- Images (JPEG, PNG, GIF, WebP) are read with Tesseract OCR, so text in screenshots and photos becomes searchable.
- Images saved before OCR was available are processed automatically once it is.
- The API, the web app and Tesseract come together in one Docker image. Docker Compose can run the whole system.
- The web app shows "text read by OCR" for those files.

## Decisions

### D25. Tesseract as a separate program, called with `os/exec`

The worker runs `tesseract stdin stdout -l eng --psm 3` and pipes the image in through stdin. If `tesseract` is not installed, the API logs "OCR disabled" and starts normally.

- Alternative: `gosseract`, Go bindings for the Tesseract C library. It needs cgo and the C headers at build time, so the static binary and cross-compiling would no longer work.
- Alternative: a cloud OCR service (Google Vision, AWS Textract) or an AI vision model. These read photos better, but cost money per image and send your documents to a third party. Possible later as an opt-in second extractor.
- Each OCR run is limited to 2 minutes. Tesseract's error output is stored with `failed` rows, capped at 500 characters.

### D26. Extractor registry and "current extractor per media type"

`NewRegistry(ocr)` maps each media type to one extractor. The worker no longer asks "which blobs have no extraction row?". It asks "which blobs have no row from the *current* extractor for their media type?".

- That is why old images are picked up again: they had an `unsupported` row from `none`, but the current extractor for PNG is now `tesseract_ocr`.
- The same rule makes re-running after a version bump automatic: change `Version: 1` to `2` and every affected file is extracted again.
- Old rows are kept as history. The file's status shows the newest row.
- The mapping is sent to SQL as three parallel arrays (`unnest($2::text[], $3::text[], $4::int[])`), so the query and the Go code always agree.

### D27. Shutting down never marks a file as failed

When the server stops in the middle of OCR, the context is cancelled and Tesseract is killed. The worker then returns without saving a row, so the file is processed again on the next start. Without this check, every restart during OCR would leave a permanent `failed` row.

### D28. One Docker image with three build stages

```
golang:1.27-alpine  -> builds the static Go binary
node:24-alpine      -> builds the web app
alpine:3.20         -> runtime: binary + web files + tesseract, runs as a non-root user, files in /data
```

- The API service in `docker-compose.yml` is in the `app` profile. `docker compose up -d` still starts only PostgreSQL for development; `--profile app` starts everything.
- The full build works and gives a 119 MB image. The running server uses it through Compose.
- Behind a TLS-inspecting network proxy, `go mod download` and `npm ci` fail inside the build with `x509: certificate signed by unknown authority`. The Dockerfile accepts an optional BuildKit secret, `extra_ca`, holding the proxy's root certificate. Go gets it appended to the system bundle and npm gets it through `NODE_EXTRA_CA_CERTS`, only during the build. It is never copied into the final image. On a normal network nothing needs to be passed.
- `RUN --mount=type=secret` needs BuildKit (buildx). Docker Desktop includes it. A Windows Docker CLI without the buildx plugin cannot run it; the Docker CLI inside WSL can.
- A lesson from verification: files copied into a volume with `docker cp` belong to root, so the app user could not write there. Fix: `chown -R app:app /data` once.

### D29. OCR tests run inside the Linux image

Tests that need Tesseract skip when it is missing, so `go test ./...` stays green on Windows. To run them for real: `GOOS=linux go test -c` compiles each test package into a Linux binary, and the binary runs inside the image next to Tesseract and the real PostgreSQL. The first run caught a bad test image: a blocky bitmap font that OCR misread. The test image now uses the Go TrueType font.

## Known gaps after milestone 3

1. ~~HEIC/HEIF photos are not read.~~ Fixed in milestone 4 (D30).
2. ~~Scanned PDFs are still `empty`.~~ Fixed in milestone 4 (D30).
3. OCR quality on phone photos (angle, shadows, low contrast) is limited. There is no image clean-up before OCR.
4. Only English by default. Hindi needs the `hin` language data and `PM_OCR_LANGS=eng+hin`.
5. OCR text can contain misread characters, and search trusts it like any other extracted text. It is marked by `extractor = tesseract_ocr`.
6. No backups of the `api-data` and `postgres-data` volumes yet.

---

# Decisions — milestone 4: HEIC photos and scanned PDFs

### D30. Convert first, then OCR, using two more command-line tools

- **HEIC/HEIF** (what the iPhone camera saves): `heif-convert` from libheif turns the photo into a PNG in a temporary folder, then Tesseract reads the PNG. The stored original is never touched.
- **Scanned PDFs**: the new `pdf_text_or_ocr` extractor first reads the text layer as before. Only when that gives no text does it render the pages with `pdftoppm` (Poppler) at 200 dpi, up to 20 pages, and OCR each page.
- Both tools are optional, like Tesseract. The registry only maps HEIC and PDF to the OCR extractors when the tool exists. The startup log shows `"heic": true, "scanned_pdf": true`.
- Because the PDF extractor's name changed, every PDF is extracted once more after the upgrade (D26). For PDFs with a text layer this is quick and gives the same text. For scanned PDFs it turns `empty` into searchable text. The old rows stay as history.
- Alternative: the AI vision models or a cloud OCR API. These read difficult photos better, but cost money and send documents off the machine.
- Test fixtures are generated: `heif-enc` makes a real HEIC from the test PNG, and `testutil.ScannedPDF` builds a PDF that contains only a JPEG image, like a scanner produces. Both tests ran inside the Docker image.

### D31. PostgreSQL restarts by itself too

Only the API had `restart: unless-stopped`. After Docker restarted, the database stayed down and the API kept crashing because it could not connect. Both services now restart, so a reboot brings the whole system back.
