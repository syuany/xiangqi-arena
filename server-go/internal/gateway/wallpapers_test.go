package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestWallpaperHandlerBingParsingAndCacheHit(t *testing.T) {
	var upstreamHits atomic.Int32
	bingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		if r.URL.Path != "/HPImageArchive.aspx" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("mkt"); got != "zh-CN" {
			t.Errorf("expected mkt=zh-CN, got %q", got)
		}
		if got := r.URL.Query().Get("n"); got != "8" {
			t.Errorf("expected n=8, got %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("idx") {
		case "0":
			_, _ = io.WriteString(w, `{
				"images": [
					{
						"startdate": "20261201",
						"url": "/th?id=OHR.MistyPeak_ZH-CN1234_1920x1080.jpg",
						"title": "雾锁群峰",
						"copyright": "Misty Peak (© Bing)"
					},
					{
						"startdate": "20261130",
						"url": "https://cn.bing.com/th?id=OHR.Lake_ZH-CN5678_1920x1080.jpg",
						"title": "",
						"copyright": "暮色平湖"
					}
				]
			}`)
		case "8":
			_, _ = io.WriteString(w, `{
				"images": [
					{
						"startdate": "20261130",
						"url": "https://cn.bing.com/th?id=OHR.Lake_ZH-CN5678_1920x1080.jpg",
						"title": "重复项应被去重",
						"copyright": "Duplicate"
					},
					{
						"startdate": "20261123",
						"url": "/th?id=OHR.SnowPine_ZH-CN9999_1920x1080.jpg",
						"title": "雪松晨曦",
						"copyright": "Snow Pine (© Bing)"
					}
				]
			}`)
		default:
			t.Errorf("unexpected idx query param: %q", r.URL.Query().Get("idx"))
			_, _ = io.WriteString(w, `{"images":[]}`)
		}
	}))
	defer bingServer.Close()

	h := NewWallpaperHandler(
		WithBingBaseURL(bingServer.URL),
		WithWallpaperHTTPClient(bingServer.Client()),
		WithWallpaperCacheTTL(10*time.Minute),
	)

	// First request fetches both idx=0 and idx=8 batches and deduplicates by ID.
	rec1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodGet, "/api/wallpapers?source=bing", nil)
	h.ServeWallpapers(rec1, req1)

	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec1.Code, rec1.Body.String())
	}
	if got := rec1.Header().Get("Cache-Control"); got != "public, max-age=900" {
		t.Errorf("expected Cache-Control public, max-age=900, got %q", got)
	}

	var resp1 struct {
		Wallpapers []WallpaperItem `json:"wallpapers"`
	}
	if err := json.Unmarshal(rec1.Body.Bytes(), &resp1); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp1.Wallpapers) != 3 {
		t.Fatalf("expected 3 deduplicated wallpapers across 2 batches, got %d", len(resp1.Wallpapers))
	}
	if resp1.Wallpapers[0].ID != "bing-20261201" {
		t.Errorf("unexpected id[0]: %q", resp1.Wallpapers[0].ID)
	}
	if resp1.Wallpapers[0].Title != "雾锁群峰" {
		t.Errorf("unexpected title[0]: %q", resp1.Wallpapers[0].Title)
	}
	wantPrefix := "https://cn.bing.com/th?id=OHR.MistyPeak_ZH-CN1234_1920x1080.jpg"
	if resp1.Wallpapers[0].FullURL != wantPrefix || resp1.Wallpapers[0].ThumbURL != wantPrefix {
		t.Errorf("expected cn.bing.com prefix %q, got full=%q thumb=%q",
			wantPrefix, resp1.Wallpapers[0].FullURL, resp1.Wallpapers[0].ThumbURL)
	}
	if resp1.Wallpapers[1].ID != "bing-20261130" || resp1.Wallpapers[1].Title != "暮色平湖" {
		t.Errorf("expected preserved first-batch item for bing-20261130, got %+v", resp1.Wallpapers[1])
	}
	if resp1.Wallpapers[2].ID != "bing-20261123" || resp1.Wallpapers[2].Title != "雪松晨曦" {
		t.Errorf("expected second-batch item bing-20261123 at index 2, got %+v", resp1.Wallpapers[2])
	}
	if hits := upstreamHits.Load(); hits != 2 {
		t.Fatalf("expected 2 upstream hits for idx=0 and idx=8, got %d", hits)
	}

	// Second request must be served from in-memory cache with zero extra upstream calls.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/wallpapers?source=bing", nil)
	h.ServeWallpapers(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on cached hit, got %d", rec2.Code)
	}
	if hits := upstreamHits.Load(); hits != 2 {
		t.Fatalf("expected still 2 upstream hits due to cache, got %d", hits)
	}
}

func TestWallpaperHandlerWallhavenParsingAndStrictParams(t *testing.T) {
	var upstreamHits atomic.Int32
	whServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		q := r.URL.Query()
		if q.Get("purity") != "100" {
			t.Errorf("expected purity=100 (SFW only), got %q", q.Get("purity"))
		}
		if q.Get("atleast") != "1920x1080" {
			t.Errorf("expected atleast=1920x1080, got %q", q.Get("atleast"))
		}
		if q.Get("categories") != "010" {
			t.Errorf("expected categories=010 for anime, got %q", q.Get("categories"))
		}
		if q.Get("sorting") != "date_added" {
			t.Errorf("expected sorting=date_added, got %q", q.Get("sorting"))
		}
		if q.Get("page") != "2" {
			t.Errorf("expected page=2, got %q", q.Get("page"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"data": [
				{
					"id": "ab12cd",
					"path": "https://w.wallhaven.cc/full/ab/wallhaven-ab12cd.jpg",
					"resolution": "3840x2160",
					"category": "anime",
					"thumbs": {
						"large": "https://th.wallhaven.cc/lg/ab/ab12cd.jpg",
						"original": "https://th.wallhaven.cc/orig/ab/ab12cd.jpg",
						"small": "https://th.wallhaven.cc/small/ab/ab12cd.jpg"
					}
				}
			]
		}`)
	}))
	defer whServer.Close()

	h := NewWallpaperHandler(
		WithWallhavenBaseURL(whServer.URL),
		WithWallpaperHTTPClient(whServer.Client()),
	)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(
		http.MethodGet,
		"/api/wallpapers?source=wallhaven&category=anime&sort=date_added&page=2",
		nil,
	)
	h.ServeWallpapers(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Wallpapers []WallpaperItem `json:"wallpapers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Wallpapers) != 1 {
		t.Fatalf("expected 1 item, got %d", len(resp.Wallpapers))
	}
	got := resp.Wallpapers[0]
	if got.ID != "wh-ab12cd" || got.Source != "wallhaven" {
		t.Errorf("unexpected item: %+v", got)
	}
	if got.ThumbURL != "https://th.wallhaven.cc/lg/ab/ab12cd.jpg" {
		t.Errorf("unexpected thumb_url: %q", got.ThumbURL)
	}
	if got.FullURL != "https://w.wallhaven.cc/full/ab/wallhaven-ab12cd.jpg" {
		t.Errorf("unexpected full_url: %q", got.FullURL)
	}
	if upstreamHits.Load() != 1 {
		t.Fatalf("expected 1 upstream hit, got %d", upstreamHits.Load())
	}
}

func TestWallpaperHandlerValidationErrors(t *testing.T) {
	h := NewWallpaperHandler()

	cases := []string{
		"/api/wallpapers",
		"/api/wallpapers?source=unsplash",
		"/api/wallpapers?source=wallhaven&category=nsfw",
		"/api/wallpapers?source=wallhaven&sort=random",
		"/api/wallpapers?source=wallhaven&page=0",
		"/api/wallpapers?source=wallhaven&page=21",
		"/api/wallpapers?source=wallhaven&page=abc",
	}
	for _, target := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		h.ServeWallpapers(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s: expected 400, got %d", target, rec.Code)
		}
	}

	// Non-GET method must return 405.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/wallpapers?source=bing", nil)
	h.ServeWallpapers(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /api/wallpapers: expected 405, got %d", rec.Code)
	}
}

func TestWallpaperDownloadSSRFRejection(t *testing.T) {
	h := NewWallpaperHandler(WithWallpaperDownloadClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/redirect-evil" {
				return &http.Response{
					StatusCode: http.StatusFound,
					Header: http.Header{
						"Location": []string{"https://evil.example.com/pwn.jpg"},
					},
					Body: io.NopCloser(strings.NewReader("")),
				}, nil
			}
			t.Fatalf("upstream transport should not be invoked for disallowed url: %s", r.URL.String())
			return nil, nil
		}),
	}))

	disallowed := []string{
		"",
		"http://cn.bing.com/a.jpg",
		"file:///etc/passwd",
		"https://evil.example.com/a.jpg",
		"https://images.unsplash.com/photo-123",
		"https://127.0.0.1/a.jpg",
		"https://169.254.169.254/latest/meta-data/",
		"https://[::1]/a.jpg",
		"https://cn.bing.com:8443/a.jpg",
		"https://user:pass@cn.bing.com/a.jpg",
		"https://cn.bing.com.evil.com/a.jpg",
		"https://cn.bing.com/redirect-evil",
	}

	for _, raw := range disallowed {
		rec := httptest.NewRecorder()
		target := "/api/wallpapers/download?url=" + url.QueryEscape(raw)
		req := httptest.NewRequest(http.MethodGet, target, nil)
		h.ServeWallpaperDownload(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("download %q: expected 400, got %d (%s)", raw, rec.Code, rec.Body.String())
		}
	}
}

func TestWallpaperDownloadSuccessAndContentTypeCheck(t *testing.T) {
	fakeJPEG := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}

	h := NewWallpaperHandler(WithWallpaperDownloadClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/not-image" {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/html; charset=utf-8"}},
					Body:       io.NopCloser(strings.NewReader("<html>nope</html>")),
				}, nil
			}
			if r.URL.Path == "/svg-image" {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/svg+xml"}},
					Body:       io.NopCloser(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)),
				}, nil
			}
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: int64(len(fakeJPEG)),
				Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
				Body:          io.NopCloser(bytes.NewReader(fakeJPEG)),
			}, nil
		}),
	}))

	// Valid image download with dirty filename gets sanitized cleanly.
	rec := httptest.NewRecorder()
	q := url.Values{
		"url":  {"https://w.wallhaven.cc/full/ab/wallhaven-ab12cd.jpg"},
		"name": {"../../wh-ab12cd\"evil"},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/wallpapers/download?"+q.Encode(), nil)
	h.ServeWallpaperDownload(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("expected image/jpeg, got %q", got)
	}
	wantDisp := `attachment; filename="wh-ab12cdevil.jpg"`
	if got := rec.Header().Get("Content-Disposition"); got != wantDisp {
		t.Errorf("expected Content-Disposition %q, got %q", wantDisp, got)
	}
	if !bytes.Equal(rec.Body.Bytes(), fakeJPEG) {
		t.Errorf("downloaded payload mismatch")
	}

	// Non-image upstream content must be rejected with 502.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(
		http.MethodGet,
		"/api/wallpapers/download?url="+url.QueryEscape("https://cn.bing.com/not-image"),
		nil,
	)
	h.ServeWallpaperDownload(rec2, req2)
	if rec2.Code != http.StatusBadGateway {
		t.Errorf("expected 502 for non-image upstream, got %d", rec2.Code)
	}

	// SVG upstream content must also be rejected with 502 to prevent XSS.
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(
		http.MethodGet,
		"/api/wallpapers/download?url="+url.QueryEscape("https://cn.bing.com/svg-image"),
		nil,
	)
	h.ServeWallpaperDownload(rec3, req3)
	if rec3.Code != http.StatusBadGateway {
		t.Errorf("expected 502 for image/svg+xml upstream, got %d", rec3.Code)
	}
}

func TestIsPrivateOrSpecialIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"::1",
		"fe80::1",
		"fc00::1",
	}
	for _, s := range blocked {
		if !isPrivateOrSpecialIP(net.ParseIP(s)) {
			t.Errorf("expected IP %s to be blocked", s)
		}
	}
	allowed := []string{"1.1.1.1", "8.8.8.8", "204.79.197.200"}
	for _, s := range allowed {
		if isPrivateOrSpecialIP(net.ParseIP(s)) {
			t.Errorf("expected public IP %s to be allowed", s)
		}
	}
}

func TestWallpaperImageProxyCacheHitAndHeaders(t *testing.T) {
	fakePNG := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}
	var upstreamHits atomic.Int32

	h := NewWallpaperHandler(WithWallpaperDownloadClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			upstreamHits.Add(1)
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: int64(len(fakePNG)),
				Header:        http.Header{"Content-Type": []string{"image/png"}},
				Body:          io.NopCloser(bytes.NewReader(fakePNG)),
			}, nil
		}),
	}))

	target := "/api/wallpapers/image?url=" + url.QueryEscape("https://w.wallhaven.cc/full/aa/wallhaven-aa11bb.png")

	rec1 := httptest.NewRecorder()
	h.ServeWallpaperImage(rec1, httptest.NewRequest(http.MethodGet, target, nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("first image request: expected 200, got %d (%s)", rec1.Code, rec1.Body.String())
	}
	if got := rec1.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("expected Content-Type image/png, got %q", got)
	}
	if got := rec1.Header().Get("Cache-Control"); got != "public, max-age=86400, immutable" {
		t.Errorf("unexpected Cache-Control: %q", got)
	}
	if got := rec1.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("expected X-Content-Type-Options nosniff, got %q", got)
	}
	if !bytes.Equal(rec1.Body.Bytes(), fakePNG) {
		t.Errorf("first response body mismatch")
	}

	// Second request must be served from the in-memory LRU cache without hitting upstream.
	rec2 := httptest.NewRecorder()
	h.ServeWallpaperImage(rec2, httptest.NewRequest(http.MethodGet, target, nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("second image request: expected 200, got %d", rec2.Code)
	}
	if !bytes.Equal(rec2.Body.Bytes(), fakePNG) {
		t.Errorf("cached response body mismatch")
	}
	if hits := upstreamHits.Load(); hits != 1 {
		t.Fatalf("expected upstream to be called once, got %d", hits)
	}
}

func TestWallpaperImageProxyLRUEviction(t *testing.T) {
	payloads := map[string][]byte{
		"/a.jpg":   []byte("AAAA"),     // 4 bytes
		"/b.jpg":   []byte("BBBB"),     // 4 bytes
		"/c.jpg":   []byte("CCCC"),     // 4 bytes
		"/big.jpg": []byte("12345678"), // 8 bytes -> forces byte-budget eviction
	}
	hits := make(map[string]int)

	// Entry limit = 2, byte budget = 10.
	h := NewWallpaperHandler(
		WithWallpaperImageCacheLimits(2, 10),
		WithWallpaperDownloadClient(&http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				hits[r.URL.Path]++
				body := payloads[r.URL.Path]
				return &http.Response{
					StatusCode:    http.StatusOK,
					ContentLength: int64(len(body)),
					Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
					Body:          io.NopCloser(bytes.NewReader(body)),
				}, nil
			}),
		}),
	)

	fetch := func(path string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(
			http.MethodGet,
			"/api/wallpapers/image?url="+url.QueryEscape("https://cn.bing.com"+path),
			nil,
		)
		h.ServeWallpaperImage(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: expected 200, got %d", path, rec.Code)
		}
		if !bytes.Equal(rec.Body.Bytes(), payloads[path]) {
			t.Fatalf("GET %s: payload mismatch", path)
		}
	}

	// Fill cache with A and B, then access A so B becomes least recently used.
	fetch("/a.jpg")
	fetch("/b.jpg")
	fetch("/a.jpg") // cache hit, promotes A

	// Adding C exceeds maxEntries=2 and must evict B while keeping A.
	fetch("/c.jpg")
	fetch("/a.jpg") // still cached
	if hits["/a.jpg"] != 1 {
		t.Fatalf("expected /a.jpg to stay cached (1 hit), got %d", hits["/a.jpg"])
	}
	fetch("/b.jpg") // evicted -> must re-fetch from upstream
	if hits["/b.jpg"] != 2 {
		t.Fatalf("expected /b.jpg to be evicted and re-fetched (2 hits), got %d", hits["/b.jpg"])
	}

	// Now cache holds [B (4B), A (4B)] = 8B. Fetching /big.jpg (8B) exceeds maxBytes=10
	// so both A and B must be evicted until totalBytes <= 10.
	fetch("/big.jpg")
	fetch("/a.jpg")
	if hits["/a.jpg"] != 2 {
		t.Fatalf("expected /a.jpg to be evicted by byte budget (2 hits), got %d", hits["/a.jpg"])
	}
}

func TestWallpaperImageProxySSRFAndSVGRejection(t *testing.T) {
	h := NewWallpaperHandler(WithWallpaperDownloadClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/redirect-evil":
				return &http.Response{
					StatusCode: http.StatusFound,
					Header:     http.Header{"Location": []string{"https://evil.example.com/a.jpg"}},
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			case "/svg":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/svg+xml"}},
					Body:       io.NopCloser(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)),
				}, nil
			case "/html":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/html"}},
					Body:       io.NopCloser(strings.NewReader("<html>nope</html>")),
				}, nil
			default:
				t.Fatalf("unexpected upstream request: %s", r.URL.String())
				return nil, nil
			}
		}),
	}))

	disallowed := []string{
		"",
		"http://cn.bing.com/a.jpg",
		"https://127.0.0.1/a.jpg",
		"https://169.254.169.254/latest/meta-data/",
		"https://evil.example.com/a.jpg",
		"https://cn.bing.com:8443/a.jpg",
		"https://cn.bing.com/redirect-evil",
	}
	for _, raw := range disallowed {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/wallpapers/image?url="+url.QueryEscape(raw), nil)
		h.ServeWallpaperImage(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("image proxy %q: expected 400, got %d", raw, rec.Code)
		}
	}

	for _, path := range []string{"/svg", "/html"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(
			http.MethodGet,
			"/api/wallpapers/image?url="+url.QueryEscape("https://cn.bing.com"+path),
			nil,
		)
		h.ServeWallpaperImage(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Errorf("image proxy %s: expected 502, got %d", path, rec.Code)
		}
	}
}

func TestWallpaperHandlerBingArchivePersistenceAndFallback(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), BingArchiveFileName)

	// Seed disk archive with an older historical item outside Bing's 16-day window.
	seedPayload := bingArchiveFilePayload{
		Wallpapers: []WallpaperItem{
			{
				ID:       "bing-20260101",
				Title:    "元旦雪峰",
				ThumbURL: "https://cn.bing.com/th?id=OHR.NewYear_ZH-CN0001_1920x1080.jpg",
				FullURL:  "https://cn.bing.com/th?id=OHR.NewYear_ZH-CN0001_1920x1080.jpg",
				Source:   "bing",
			},
		},
	}
	rawSeed, err := json.Marshal(seedPayload)
	if err != nil {
		t.Fatalf("marshal seed: %v", err)
	}
	if err := os.WriteFile(archivePath, rawSeed, 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}

	var failUpstream atomic.Bool
	bingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failUpstream.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("idx") == "0" {
			_, _ = io.WriteString(w, `{
				"images": [
					{
						"startdate": "20261206",
						"url": "/th?id=OHR.WinterLake_ZH-CN1111_1920x1080.jpg",
						"title": "冬湖静影"
					}
				]
			}`)
			return
		}
		_, _ = io.WriteString(w, `{"images":[]}`)
	}))
	defer bingServer.Close()

	h1 := NewWallpaperHandler(
		WithBingBaseURL(bingServer.URL),
		WithWallpaperHTTPClient(bingServer.Client()),
		WithBingArchiveFile(archivePath),
	)

	rec1 := httptest.NewRecorder()
	h1.ServeWallpapers(rec1, httptest.NewRequest(http.MethodGet, "/api/wallpapers?source=bing", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec1.Code, rec1.Body.String())
	}

	var resp1 struct {
		Wallpapers []WallpaperItem `json:"wallpapers"`
		HasMore    bool            `json:"has_more"`
		Total      int             `json:"total"`
	}
	if err := json.Unmarshal(rec1.Body.Bytes(), &resp1); err != nil {
		t.Fatalf("decode resp1: %v", err)
	}
	if resp1.Total != 2 || len(resp1.Wallpapers) != 2 || resp1.HasMore {
		t.Fatalf("expected 2 merged wallpapers with has_more=false, got total=%d len=%d has_more=%v",
			resp1.Total, len(resp1.Wallpapers), resp1.HasMore)
	}
	if resp1.Wallpapers[0].ID != "bing-20261206" || resp1.Wallpapers[1].ID != "bing-20260101" {
		t.Errorf("expected newest-first order, got %+v", resp1.Wallpapers)
	}

	// Simulate restart + upstream outage: a fresh handler must load persisted archive
	// and fall back cleanly instead of returning 502.
	failUpstream.Store(true)
	h2 := NewWallpaperHandler(
		WithBingBaseURL(bingServer.URL),
		WithWallpaperHTTPClient(bingServer.Client()),
		WithBingArchiveFile(archivePath),
	)
	rec2 := httptest.NewRecorder()
	h2.ServeWallpapers(rec2, httptest.NewRequest(http.MethodGet, "/api/wallpapers?source=bing", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 archive fallback on upstream failure, got %d", rec2.Code)
	}
	var resp2 struct {
		Wallpapers []WallpaperItem `json:"wallpapers"`
		Total      int             `json:"total"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &resp2); err != nil {
		t.Fatalf("decode resp2: %v", err)
	}
	if resp2.Total != 2 || len(resp2.Wallpapers) != 2 {
		t.Fatalf("expected 2 persisted wallpapers on fallback, got total=%d len=%d", resp2.Total, len(resp2.Wallpapers))
	}
}

func TestWallpaperHandlerBingPaginationAndRefresher(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), BingArchiveFileName)

	// Seed 29 historical items so page 1 returns 24 (has_more=true),
	// page 2 returns 6 (has_more=false) once 1 fresh item is merged (total=30).
	seeded := make([]WallpaperItem, 0, 29)
	for i := 1; i <= 29; i++ {
		dateStr := fmt.Sprintf("202610%02d", i)
		seeded = append(seeded, WallpaperItem{
			ID:       "bing-" + dateStr,
			Title:    "历史壁纸 " + dateStr,
			ThumbURL: "https://cn.bing.com/th?id=OHR.Seed_" + dateStr + "_1920x1080.jpg",
			FullURL:  "https://cn.bing.com/th?id=OHR.Seed_" + dateStr + "_1920x1080.jpg",
			Source:   "bing",
		})
	}
	rawSeed, err := json.Marshal(bingArchiveFilePayload{Wallpapers: seeded})
	if err != nil {
		t.Fatalf("marshal seed: %v", err)
	}
	if err := os.WriteFile(archivePath, rawSeed, 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}

	var upstreamHits atomic.Int32
	bingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("idx") == "0" {
			_, _ = io.WriteString(w, `{
				"images": [
					{
						"startdate": "20261206",
						"url": "/th?id=OHR.Latest_ZH-CN_1920x1080.jpg",
						"title": "今日最新"
					}
				]
			}`)
			return
		}
		_, _ = io.WriteString(w, `{"images":[]}`)
	}))
	defer bingServer.Close()

	h := NewWallpaperHandler(
		WithBingBaseURL(bingServer.URL),
		WithWallpaperHTTPClient(bingServer.Client()),
		WithBingArchiveFile(archivePath),
	)

	// Background refresher warms the cache cleanly and shuts down without race.
	ctx, cancel := context.WithCancel(context.Background())
	stopRefresher := h.StartBingArchiveRefresher(ctx)
	cancel()
	stopRefresher()

	// Page 1: 24 items, has_more=true, total=30.
	rec1 := httptest.NewRecorder()
	h.ServeWallpapers(rec1, httptest.NewRequest(http.MethodGet, "/api/wallpapers?source=bing&page=1", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("page 1: expected 200, got %d", rec1.Code)
	}
	var resp1 struct {
		Wallpapers []WallpaperItem `json:"wallpapers"`
		HasMore    bool            `json:"has_more"`
		Total      int             `json:"total"`
	}
	if err := json.Unmarshal(rec1.Body.Bytes(), &resp1); err != nil {
		t.Fatalf("decode page 1: %v", err)
	}
	if len(resp1.Wallpapers) != 24 || !resp1.HasMore || resp1.Total != 30 {
		t.Fatalf("page 1: expected len=24 has_more=true total=30, got len=%d has_more=%v total=%d",
			len(resp1.Wallpapers), resp1.HasMore, resp1.Total)
	}
	if resp1.Wallpapers[0].ID != "bing-20261206" {
		t.Errorf("page 1: expected newest item first, got %q", resp1.Wallpapers[0].ID)
	}

	hitsAfterPage1 := upstreamHits.Load()

	// Page 2: remaining 6 items, has_more=false, served from cache (zero extra upstream hits).
	rec2 := httptest.NewRecorder()
	h.ServeWallpapers(rec2, httptest.NewRequest(http.MethodGet, "/api/wallpapers?source=bing&page=2", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("page 2: expected 200, got %d", rec2.Code)
	}
	var resp2 struct {
		Wallpapers []WallpaperItem `json:"wallpapers"`
		HasMore    bool            `json:"has_more"`
		Total      int             `json:"total"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &resp2); err != nil {
		t.Fatalf("decode page 2: %v", err)
	}
	if len(resp2.Wallpapers) != 6 || resp2.HasMore || resp2.Total != 30 {
		t.Fatalf("page 2: expected len=6 has_more=false total=30, got len=%d has_more=%v total=%d",
			len(resp2.Wallpapers), resp2.HasMore, resp2.Total)
	}
	if upstreamHits.Load() != hitsAfterPage1 {
		t.Errorf("expected page 2 to reuse cached bing catalog, hits grew from %d to %d",
			hitsAfterPage1, upstreamHits.Load())
	}

	// Out-of-range page returns empty slice with has_more=false.
	rec3 := httptest.NewRecorder()
	h.ServeWallpapers(rec3, httptest.NewRequest(http.MethodGet, "/api/wallpapers?source=bing&page=3", nil))
	if rec3.Code != http.StatusOK {
		t.Fatalf("page 3: expected 200, got %d", rec3.Code)
	}
	var resp3 struct {
		Wallpapers []WallpaperItem `json:"wallpapers"`
		HasMore    bool            `json:"has_more"`
	}
	if err := json.Unmarshal(rec3.Body.Bytes(), &resp3); err != nil {
		t.Fatalf("decode page 3: %v", err)
	}
	if len(resp3.Wallpapers) != 0 || resp3.HasMore {
		t.Errorf("page 3: expected empty list and has_more=false, got len=%d has_more=%v",
			len(resp3.Wallpapers), resp3.HasMore)
	}

	// Invalid bing page params must return 400.
	for _, target := range []string{
		"/api/wallpapers?source=bing&page=0",
		"/api/wallpapers?source=bing&page=-1",
		"/api/wallpapers?source=bing&page=abc",
	} {
		rec := httptest.NewRecorder()
		h.ServeWallpapers(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s: expected 400, got %d", target, rec.Code)
		}
	}
}

func TestWallpaperImageProxyConcurrentDedupAndClientCancelCachePopulation(t *testing.T) {
	fakeJPEG := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46}
	var upstreamHits atomic.Int32
	upstreamStarted := make(chan struct{}, 1)
	releaseUpstream := make(chan struct{})

	h := NewWallpaperHandler(WithWallpaperDownloadClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			upstreamHits.Add(1)
			select {
			case upstreamStarted <- struct{}{}:
			default:
			}
			select {
			case <-releaseUpstream:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: int64(len(fakeJPEG)),
				Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
				Body:          io.NopCloser(bytes.NewReader(fakeJPEG)),
			}, nil
		}),
	}))

	// 1. Concurrent requests for the same uncached URL must coalesce into a single upstream fetch.
	targetA := "/api/wallpapers/image?url=" + url.QueryEscape("https://w.wallhaven.cc/full/dd/wallhaven-dd11ee.jpg")
	const concurrency = 6
	var wg sync.WaitGroup
	errs := make(chan error, concurrency)

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			h.ServeWallpaperImage(rec, httptest.NewRequest(http.MethodGet, targetA, nil))
			if rec.Code != http.StatusOK {
				errs <- fmt.Errorf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
				return
			}
			if !bytes.Equal(rec.Body.Bytes(), fakeJPEG) {
				errs <- fmt.Errorf("response body mismatch")
			}
		}()
	}

	<-upstreamStarted
	// Give sibling goroutines a brief moment to join the in-flight map before releasing upstream.
	time.Sleep(25 * time.Millisecond)
	close(releaseUpstream)
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Error(err)
	}
	if hits := upstreamHits.Load(); hits != 1 {
		t.Fatalf("expected concurrent requests to coalesce into 1 upstream hit, got %d", hits)
	}

	// 2. If the initiating client cancels mid-download, the detached upstream fetch
	// must still complete and populate the LRU cache for subsequent retries.
	var hitsB atomic.Int32
	startedB := make(chan struct{}, 1)
	releaseB := make(chan struct{})
	finishedB := make(chan struct{})

	h2 := NewWallpaperHandler(WithWallpaperDownloadClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			hitsB.Add(1)
			select {
			case startedB <- struct{}{}:
			default:
			}
			select {
			case <-releaseB:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			defer close(finishedB)
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: int64(len(fakeJPEG)),
				Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
				Body:          io.NopCloser(bytes.NewReader(fakeJPEG)),
			}, nil
		}),
	}))

	targetB := "/api/wallpapers/image?url=" + url.QueryEscape("https://w.wallhaven.cc/full/cc/wallhaven-cc22ff.jpg")
	cancelCtx, cancel := context.WithCancel(context.Background())
	reqDone := make(chan struct{})
	go func() {
		defer close(reqDone)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, targetB, nil).WithContext(cancelCtx)
		h2.ServeWallpaperImage(rec, req)
	}()

	<-startedB
	cancel()
	<-reqDone // Initiating handler returned after client disconnect.

	close(releaseB)
	<-finishedB

	// Poll briefly until the detached goroutine inserts into LRU cache.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, _, ok := h2.imageCache.get("https://w.wallhaven.cc/full/cc/wallhaven-cc22ff.jpg"); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for detached fetch to populate imageCache")
		}
		time.Sleep(5 * time.Millisecond)
	}

	recRetry := httptest.NewRecorder()
	h2.ServeWallpaperImage(recRetry, httptest.NewRequest(http.MethodGet, targetB, nil))
	if recRetry.Code != http.StatusOK {
		t.Fatalf("retry after client cancel: expected 200, got %d", recRetry.Code)
	}
	if !bytes.Equal(recRetry.Body.Bytes(), fakeJPEG) {
		t.Errorf("retry response body mismatch")
	}
	if hits := hitsB.Load(); hits != 1 {
		t.Fatalf("expected detached fetch to populate cache with 1 total upstream hit, got %d", hits)
	}
}

func TestWallpaperHandlerWallhavenCoalescingAndStaleFallback(t *testing.T) {
	var upstreamHits atomic.Int32
	var upstreamStatus atomic.Int32
	upstreamStatus.Store(http.StatusOK)

	upstreamStarted := make(chan struct{}, 1)
	releaseUpstream := make(chan struct{})
	var gateActive atomic.Bool
	gateActive.Store(true)

	whServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		if gateActive.Load() {
			select {
			case upstreamStarted <- struct{}{}:
			default:
			}
			select {
			case <-releaseUpstream:
			case <-r.Context().Done():
				return
			}
		}
		status := int(upstreamStatus.Load())
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"data": [
				{
					"id": "xy98zw",
					"path": "https://w.wallhaven.cc/full/xy/wallhaven-xy98zw.jpg",
					"resolution": "2560x1440",
					"category": "general",
					"thumbs": {
						"large": "https://th.wallhaven.cc/lg/xy/xy98zw.jpg"
					}
				}
			]
		}`)
	}))
	defer whServer.Close()

	var mu sync.Mutex
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	h := NewWallpaperHandler(
		WithWallhavenBaseURL(whServer.URL),
		WithWallpaperHTTPClient(whServer.Client()),
	)
	h.nowFn = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}

	// 1. Concurrent uncached requests for the same Wallhaven query must coalesce into 1 upstream call.
	const concurrency = 6
	var wg sync.WaitGroup
	errs := make(chan error, concurrency)
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/wallpapers?source=wallhaven&page=1", nil)
			h.ServeWallpapers(rec, req)
			if rec.Code != http.StatusOK {
				errs <- fmt.Errorf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
				return
			}
			var payload struct {
				Wallpapers []WallpaperItem `json:"wallpapers"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				errs <- fmt.Errorf("decode response: %w", err)
				return
			}
			if len(payload.Wallpapers) != 1 || payload.Wallpapers[0].ID != "wh-xy98zw" {
				errs <- fmt.Errorf("unexpected wallpapers: %+v", payload.Wallpapers)
			}
		}()
	}

	<-upstreamStarted
	time.Sleep(25 * time.Millisecond)
	close(releaseUpstream)
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Error(err)
	}
	if hits := upstreamHits.Load(); hits != 1 {
		t.Fatalf("expected concurrent Wallhaven requests to coalesce into 1 upstream hit, got %d", hits)
	}

	// 2. Advance clock past fresh TTL (30m) while staying inside stale TTL (24h).
	// When upstream returns 429 or 500, ServeWallpapers must serve stale items with 200 OK.
	gateActive.Store(false)
	mu.Lock()
	now = now.Add(45 * time.Minute)
	mu.Unlock()

	for _, status := range []int{http.StatusTooManyRequests, http.StatusInternalServerError} {
		upstreamStatus.Store(int32(status))
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/wallpapers?source=wallhaven&page=1", nil)
		h.ServeWallpapers(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("upstream %d with stale cache: expected 200, got %d (%s)", status, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "public, max-age=60" {
			t.Errorf("upstream %d stale Cache-Control = %q, want public, max-age=60", status, got)
		}
		var payload struct {
			Wallpapers []WallpaperItem `json:"wallpapers"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode stale response: %v", err)
		}
		if len(payload.Wallpapers) != 1 || payload.Wallpapers[0].ID != "wh-xy98zw" {
			t.Fatalf("unexpected stale wallpapers: %+v", payload.Wallpapers)
		}
	}

	// 3. Uncached error response must set Cache-Control: no-store.
	upstreamStatus.Store(http.StatusTooManyRequests)
	recErr := httptest.NewRecorder()
	h.ServeWallpapers(recErr, httptest.NewRequest(http.MethodGet, "/api/wallpapers?source=wallhaven&page=9", nil))
	if recErr.Code != http.StatusBadGateway {
		t.Fatalf("uncached 429: expected 502, got %d", recErr.Code)
	}
	if got := recErr.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("error Cache-Control = %q, want no-store", got)
	}
}
