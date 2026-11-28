package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestStaticFileHandlerCacheHeaders(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"index.html":                                   "<html>ok</html>",
		"version.json":                                 `{"version":"123"}`,
		"assets/index-AbC12345.js":                     "console.log('ok');",
		"assets/index-DeF67890.css":                    "body{}",
		"assets/ai-avatar.png":                         "png-bytes",
		"assets/skins/boards/board_classic_wood/b.png": "board-bytes",
		"assets/sounds/move.mp3":                       "ID3mp3",
	}
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	handler := newStaticFileHandler(dir)

	tests := []struct {
		name             string
		reqPath          string
		wantCacheControl string
		wantPragma       string
	}{
		{
			name:             "root index html",
			reqPath:          "/",
			wantCacheControl: "no-cache, no-store, must-revalidate",
			wantPragma:       "no-cache",
		},
		{
			name:             "explicit index html",
			reqPath:          "/index.html",
			wantCacheControl: "no-cache, no-store, must-revalidate",
			wantPragma:       "no-cache",
		},
		{
			name:             "version manifest json",
			reqPath:          "/version.json?t=123",
			wantCacheControl: "no-cache, no-store, must-revalidate",
			wantPragma:       "no-cache",
		},
		{
			name:             "vite hashed js bundle",
			reqPath:          "/assets/index-AbC12345.js",
			wantCacheControl: "public, max-age=31536000, immutable",
		},
		{
			name:             "vite hashed css bundle",
			reqPath:          "/assets/index-DeF67890.css",
			wantCacheControl: "public, max-age=31536000, immutable",
		},
		{
			name:             "versioned ai avatar immutable",
			reqPath:          "/assets/ai-avatar.png?v=a1b2c3d4e5f6",
			wantCacheControl: "public, max-age=31536000, immutable",
		},
		{
			name:             "unversioned ai avatar no-cache",
			reqPath:          "/assets/ai-avatar.png",
			wantCacheControl: "no-cache",
		},
		{
			name:             "versioned skin image immutable",
			reqPath:          "/assets/skins/boards/board_classic_wood/b.png?v=a1b2c3d4e5f6",
			wantCacheControl: "public, max-age=31536000, immutable",
		},
		{
			name:             "unversioned skin image no-cache",
			reqPath:          "/assets/skins/boards/board_classic_wood/b.png",
			wantCacheControl: "no-cache",
		},
		{
			name:             "versioned sound mp3 immutable",
			reqPath:          "/assets/sounds/move.mp3?v=a1b2c3d4e5f6",
			wantCacheControl: "public, max-age=31536000, immutable",
		},
		{
			name:             "unversioned sound mp3 no-cache",
			reqPath:          "/assets/sounds/move.mp3",
			wantCacheControl: "no-cache",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.reqPath, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if got := rec.Header().Get("Cache-Control"); got != tc.wantCacheControl {
				t.Errorf("Cache-Control = %q, want %q", got, tc.wantCacheControl)
			}
			if got := rec.Header().Get("Pragma"); got != tc.wantPragma {
				t.Errorf("Pragma = %q, want %q", got, tc.wantPragma)
			}
		})
	}
}
