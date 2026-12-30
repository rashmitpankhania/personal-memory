package capture_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"personal-memory/internal/blob"
	"personal-memory/internal/capture"
	"personal-memory/internal/database"
	"personal-memory/internal/extraction"
	"personal-memory/internal/testutil"
)

var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")

type env struct {
	mux    *http.ServeMux
	blobs  *blob.Store
	pool   *pgxpool.Pool
	worker *extraction.Worker
}

func setup(t *testing.T, maxUploadBytes int64) env {
	t.Helper()
	url := os.Getenv("PM_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("PM_TEST_DATABASE_URL not set")
	}
	if err := database.Migrate(url); err != nil {
		t.Fatal(err)
	}
	pool, err := database.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(context.Background(), `TRUNCATE file_extractions, capture_files, captures, blobs`); err != nil {
		t.Fatal(err)
	}

	blobs, err := blob.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	worker := extraction.NewWorker(extraction.NewRepository(pool), extraction.NewRegistry(nil), blobs, logger)
	svc := capture.NewService(capture.NewRepository(pool), blobs, maxUploadBytes, nil)
	mux := http.NewServeMux()
	capture.NewHandler(svc, blobs, logger, maxUploadBytes).Register(mux)
	return env{mux: mux, blobs: blobs, pool: pool, worker: worker}
}

type filePart struct {
	name    string
	content []byte
}

func multipartRequest(t *testing.T, fields map[string]string, files []filePart, idempotencyKey string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		w, err := mw.CreateFormFile("file", f.name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(f.content)
	}
	mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/captures", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	return req
}

func do(t *testing.T, mux *http.ServeMux, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func TestCreateTextAndURLCapture(t *testing.T) {
	e := setup(t, 1<<20)

	rec := do(t, e.mux, multipartRequest(t, map[string]string{
		"text":        "Try the biryani at Paradise",
		"url":         " https://example.com/paradise ",
		"source":      "ios_share",
		"captured_at": "2026-12-20T18:30:00+05:30",
	}, nil, ""))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}

	c := decode[capture.Capture](t, rec)
	if *c.Text != "Try the biryani at Paradise" || *c.URL != "https://example.com/paradise" || c.Source != capture.SourceIOSShare {
		t.Fatalf("unexpected capture %+v", c)
	}
	if got := c.CapturedAt.Format("2006-01-02T15:04:05Z07:00"); got != "2026-12-20T13:00:00Z" {
		t.Fatalf("captured_at = %s", got)
	}
	if c.ReceivedAt.IsZero() || len(c.Files) != 0 {
		t.Fatalf("unexpected capture %+v", c)
	}

	get := do(t, e.mux, httptest.NewRequest(http.MethodGet, "/api/captures/"+c.ID.String(), nil))
	if get.Code != http.StatusOK || decode[capture.Capture](t, get).ID != c.ID {
		t.Fatalf("get status = %d body = %s", get.Code, get.Body)
	}
}

func TestCreateFileCaptureIsIdempotentAndDownloadable(t *testing.T) {
	e := setup(t, 1<<20)

	first := do(t, e.mux, multipartRequest(t, nil, []filePart{{"pixel.png", pngBytes}}, "share-123"))
	if first.Code != http.StatusCreated {
		t.Fatalf("status = %d body = %s", first.Code, first.Body)
	}
	created := decode[capture.Capture](t, first)
	if len(created.Files) != 1 || created.Files[0].MediaType != "image/png" || created.Files[0].SizeBytes != int64(len(pngBytes)) {
		t.Fatalf("unexpected files %+v", created.Files)
	}

	retry := do(t, e.mux, multipartRequest(t, nil, []filePart{{"pixel.png", pngBytes}}, "share-123"))
	if retry.Code != http.StatusOK || decode[capture.Capture](t, retry).ID != created.ID {
		t.Fatalf("retry status = %d body = %s", retry.Code, retry.Body)
	}

	other := do(t, e.mux, multipartRequest(t, map[string]string{"text": "same pixel again"}, []filePart{{"copy.png", pngBytes}}, "share-456"))
	if other.Code != http.StatusCreated {
		t.Fatalf("other status = %d body = %s", other.Code, other.Body)
	}

	var captures, blobs int
	e.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM captures), (SELECT count(*) FROM blobs)`).Scan(&captures, &blobs)
	if captures != 2 || blobs != 1 {
		t.Fatalf("captures = %d blobs = %d, want 2 and 1", captures, blobs)
	}

	dl := do(t, e.mux, httptest.NewRequest(http.MethodGet, "/api/files/"+created.Files[0].ID.String()+"/content", nil))
	if dl.Code != http.StatusOK {
		t.Fatalf("download status = %d", dl.Code)
	}
	body, _ := io.ReadAll(dl.Body)
	if !bytes.Equal(body, pngBytes) {
		t.Fatal("downloaded bytes differ from upload")
	}
	if dl.Header().Get("Content-Type") != "image/png" || dl.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers = %v", dl.Header())
	}
	if dl.Header().Get("Content-Disposition") != `attachment; filename=pixel.png` {
		t.Fatalf("disposition = %q", dl.Header().Get("Content-Disposition"))
	}
}

func TestCreateRejectsOversizedUpload(t *testing.T) {
	e := setup(t, 1024)

	big := append(append([]byte{}, pngBytes...), make([]byte, 4096)...)
	rec := do(t, e.mux, multipartRequest(t, nil, []filePart{{"big.png", big}}, ""))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
}

func TestCreateRejectsMalformedBody(t *testing.T) {
	e := setup(t, 1<<20)

	notMultipart := httptest.NewRequest(http.MethodPost, "/api/captures", bytes.NewBufferString(`{"text":"x"}`))
	notMultipart.Header.Set("Content-Type", "application/json")
	if rec := do(t, e.mux, notMultipart); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("json body status = %d", rec.Code)
	}

	broken := httptest.NewRequest(http.MethodPost, "/api/captures", bytes.NewBufferString("--b\r\nContent-Disposition: form-data; name=\"text\"\r\n\r\nunterminated"))
	broken.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	if rec := do(t, e.mux, broken); rec.Code != http.StatusBadRequest {
		t.Fatalf("broken multipart status = %d body = %s", rec.Code, rec.Body)
	}
}

func TestCreateRejectsBadInput(t *testing.T) {
	e := setup(t, 1<<20)

	tests := []struct {
		name   string
		fields map[string]string
		files  []filePart
		want   int
	}{
		{"empty capture", map[string]string{"text": "   "}, nil, http.StatusBadRequest},
		{"javascript url", map[string]string{"url": "javascript:alert(1)"}, nil, http.StatusBadRequest},
		{"unknown source", map[string]string{"text": "x", "source": "email"}, nil, http.StatusBadRequest},
		{"bad captured_at", map[string]string{"text": "x", "captured_at": "yesterday"}, nil, http.StatusBadRequest},
		{"unknown field", map[string]string{"text": "x", "title": "y"}, nil, http.StatusBadRequest},
		{"html file", nil, []filePart{{"page.html", []byte("<!DOCTYPE html><script>alert(1)</script>")}}, http.StatusUnsupportedMediaType},
		{"empty file", nil, []filePart{{"empty.png", nil}}, http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, e.mux, multipartRequest(t, tt.fields, tt.files, ""))
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tt.want, rec.Body)
			}
		})
	}

	var count int
	e.pool.QueryRow(context.Background(), `SELECT count(*) FROM captures`).Scan(&count)
	if count != 0 {
		t.Fatalf("captures = %d, want 0", count)
	}
}

func TestListPaginatesNewestFirst(t *testing.T) {
	e := setup(t, 1<<20)

	for _, text := range []string{"one", "two", "three"} {
		rec := do(t, e.mux, multipartRequest(t, map[string]string{"text": text}, nil, ""))
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d", rec.Code)
		}
	}

	type page struct {
		Items      []capture.Capture `json:"items"`
		NextBefore *string           `json:"next_before"`
	}

	first := decode[page](t, do(t, e.mux, httptest.NewRequest(http.MethodGet, "/api/captures?limit=2", nil)))
	if len(first.Items) != 2 || *first.Items[0].Text != "three" || *first.Items[1].Text != "two" || first.NextBefore == nil {
		t.Fatalf("first page %+v", first)
	}

	second := decode[page](t, do(t, e.mux, httptest.NewRequest(http.MethodGet, "/api/captures?limit=2&before="+*first.NextBefore, nil)))
	if len(second.Items) != 1 || *second.Items[0].Text != "one" || second.NextBefore != nil {
		t.Fatalf("second page %+v", second)
	}
}

func TestSearchFindsTextInsideExtractedFiles(t *testing.T) {
	e := setup(t, 1<<20)
	ctx := context.Background()

	create := func(fields map[string]string, files []filePart) capture.Capture {
		t.Helper()
		rec := do(t, e.mux, multipartRequest(t, fields, files, ""))
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
		}
		return decode[capture.Capture](t, rec)
	}

	note := create(map[string]string{"text": "Rahul recommended the biryani at Paradise"}, nil)
	ticket := create(nil, []filePart{{"ticket.pdf", testutil.PDF("Flight PNR ABC123 Indigo")}})
	coupon := create(map[string]string{"url": "https://cred.club/offers"}, []filePart{{"coupon.txt", []byte("CRED coupon code SAVE20 valid till March")}})
	photo := create(nil, []filePart{{"pixel.png", pngBytes}})
	scan := create(nil, []filePart{{"scan.pdf", testutil.PDF("")}})

	if photo.Files[0].ExtractionStatus != "pending" {
		t.Fatalf("new file status = %q", photo.Files[0].ExtractionStatus)
	}

	n, err := e.worker.RunOnce(ctx)
	if err != nil || n != 4 {
		t.Fatalf("worker processed %d, err %v", n, err)
	}
	if n, _ := e.worker.RunOnce(ctx); n != 0 {
		t.Fatalf("second round processed %d, want 0", n)
	}

	statusOf := func(c capture.Capture) string {
		got := decode[capture.Capture](t, do(t, e.mux, httptest.NewRequest(http.MethodGet, "/api/captures/"+c.ID.String(), nil)))
		return got.Files[0].ExtractionStatus
	}
	if s := statusOf(ticket); s != "succeeded" {
		t.Fatalf("pdf status = %q", s)
	}
	if s := statusOf(scan); s != "empty" {
		t.Fatalf("pdf without text status = %q", s)
	}
	if s := statusOf(photo); s != "unsupported" {
		t.Fatalf("png status = %q", s)
	}

	type page struct {
		Items []capture.SearchHit `json:"items"`
	}
	search := func(q string) page {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/search?q="+url.QueryEscape(q), nil)
		rec := do(t, e.mux, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("search %q status = %d body = %s", q, rec.Code, rec.Body)
		}
		return decode[page](t, rec)
	}

	hits := search("biryani").Items
	if len(hits) != 1 || hits[0].Capture.ID != note.ID || hits[0].MatchedFile != nil {
		t.Fatalf("biryani hits %+v", hits)
	}
	if !strings.Contains(hits[0].Snippet, capture.SnippetStart+"biryani"+capture.SnippetStop) {
		t.Fatalf("snippet = %q", hits[0].Snippet)
	}

	hits = search("PNR ABC123").Items
	if len(hits) != 1 || hits[0].Capture.ID != ticket.ID || hits[0].MatchedFile == nil || *hits[0].MatchedFile != "ticket.pdf" {
		t.Fatalf("pnr hits %+v", hits)
	}

	hits = search("coupons").Items
	if len(hits) != 1 || hits[0].Capture.ID != coupon.ID || len(hits[0].Capture.Files) != 1 {
		t.Fatalf("coupons hits %+v", hits)
	}

	hits = search("save").Items
	if len(hits) != 1 || hits[0].Capture.ID != coupon.ID || *hits[0].MatchedFile != "coupon.txt" {
		t.Fatalf("substring in file hits %+v", hits)
	}
	if !strings.Contains(hits[0].Snippet, capture.SnippetStart+"SAVE"+capture.SnippetStop+"20") {
		t.Fatalf("substring snippet = %q", hits[0].Snippet)
	}

	hits = search("ecommended").Items
	if len(hits) != 1 || hits[0].Capture.ID != note.ID || hits[0].MatchedFile != nil {
		t.Fatalf("substring in text hits %+v", hits)
	}

	hits = search("ABC12").Items
	if len(hits) != 1 || hits[0].Capture.ID != ticket.ID {
		t.Fatalf("partial code hits %+v", hits)
	}

	hits = search("cred").Items
	if len(hits) != 1 || hits[0].Capture.ID != coupon.ID || hits[0].MatchedFile == nil || *hits[0].MatchedFile != "coupon.txt" {
		t.Fatalf("whole word in the file should win over substring in the URL: %+v", hits)
	}

	if hits := search("100%").Items; len(hits) != 0 {
		t.Fatalf("LIKE wildcard was not escaped: %+v", hits)
	}

	if hits := search("nothing-matches-this").Items; len(hits) != 0 {
		t.Fatalf("unexpected hits %+v", hits)
	}

	if rec := do(t, e.mux, httptest.NewRequest(http.MethodGet, "/api/search?q=+", nil)); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty query status = %d", rec.Code)
	}
}

func TestOCRProcessesImagesSavedBeforeOCRWasEnabled(t *testing.T) {
	path := os.Getenv("PM_TESSERACT_PATH")
	if path == "" {
		path = "tesseract"
	}
	ocr, err := extraction.NewOCR(context.Background(), path, "eng")
	if err != nil {
		t.Skipf("tesseract not available: %v", err)
	}

	e := setup(t, 1<<20)
	ctx := context.Background()

	rec := do(t, e.mux, multipartRequest(t, nil, []filePart{{"screenshot.png", testutil.TextImage("Zomato offer code FEAST75")}}, ""))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	shot := decode[capture.Capture](t, rec)

	if n, err := e.worker.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("without OCR: processed %d, err %v", n, err)
	}

	get := func() capture.File {
		return decode[capture.Capture](t, do(t, e.mux, httptest.NewRequest(http.MethodGet, "/api/captures/"+shot.ID.String(), nil))).Files[0]
	}
	if f := get(); f.ExtractionStatus != "unsupported" {
		t.Fatalf("status without OCR = %q", f.ExtractionStatus)
	}

	withOCR := extraction.NewWorker(extraction.NewRepository(e.pool), extraction.NewRegistry(ocr), e.blobs, slog.New(slog.DiscardHandler))
	if n, err := withOCR.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("with OCR: processed %d, err %v", n, err)
	}
	if n, _ := withOCR.RunOnce(ctx); n != 0 {
		t.Fatalf("second OCR round processed %d, want 0", n)
	}

	f := get()
	if f.ExtractionStatus != "succeeded" || f.Extractor == nil || *f.Extractor != "tesseract_ocr" {
		t.Fatalf("file after OCR = %+v", f)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/search?q=FEAST75", nil)
	hits := decode[struct {
		Items []capture.SearchHit `json:"items"`
	}](t, do(t, e.mux, req)).Items
	if len(hits) != 1 || hits[0].Capture.ID != shot.ID || *hits[0].MatchedFile != "screenshot.png" {
		t.Fatalf("hits %+v", hits)
	}
}

func TestCreateAcceptsIOSAppSource(t *testing.T) {
	e := setup(t, 1<<20)

	rec := do(t, e.mux, multipartRequest(t, map[string]string{"text": "call the bank tomorrow", "source": "ios_app"}, nil, ""))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	if c := decode[capture.Capture](t, rec); c.Source != capture.SourceIOSApp {
		t.Fatalf("source = %q", c.Source)
	}
}
