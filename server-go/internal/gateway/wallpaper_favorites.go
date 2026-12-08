package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	wallpaperFavoritesDirName   = "wallpaper_favorites"
	maxFavoriteWallpapersPerUID = 100
	maxFavoritesRequestBytes    = 64 << 10 // 64 KiB metadata-only JSON
)

var wallpaperFavoritesMu sync.Mutex

// FavoriteWallpaperItem is the sanitized metadata-only JSON representation of a
// user's favorited wallpaper persisted per account (zero image files stored).
type FavoriteWallpaperItem struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Source        string `json:"source"`
	ThumbURL      string `json:"thumbUrl"`
	FullURL       string `json:"fullUrl"`
	CSSBackground string `json:"cssBackground"`
}

type favoriteWallpapersPayload struct {
	Items []FavoriteWallpaperItem `json:"items"`
}

// ServeWallpaperFavorites handles GET and PUT /api/wallpapers/favorites using
// JWT Bearer authentication so a user's favorite wallpapers sync cleanly across
// incognito windows, browsers, and devices without storing any image bytes.
func (s *Server) ServeWallpaperFavorites(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPut {
		writeAuthError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		writeAuthError(w, http.StatusUnauthorized, "缺少有效的登录凭证")
		return
	}
	bearerToken := strings.TrimSpace(authHeader[len("bearer "):])
	claims, err := s.tokens.Verify(bearerToken)
	if err != nil || claims.UID <= 0 {
		writeAuthError(w, http.StatusUnauthorized, "登录凭证无效或已过期")
		return
	}

	switch r.Method {
	case http.MethodGet:
		items := s.loadUserWallpaperFavorites(claims.UID)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(favoriteWallpapersPayload{Items: items})

	case http.MethodPut:
		body, err := io.ReadAll(io.LimitReader(r.Body, maxFavoritesRequestBytes+1))
		if err != nil || len(body) > maxFavoritesRequestBytes {
			writeAuthError(w, http.StatusBadRequest, "收藏数据过大或读取失败")
			return
		}
		var payload favoriteWallpapersPayload
		if err := json.Unmarshal(body, &payload); err != nil {
			writeAuthError(w, http.StatusBadRequest, "收藏数据格式无效")
			return
		}
		sanitized := sanitizeFavoriteWallpapers(payload.Items)
		if err := s.saveUserWallpaperFavorites(claims.UID, sanitized); err != nil {
			writeAuthError(w, http.StatusInternalServerError, "保存收藏失败")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(favoriteWallpapersPayload{Items: sanitized})
	}
}

func sanitizeFavoriteWallpapers(raw []FavoriteWallpaperItem) []FavoriteWallpaperItem {
	out := make([]FavoriteWallpaperItem, 0, min(len(raw), maxFavoriteWallpapersPerUID))
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		id := strings.TrimSpace(item.ID)
		if id == "" || len(id) > 128 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		src := strings.TrimSpace(item.Source)
		title := strings.TrimSpace(item.Title)
		if len(title) > 120 {
			title = title[:120]
		}
		if title == "" {
			title = "精选壁纸"
		}
		switch src {
		case "solid":
			cssBg := strings.TrimSpace(item.CSSBackground)
			if len(cssBg) > 256 {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, FavoriteWallpaperItem{
				ID:            id,
				Title:         title,
				Source:        "solid",
				CSSBackground: cssBg,
			})
		case "wallhaven", "bing":
			fullParsed, err := validateDownloadURL(item.FullURL)
			if err != nil {
				continue
			}
			thumbStr := fullParsed.String()
			if thumbParsed, thumbErr := validateDownloadURL(item.ThumbURL); thumbErr == nil {
				thumbStr = thumbParsed.String()
			}
			seen[id] = struct{}{}
			out = append(out, FavoriteWallpaperItem{
				ID:       id,
				Title:    title,
				Source:   src,
				ThumbURL: thumbStr,
				FullURL:  fullParsed.String(),
			})
		default:
			continue
		}
		if len(out) >= maxFavoriteWallpapersPerUID {
			break
		}
	}
	return out
}

func (s *Server) wallpaperFavoritesFilePath(uid int64) string {
	if s.dataDir == "" || uid <= 0 {
		return ""
	}
	return filepath.Join(s.dataDir, wallpaperFavoritesDirName, strconv.FormatInt(uid, 10)+".json")
}

func (s *Server) loadUserWallpaperFavorites(uid int64) []FavoriteWallpaperItem {
	path := s.wallpaperFavoritesFilePath(uid)
	if path == "" {
		return []FavoriteWallpaperItem{}
	}
	wallpaperFavoritesMu.Lock()
	defer wallpaperFavoritesMu.Unlock()

	raw, err := os.ReadFile(path)
	if err != nil {
		return []FavoriteWallpaperItem{}
	}
	var payload favoriteWallpapersPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return []FavoriteWallpaperItem{}
	}
	return sanitizeFavoriteWallpapers(payload.Items)
}

func (s *Server) saveUserWallpaperFavorites(uid int64, items []FavoriteWallpaperItem) error {
	path := s.wallpaperFavoritesFilePath(uid)
	if path == "" {
		return nil
	}
	wallpaperFavoritesMu.Lock()
	defer wallpaperFavoritesMu.Unlock()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create wallpaper favorites dir: %w", err)
	}
	raw, err := json.Marshal(favoriteWallpapersPayload{Items: items})
	if err != nil {
		return fmt.Errorf("marshal wallpaper favorites: %w", err)
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, raw, 0o644); err != nil {
		return fmt.Errorf("write wallpaper favorites temp: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename wallpaper favorites: %w", err)
	}
	return nil
}
