package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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
		w.Header().Set("Content-Type", "application/json")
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
	}))
	defer bingServer.Close()

	h := NewWallpaperHandler(
		WithBingBaseURL(bingServer.URL),
		WithWallpaperHTTPClient(bingServer.Client()),
		WithWallpaperCacheTTL(10*time.Minute),
	)

	// First request hits upstream.
	rec1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodGet, "/api/wallpapers?source=bing", nil)
	h.ServeWallpapers(rec1, req1)

	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec1.Code, rec1.Body.String())
	}

	var resp1 struct {
		Wallpapers []WallpaperItem `json:"wallpapers"`
	}
	if err := json.Unmarshal(rec1.Body.Bytes(), &resp1); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp1.Wallpapers) != 2 {
		t.Fatalf("expected 2 wallpapers, got %d", len(resp1.Wallpapers))
	}
	if resp1.Wallpapers[0].ID != "bing-20261201" {
		t.Errorf("unexpected id: %q", resp1.Wallpapers[0].ID)
	}
	if resp1.Wallpapers[0].Title != "雾锁群峰" {
		t.Errorf("unexpected title: %q", resp1.Wallpapers[0].Title)
	}
	wantPrefix := "https://cn.bing.com/th?id=OHR.MistyPeak_ZH-CN1234_1920x1080.jpg"
	if resp1.Wallpapers[0].FullURL != wantPrefix || resp1.Wallpapers[0].ThumbURL != wantPrefix {
		t.Errorf("expected cn.bing.com prefix %q, got full=%q thumb=%q",
			wantPrefix, resp1.Wallpapers[0].FullURL, resp1.Wallpapers[0].ThumbURL)
	}
	if resp1.Wallpapers[1].Title != "暮色平湖" {
		t.Errorf("expected fallback copyright title, got %q", resp1.Wallpapers[1].Title)
	}

	// Second request must be served from in-memory cache.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/wallpapers?source=bing", nil)
	h.ServeWallpapers(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on cached hit, got %d", rec2.Code)
	}
	if hits := upstreamHits.Load(); hits != 1 {
		t.Fatalf("expected 1 upstream hit due to cache, got %d", hits)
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
