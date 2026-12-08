package gateway

import (
	"bytes"
	"container/list"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
)

const (
	// BingArchiveFileName is the metadata-only JSON file stored under DATA_DIR
	// that accumulates daily Bing wallpapers beyond Bing's ~16-day API window.
	BingArchiveFileName = "bing_wallpapers.json"

	defaultBingBaseURL          = "https://cn.bing.com"
	defaultWallhavenBaseURL     = "https://wallhaven.cc"
	defaultWallpaperTTL         = 15 * time.Minute
	defaultWallhavenTTL         = 30 * time.Minute
	defaultWallpaperStaleTTL    = 24 * time.Hour
	defaultBingRefreshInterval  = 6 * time.Hour
	defaultUpstreamTimeout      = 15 * time.Second
	defaultImageFetchTimeout    = 35 * time.Second
	wallhavenRetryBackoff       = 400 * time.Millisecond
	freshCacheMaxAgeSec         = 900
	staleCacheMaxAgeSec         = 60
	maxUpstreamJSONBytes        = 2 << 20   // 2 MiB
	maxDownloadImageBytes       = 25 << 20  // 25 MiB (downscaled before caching/serving)
	optimizeMinImageBytes       = 450 << 10 // Compress/downscale proxied backgrounds larger than 450 KiB
	optimizeMaxWidth            = 1920
	optimizeMaxHeight           = 1200
	optimizeJPEGQuality         = 82
	maxWallhavenPage            = 20
	bingPageSize                = 24
	maxBingArchiveItems         = 3650 // ~10 years of daily Bing metadata
	maxBingPage                 = (maxBingArchiveItems + bingPageSize - 1) / bingPageSize
	maxDownloadRedirects        = 3
	defaultImageCacheMaxEntries = 96
	defaultImageCacheMaxBytes   = 32 << 20 // 32 MiB
)

var (
	errInvalidWallpaperSource   = errors.New("invalid wallpaper source")
	errInvalidDownloadURL       = errors.New("invalid or disallowed download url")
	errDisallowedRedirectTarget = errors.New("disallowed redirect target")
	errUpstreamBodyTooLarge     = errors.New("upstream response body too large")
	errUpstreamNonImage         = errors.New("upstream content is not an image")
	errDisallowedIPAddress      = errors.New("disallowed non-public ip address")
)

var allowedDownloadHosts = map[string]struct{}{
	"cn.bing.com":     {},
	"w.wallhaven.cc":  {},
	"th.wallhaven.cc": {},
}

// WallpaperItem is the normalized JSON DTO returned by GET /api/wallpapers.
type WallpaperItem struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	ThumbURL string `json:"thumb_url"`
	FullURL  string `json:"full_url"`
	Source   string `json:"source"`
}

// WallpaperOption configures a WallpaperHandler instance.
type WallpaperOption func(*WallpaperHandler)

// WithWallpaperLogger sets the structured logger for WallpaperHandler.
func WithWallpaperLogger(logger *zap.Logger) WallpaperOption {
	return func(h *WallpaperHandler) {
		if logger != nil {
			h.logger = logger
		}
	}
}

// WithWallpaperHTTPClient sets the HTTP client used for upstream JSON fetches.
func WithWallpaperHTTPClient(client *http.Client) WallpaperOption {
	return func(h *WallpaperHandler) {
		if client != nil {
			h.jsonClient = client
		}
	}
}

// WithWallpaperDownloadClient sets the HTTP client used for streaming image
// downloads. CheckRedirect SSRF validation is always enforced on top of it.
func WithWallpaperDownloadClient(client *http.Client) WallpaperOption {
	return func(h *WallpaperHandler) {
		if client != nil {
			cloned := *client
			cloned.CheckRedirect = validateDownloadRedirect
			h.downloadClient = &cloned
		}
	}
}

// WithBingBaseURL overrides the Bing API base URL (primarily for unit tests).
func WithBingBaseURL(baseURL string) WallpaperOption {
	return func(h *WallpaperHandler) {
		if trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/"); trimmed != "" {
			h.bingBaseURL = trimmed
		}
	}
}

// WithWallhavenBaseURL overrides the Wallhaven API base URL (primarily for unit tests).
func WithWallhavenBaseURL(baseURL string) WallpaperOption {
	return func(h *WallpaperHandler) {
		if trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/"); trimmed != "" {
			h.wallhavenBaseURL = trimmed
		}
	}
}

// WithWallpaperCacheTTL overrides the in-memory JSON cache TTL.
func WithWallpaperCacheTTL(ttl time.Duration) WallpaperOption {
	return func(h *WallpaperHandler) {
		if ttl > 0 {
			h.cacheTTL = ttl
			h.wallhavenCacheTTL = ttl
		}
	}
}

// WithWallpaperImageCacheLimits overrides the bounded in-memory LRU image cache
// entry count and byte budget (primarily for tuning and unit tests).
func WithWallpaperImageCacheLimits(maxEntries int, maxBytes int64) WallpaperOption {
	return func(h *WallpaperHandler) {
		if maxEntries > 0 && maxBytes > 0 {
			h.imageCache = newWallpaperImageLRU(maxEntries, maxBytes)
		}
	}
}

// WithWallpaperDataDir configures the server data directory used to persist the
// metadata-only daily Bing wallpaper archive (DATA_DIR/bing_wallpapers.json).
func WithWallpaperDataDir(dir string) WallpaperOption {
	return func(h *WallpaperHandler) {
		if trimmed := strings.TrimSpace(dir); trimmed != "" {
			h.bingArchiveFile = filepath.Join(trimmed, BingArchiveFileName)
		}
	}
}

// WithBingArchiveFile sets an explicit path for the Bing wallpaper archive JSON
// file (primarily for unit tests).
func WithBingArchiveFile(path string) WallpaperOption {
	return func(h *WallpaperHandler) {
		if trimmed := strings.TrimSpace(path); trimmed != "" {
			h.bingArchiveFile = trimmed
		}
	}
}

type wallpaperCacheEntry struct {
	items          []WallpaperItem
	expiresAt      time.Time
	staleExpiresAt time.Time
}

type listFetchResult struct {
	items []WallpaperItem
	err   error
}

type inflightListFetch struct {
	done chan struct{}
	res  listFetchResult
}

type upstreamStatusError struct {
	statusCode int
}

func (e upstreamStatusError) Error() string {
	return fmt.Sprintf("upstream returned status %d", e.statusCode)
}

type cachedWallpaperImage struct {
	key         string
	contentType string
	data        []byte
}

type imageFetchResult struct {
	statusCode  int
	contentType string
	data        []byte
	errMsg      string
}

type inflightImageFetch struct {
	done chan struct{}
	res  imageFetchResult
}

type wallpaperImageLRU struct {
	mu         sync.Mutex
	maxEntries int
	maxBytes   int64
	totalBytes int64
	order      *list.List
	entries    map[string]*list.Element
}

func newWallpaperImageLRU(maxEntries int, maxBytes int64) *wallpaperImageLRU {
	return &wallpaperImageLRU{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		order:      list.New(),
		entries:    make(map[string]*list.Element, maxEntries),
	}
}

func (c *wallpaperImageLRU) get(key string) (string, []byte, bool) {
	if c == nil {
		return "", nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	elem, ok := c.entries[key]
	if !ok {
		return "", nil, false
	}
	c.order.MoveToFront(elem)
	entry := elem.Value.(*cachedWallpaperImage)
	return entry.contentType, entry.data, true
}

func (c *wallpaperImageLRU) put(key, contentType string, data []byte) {
	if c == nil || len(data) == 0 || int64(len(data)) > c.maxBytes {
		return
	}
	copied := make([]byte, len(data))
	copy(copied, data)

	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.entries[key]; ok {
		entry := elem.Value.(*cachedWallpaperImage)
		c.totalBytes -= int64(len(entry.data))
		entry.contentType = contentType
		entry.data = copied
		c.totalBytes += int64(len(copied))
		c.order.MoveToFront(elem)
	} else {
		elem := c.order.PushFront(&cachedWallpaperImage{
			key:         key,
			contentType: contentType,
			data:        copied,
		})
		c.entries[key] = elem
		c.totalBytes += int64(len(copied))
	}

	for c.order.Len() > c.maxEntries || c.totalBytes > c.maxBytes {
		oldest := c.order.Back()
		if oldest == nil {
			break
		}
		entry := oldest.Value.(*cachedWallpaperImage)
		c.order.Remove(oldest)
		delete(c.entries, entry.key)
		c.totalBytes -= int64(len(entry.data))
	}
}

// WallpaperHandler serves the in-memory wallpaper catalog proxy
// (GET /api/wallpapers), memory-LRU cached image proxy
// (GET /api/wallpapers/image), and SSRF-hardened streaming download endpoint
// (GET /api/wallpapers/download).
type WallpaperHandler struct {
	bingBaseURL       string
	wallhavenBaseURL  string
	cacheTTL          time.Duration
	wallhavenCacheTTL time.Duration
	jsonClient        *http.Client
	downloadClient    *http.Client
	logger            *zap.Logger
	nowFn             func() time.Time

	bingArchiveFile string
	bingArchiveMu   sync.RWMutex
	bingPersistMu   sync.Mutex
	bingArchive     []WallpaperItem

	mu             sync.RWMutex
	cache          map[string]wallpaperCacheEntry
	imageCache     *wallpaperImageLRU
	inflightMu     sync.Mutex
	inflightImages map[string]*inflightImageFetch
	listFlightMu   sync.Mutex
	inflightLists  map[string]*inflightListFetch
}

// NewWallpaperHandler creates a WallpaperHandler with safe production defaults.
func NewWallpaperHandler(opts ...WallpaperOption) *WallpaperHandler {
	h := &WallpaperHandler{
		bingBaseURL:       defaultBingBaseURL,
		wallhavenBaseURL:  defaultWallhavenBaseURL,
		cacheTTL:          defaultWallpaperTTL,
		wallhavenCacheTTL: defaultWallhavenTTL,
		jsonClient: &http.Client{
			Timeout: defaultUpstreamTimeout,
		},
		downloadClient: newSafeDownloadClient(),
		logger:         zap.NewNop(),
		nowFn:          time.Now,
		cache:          make(map[string]wallpaperCacheEntry),
		imageCache:     newWallpaperImageLRU(defaultImageCacheMaxEntries, defaultImageCacheMaxBytes),
		inflightImages: make(map[string]*inflightImageFetch),
		inflightLists:  make(map[string]*inflightListFetch),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(h)
		}
	}
	h.loadBingArchive()
	return h
}

// StartBingArchiveRefresher starts a background goroutine that immediately
// fetches Bing wallpapers once and then refreshes periodically until ctx is
// cancelled, keeping the server-side daily archive up to date even on quiet days.
// The returned stop function waits for the background goroutine to exit.
func (h *WallpaperHandler) StartBingArchiveRefresher(ctx context.Context) func() {
	refreshCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		defer close(done)
		h.refreshBingArchiveOnce(refreshCtx)
		ticker := time.NewTicker(defaultBingRefreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-refreshCtx.Done():
				return
			case <-ticker.C:
				h.refreshBingArchiveOnce(refreshCtx)
			}
		}
	}()

	return func() {
		cancel()
		<-done
	}
}

func (h *WallpaperHandler) refreshBingArchiveOnce(ctx context.Context) {
	reqCtx, cancel := context.WithTimeout(ctx, defaultUpstreamTimeout)
	defer cancel()
	items, err := h.fetchBingWallpapers(reqCtx)
	if err != nil {
		if ctx.Err() == nil {
			h.logger.Warn("background bing archive refresh failed", zap.Error(err))
		}
		return
	}
	if ctx.Err() != nil {
		return
	}
	h.setCached("bing", items, h.cacheTTL)
}

func newSafeDownloadClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           safePublicDialContext(dialer),
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &http.Client{
		Timeout:       defaultImageFetchTimeout,
		Transport:     transport,
		CheckRedirect: validateDownloadRedirect,
	}
}

func safePublicDialContext(dialer *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("invalid dial address: %w", err)
		}
		if !isAllowedDownloadHost(host) {
			return nil, fmt.Errorf("%w: %s", errInvalidDownloadURL, host)
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("resolve host %s: %w", host, err)
		}
		var lastErr error
		for _, ipAddr := range ips {
			if isPrivateOrSpecialIP(ipAddr.IP) {
				lastErr = fmt.Errorf("%w: %s", errDisallowedIPAddress, ipAddr.IP.String())
				continue
			}
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, errDisallowedIPAddress
	}
}

func isPrivateOrSpecialIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified() {
		return true
	}
	// Block CGNAT 100.64.0.0/10 and IPv4 benchmark/reserved ranges.
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		if ip4[0] == 0 || ip4[0] >= 240 {
			return true
		}
	}
	return false
}

func isAllowedDownloadHost(host string) bool {
	lower := strings.ToLower(strings.TrimSpace(host))
	if net.ParseIP(lower) != nil {
		return false
	}
	_, ok := allowedDownloadHosts[lower]
	return ok
}

func validateDownloadURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errInvalidDownloadURL
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidDownloadURL, err)
	}
	if !strings.EqualFold(parsed.Scheme, "https") {
		return nil, fmt.Errorf("%w: scheme must be https", errInvalidDownloadURL)
	}
	if parsed.User != nil {
		return nil, fmt.Errorf("%w: userinfo not allowed", errInvalidDownloadURL)
	}
	if port := parsed.Port(); port != "" && port != "443" {
		return nil, fmt.Errorf("%w: non-standard port not allowed", errInvalidDownloadURL)
	}
	if !isAllowedDownloadHost(parsed.Hostname()) {
		return nil, fmt.Errorf("%w: host %q not allowed", errInvalidDownloadURL, parsed.Hostname())
	}
	return parsed, nil
}

func validateDownloadRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxDownloadRedirects {
		return fmt.Errorf("%w: too many redirects", errDisallowedRedirectTarget)
	}
	if _, err := validateDownloadURL(req.URL.String()); err != nil {
		return fmt.Errorf("%w: %w", errDisallowedRedirectTarget, err)
	}
	return nil
}

// ServeWallpapers handles GET /api/wallpapers for Bing and Wallhaven sources.
func (h *WallpaperHandler) ServeWallpapers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	source := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("source")))
	if source == "wh" {
		source = "wallhaven"
	}
	var (
		cacheKey string
		freshTTL time.Duration
		fetcher  func(context.Context) ([]WallpaperItem, error)
		bingPage int
	)

	switch source {
	case "bing":
		var err error
		bingPage, err = parseOptionalBingPage(r.URL.Query().Get("page"))
		if err != nil {
			writeWallpaperError(w, http.StatusBadRequest, err.Error())
			return
		}
		cacheKey = "bing"
		freshTTL = h.cacheTTL
		fetcher = h.fetchBingWallpapers
	case "wallhaven":
		category, err := parseWallhavenCategory(r.URL.Query().Get("category"))
		if err != nil {
			writeWallpaperError(w, http.StatusBadRequest, err.Error())
			return
		}
		sortBy, err := parseWallhavenSort(r.URL.Query().Get("sort"))
		if err != nil {
			writeWallpaperError(w, http.StatusBadRequest, err.Error())
			return
		}
		page, err := parseWallhavenPage(r.URL.Query().Get("page"))
		if err != nil {
			writeWallpaperError(w, http.StatusBadRequest, err.Error())
			return
		}
		cacheKey = fmt.Sprintf("wallhaven:%s:%s:%d", category, sortBy, page)
		freshTTL = h.wallhavenCacheTTL
		fetcher = func(ctx context.Context) ([]WallpaperItem, error) {
			return h.fetchWallhavenWallpapers(ctx, category, sortBy, page)
		}
	default:
		writeWallpaperError(w, http.StatusBadRequest, errInvalidWallpaperSource.Error())
		return
	}

	maxAgeSec := freshCacheMaxAgeSec
	items, ok := h.getCached(cacheKey)
	if !ok {
		var err error
		items, err = h.fetchWallpaperListCoalesced(r.Context(), cacheKey, freshTTL, fetcher)
		if err != nil {
			if r.Context().Err() != nil {
				return
			}
			if staleItems, hasStale := h.getStaleCached(cacheKey); hasStale {
				h.logger.Warn("wallpaper upstream fetch failed; serving stale cache",
					zap.String("source", source),
					zap.String("cache_key", cacheKey),
					zap.Error(err),
				)
				items = staleItems
				maxAgeSec = staleCacheMaxAgeSec
			} else {
				h.logger.Warn("wallpaper upstream fetch failed",
					zap.String("source", source),
					zap.String("cache_key", cacheKey),
					zap.Error(err),
				)
				writeWallpaperError(w, http.StatusBadGateway, "upstream wallpaper service unavailable")
				return
			}
		}
	}

	if source == "bing" {
		pageItems, hasMore := paginateWallpapers(items, bingPage, bingPageSize)
		writeBingWallpaperJSON(w, pageItems, hasMore, len(items), maxAgeSec)
		return
	}
	writeWallpaperJSON(w, items, maxAgeSec)
}

func (h *WallpaperHandler) fetchWallpaperListCoalesced(
	reqCtx context.Context,
	cacheKey string,
	freshTTL time.Duration,
	fetcher func(context.Context) ([]WallpaperItem, error),
) ([]WallpaperItem, error) {
	h.listFlightMu.Lock()
	if items, ok := h.getCached(cacheKey); ok {
		h.listFlightMu.Unlock()
		return items, nil
	}
	flight, joining := h.inflightLists[cacheKey]
	if !joining {
		flight = &inflightListFetch{done: make(chan struct{})}
		h.inflightLists[cacheKey] = flight
	}
	h.listFlightMu.Unlock()

	if !joining {
		go func() {
			defer func() {
				h.listFlightMu.Lock()
				delete(h.inflightLists, cacheKey)
				h.listFlightMu.Unlock()
				close(flight.done)
			}()
			fetchCtx, cancel := context.WithTimeout(context.Background(), defaultUpstreamTimeout)
			defer cancel()
			items, err := fetcher(fetchCtx)
			if err == nil && len(items) > 0 {
				h.setCached(cacheKey, items, freshTTL)
			}
			flight.res = listFetchResult{items: items, err: err}
		}()
	}

	select {
	case <-flight.done:
		return flight.res.items, flight.res.err
	case <-reqCtx.Done():
		return nil, reqCtx.Err()
	}
}

func extractWallpaperTargetURL(r *http.Request) string {
	if encoded := strings.TrimSpace(r.URL.Query().Get("u")); encoded != "" {
		if decoded, err := base64.RawURLEncoding.DecodeString(encoded); err == nil {
			return string(decoded)
		}
		if decoded, err := base64.URLEncoding.DecodeString(encoded); err == nil {
			return string(decoded)
		}
	}
	return r.URL.Query().Get("url")
}

// ServeWallpaperDownload streams a remote wallpaper image from an allow-listed
// HTTPS host as a browser file download without writing anything to disk.
func (h *WallpaperHandler) ServeWallpaperDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	targetURL, err := validateDownloadURL(extractWallpaperTargetURL(r))
	if err != nil {
		writeWallpaperError(w, http.StatusBadRequest, "disallowed wallpaper url")
		return
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL.String(), nil)
	if err != nil {
		writeWallpaperError(w, http.StatusBadRequest, "invalid download request")
		return
	}
	req.Header.Set("User-Agent", "XiangqiArena-Gateway/1.0")
	req.Header.Set("Accept", "image/*")

	resp, err := h.downloadClient.Do(req)
	if err != nil {
		if errors.Is(err, errDisallowedRedirectTarget) || errors.Is(err, errInvalidDownloadURL) || errors.Is(err, errDisallowedIPAddress) {
			writeWallpaperError(w, http.StatusBadRequest, "disallowed download target")
			return
		}
		h.logger.Warn("wallpaper download upstream error",
			zap.String("host", targetURL.Hostname()),
			zap.Error(err),
		)
		writeWallpaperError(w, http.StatusBadGateway, "failed to fetch wallpaper")
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		writeWallpaperError(w, http.StatusBadGateway, "upstream returned non-200 status")
		return
	}

	if resp.ContentLength > maxDownloadImageBytes {
		writeWallpaperError(w, http.StatusRequestEntityTooLarge, "wallpaper exceeds size limit")
		return
	}

	contentType, ext, err := parseImageContentType(resp.Header.Get("Content-Type"))
	if err != nil {
		writeWallpaperError(w, http.StatusBadGateway, err.Error())
		return
	}

	filename := sanitizeDownloadFilename(r.URL.Query().Get("name"), ext)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")

	limited := io.LimitReader(resp.Body, maxDownloadImageBytes)
	if _, copyErr := io.Copy(w, limited); copyErr != nil {
		h.logger.Debug("wallpaper download stream interrupted", zap.Error(copyErr))
	}
}

// ServeWallpaperImage serves a remote wallpaper image through an SSRF-hardened,
// bounded in-memory LRU cache (zero disk writes) with immutable browser caching.
func (h *WallpaperHandler) ServeWallpaperImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	targetURL, err := validateDownloadURL(extractWallpaperTargetURL(r))
	if err != nil {
		writeWallpaperError(w, http.StatusBadRequest, "disallowed wallpaper url")
		return
	}

	cacheKey := targetURL.String()
	if contentType, cachedData, ok := h.imageCache.get(cacheKey); ok {
		writeCachedWallpaperImage(w, contentType, cachedData)
		return
	}

	h.inflightMu.Lock()
	if contentType, cachedData, ok := h.imageCache.get(cacheKey); ok {
		h.inflightMu.Unlock()
		writeCachedWallpaperImage(w, contentType, cachedData)
		return
	}
	flight, joining := h.inflightImages[cacheKey]
	if !joining {
		flight = &inflightImageFetch{done: make(chan struct{})}
		h.inflightImages[cacheKey] = flight
	}
	h.inflightMu.Unlock()

	if !joining {
		go func() {
			defer func() {
				h.inflightMu.Lock()
				delete(h.inflightImages, cacheKey)
				h.inflightMu.Unlock()
				close(flight.done)
			}()
			flight.res = h.fetchAndCacheWallpaperImage(targetURL)
		}()
	}

	select {
	case <-flight.done:
		if flight.res.statusCode != http.StatusOK {
			writeWallpaperError(w, flight.res.statusCode, flight.res.errMsg)
			return
		}
		writeCachedWallpaperImage(w, flight.res.contentType, flight.res.data)
	case <-r.Context().Done():
		// Client disconnected while the detached upstream fetch continues
		// in the background to populate the LRU cache for subsequent retries.
		return
	}
}

func (h *WallpaperHandler) fetchAndCacheWallpaperImage(targetURL *url.URL) imageFetchResult {
	fetchCtx, cancel := context.WithTimeout(context.Background(), defaultImageFetchTimeout)
	defer cancel()

	cacheKey := targetURL.String()
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, cacheKey, nil)
	if err != nil {
		return imageFetchResult{statusCode: http.StatusBadRequest, errMsg: "invalid image request"}
	}
	req.Header.Set("User-Agent", "XiangqiArena-Gateway/1.0")
	req.Header.Set("Accept", "image/*")

	resp, err := h.downloadClient.Do(req)
	if err != nil {
		if errors.Is(err, errDisallowedRedirectTarget) || errors.Is(err, errInvalidDownloadURL) || errors.Is(err, errDisallowedIPAddress) {
			return imageFetchResult{statusCode: http.StatusBadRequest, errMsg: "disallowed image target"}
		}
		h.logger.Warn("wallpaper image upstream error",
			zap.String("host", targetURL.Hostname()),
			zap.Error(err),
		)
		return imageFetchResult{statusCode: http.StatusBadGateway, errMsg: "failed to fetch wallpaper"}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return imageFetchResult{statusCode: http.StatusBadGateway, errMsg: "upstream returned non-200 status"}
	}

	if resp.ContentLength > maxDownloadImageBytes {
		return imageFetchResult{statusCode: http.StatusRequestEntityTooLarge, errMsg: "wallpaper exceeds size limit"}
	}

	contentType, _, err := parseImageContentType(resp.Header.Get("Content-Type"))
	if err != nil {
		return imageFetchResult{statusCode: http.StatusBadGateway, errMsg: err.Error()}
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownloadImageBytes+1))
	if err != nil {
		h.logger.Warn("wallpaper image read error",
			zap.String("host", targetURL.Hostname()),
			zap.Error(err),
		)
		return imageFetchResult{statusCode: http.StatusBadGateway, errMsg: "failed to read wallpaper"}
	}
	if len(data) > maxDownloadImageBytes {
		return imageFetchResult{statusCode: http.StatusRequestEntityTooLarge, errMsg: "wallpaper exceeds size limit"}
	}

	contentType, data = optimizeWallpaperImage(contentType, data)
	h.imageCache.put(cacheKey, contentType, data)
	return imageFetchResult{
		statusCode:  http.StatusOK,
		contentType: contentType,
		data:        data,
	}
}

// optimizeWallpaperImage downscales and JPEG-re-encodes oversized proxied
// backgrounds (>450 KiB) to at most 1920x1200 so 10+ MiB 4K/6K Wallhaven files
// transfer in ~250 KiB over cross-border links. Small thumbnails and already-
// compact images pass through untouched; /api/wallpapers/download still serves
// the original untouched file.
func optimizeWallpaperImage(contentType string, raw []byte) (string, []byte) {
	if len(raw) <= optimizeMinImageBytes {
		return contentType, raw
	}
	if contentType != "image/jpeg" && contentType != "image/png" {
		return contentType, raw
	}

	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return contentType, raw
	}

	bounds := src.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return contentType, raw
	}

	dstW, dstH := srcW, srcH
	if dstW > optimizeMaxWidth || dstH > optimizeMaxHeight {
		scaleW := float64(optimizeMaxWidth) / float64(srcW)
		scaleH := float64(optimizeMaxHeight) / float64(srcH)
		scale := scaleW
		if scaleH < scale {
			scale = scaleH
		}
		dstW = max(1, int(float64(srcW)*scale+0.5))
		dstH = max(1, int(float64(srcH)*scale+0.5))
	}

	outImg := src
	if dstW != srcW || dstH != srcH {
		outImg = downscaleBilinear(src, dstW, dstH)
	}

	var buf bytes.Buffer
	buf.Grow(min(len(raw), 256<<10))
	if err := jpeg.Encode(&buf, outImg, &jpeg.Options{Quality: optimizeJPEGQuality}); err != nil {
		return contentType, raw
	}
	encoded := buf.Bytes()
	if len(encoded) == 0 || len(encoded) >= len(raw) {
		return contentType, raw
	}
	return "image/jpeg", encoded
}

// downscaleBilinear resizes src to (dstW, dstH) using bilinear interpolation
// with pure Go stdlib types (zero extra module dependencies).
func downscaleBilinear(src image.Image, dstW, dstH int) *image.RGBA {
	sb := src.Bounds()
	srcW := sb.Dx()
	srcH := sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	xRatio := float64(srcW-1) / float64(max(1, dstW-1))
	yRatio := float64(srcH-1) / float64(max(1, dstH-1))

	for dy := 0; dy < dstH; dy++ {
		sy := float64(dy) * yRatio
		y0 := int(sy)
		y1 := min(y0+1, srcH-1)
		wy := sy - float64(y0)
		wy0 := 1.0 - wy

		for dx := 0; dx < dstW; dx++ {
			sx := float64(dx) * xRatio
			x0 := int(sx)
			x1 := min(x0+1, srcW-1)
			wx := sx - float64(x0)
			wx0 := 1.0 - wx

			r00, g00, b00, _ := src.At(sb.Min.X+x0, sb.Min.Y+y0).RGBA()
			r10, g10, b10, _ := src.At(sb.Min.X+x1, sb.Min.Y+y0).RGBA()
			r01, g01, b01, _ := src.At(sb.Min.X+x0, sb.Min.Y+y1).RGBA()
			r11, g11, b11, _ := src.At(sb.Min.X+x1, sb.Min.Y+y1).RGBA()

			w00 := wx0 * wy0
			w10 := wx * wy0
			w01 := wx0 * wy
			w11 := wx * wy

			r := uint8((float64(r00)*w00 + float64(r10)*w10 + float64(r01)*w01 + float64(r11)*w11) / 257.0)
			g := uint8((float64(g00)*w00 + float64(g10)*w10 + float64(g01)*w01 + float64(g11)*w11) / 257.0)
			b := uint8((float64(b00)*w00 + float64(b10)*w10 + float64(b01)*w01 + float64(b11)*w11) / 257.0)
			dst.SetRGBA(dx, dy, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	return dst
}

func writeCachedWallpaperImage(w http.ResponseWriter, contentType string, data []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *WallpaperHandler) getCached(key string) ([]WallpaperItem, bool) {
	now := h.nowFn()
	h.mu.RLock()
	entry, ok := h.cache[key]
	h.mu.RUnlock()
	if !ok || len(entry.items) == 0 || now.After(entry.expiresAt) {
		return nil, false
	}
	out := make([]WallpaperItem, len(entry.items))
	copy(out, entry.items)
	return out, true
}

func (h *WallpaperHandler) getStaleCached(key string) ([]WallpaperItem, bool) {
	now := h.nowFn()
	h.mu.RLock()
	entry, ok := h.cache[key]
	h.mu.RUnlock()
	if !ok || len(entry.items) == 0 || now.After(entry.staleExpiresAt) {
		return nil, false
	}
	out := make([]WallpaperItem, len(entry.items))
	copy(out, entry.items)
	return out, true
}

func (h *WallpaperHandler) setCached(key string, items []WallpaperItem, ttl time.Duration) {
	if len(items) == 0 {
		return
	}
	if ttl <= 0 {
		ttl = h.cacheTTL
	}
	staleTTL := defaultWallpaperStaleTTL
	if ttl > staleTTL {
		staleTTL = ttl
	}
	cloned := make([]WallpaperItem, len(items))
	copy(cloned, items)
	now := h.nowFn()
	h.mu.Lock()
	for k, entry := range h.cache {
		if now.After(entry.staleExpiresAt) {
			delete(h.cache, k)
		}
	}
	h.cache[key] = wallpaperCacheEntry{
		items:          cloned,
		expiresAt:      now.Add(ttl),
		staleExpiresAt: now.Add(staleTTL),
	}
	h.mu.Unlock()
}

type bingArchiveResponse struct {
	Images []bingImageEntry `json:"images"`
}

type bingImageEntry struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Copyright string `json:"copyright"`
	StartDate string `json:"startdate"`
}

type bingArchiveFilePayload struct {
	Wallpapers []WallpaperItem `json:"wallpapers"`
}

func (h *WallpaperHandler) loadBingArchive() {
	if h.bingArchiveFile == "" {
		return
	}
	data, err := os.ReadFile(h.bingArchiveFile)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			h.logger.Warn("failed to read bing wallpaper archive",
				zap.String("path", h.bingArchiveFile),
				zap.Error(err),
			)
		}
		return
	}
	var payload bingArchiveFilePayload
	if err := json.Unmarshal(data, &payload); err != nil {
		h.logger.Warn("failed to decode bing wallpaper archive",
			zap.String("path", h.bingArchiveFile),
			zap.Error(err),
		)
		return
	}
	merged := normalizeAndSortBingItems(payload.Wallpapers)
	h.bingArchiveMu.Lock()
	h.bingArchive = merged
	h.bingArchiveMu.Unlock()
}

func (h *WallpaperHandler) getBingArchiveSnapshot() []WallpaperItem {
	h.bingArchiveMu.RLock()
	defer h.bingArchiveMu.RUnlock()
	if len(h.bingArchive) == 0 {
		return nil
	}
	out := make([]WallpaperItem, len(h.bingArchive))
	copy(out, h.bingArchive)
	return out
}

func (h *WallpaperHandler) mergeBingArchive(fresh []WallpaperItem) []WallpaperItem {
	h.bingArchiveMu.Lock()
	combined := make([]WallpaperItem, 0, len(fresh)+len(h.bingArchive))
	// Place fresh items first so updated titles/URLs win over older archive entries.
	combined = append(combined, fresh...)
	combined = append(combined, h.bingArchive...)
	merged := normalizeAndSortBingItems(combined)
	changed := !wallpaperSlicesEqual(h.bingArchive, merged)
	h.bingArchive = merged
	archiveFile := h.bingArchiveFile
	snapshot := make([]WallpaperItem, len(merged))
	copy(snapshot, merged)
	h.bingArchiveMu.Unlock()

	if changed && archiveFile != "" {
		h.bingPersistMu.Lock()
		latest := h.getBingArchiveSnapshot()
		if err := persistBingArchiveFile(archiveFile, latest); err != nil {
			h.logger.Warn("failed to persist bing wallpaper archive",
				zap.String("path", archiveFile),
				zap.Error(err),
			)
		}
		h.bingPersistMu.Unlock()
	}
	return snapshot
}

func normalizeAndSortBingItems(items []WallpaperItem) []WallpaperItem {
	seen := make(map[string]struct{}, len(items))
	out := make([]WallpaperItem, 0, len(items))
	for _, item := range items {
		id := strings.TrimSpace(item.ID)
		fullURL := strings.TrimSpace(item.FullURL)
		if id == "" || fullURL == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		thumbURL := strings.TrimSpace(item.ThumbURL)
		if thumbURL == "" {
			thumbURL = fullURL
		}
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = "必应每日壁纸"
		}
		out = append(out, WallpaperItem{
			ID:       id,
			Title:    title,
			ThumbURL: thumbURL,
			FullURL:  fullURL,
			Source:   "bing",
		})
	}
	// Bing IDs use "bing-YYYYMMDD", so descending lexicographical order places
	// newest daily wallpapers first.
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID > out[j].ID
	})
	if len(out) > maxBingArchiveItems {
		out = out[:maxBingArchiveItems]
	}
	return out
}

func wallpaperSlicesEqual(a, b []WallpaperItem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func persistBingArchiveFile(path string, items []WallpaperItem) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create bing archive dir: %w", err)
	}
	encoded, err := json.MarshalIndent(bingArchiveFilePayload{Wallpapers: items}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode bing archive: %w", err)
	}
	tmpFile, err := os.CreateTemp(dir, ".bing_wallpapers_*.tmp")
	if err != nil {
		return fmt.Errorf("create temp bing archive: %w", err)
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.Write(encoded); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp bing archive: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp bing archive: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename bing archive: %w", err)
	}
	return nil
}

func (h *WallpaperHandler) fetchBingWallpapers(ctx context.Context) ([]WallpaperItem, error) {
	offsets := []int{0, 8}
	items := make([]WallpaperItem, 0, 16)
	seen := make(map[string]struct{}, 16)
	fallbackSeq := 0

	for batchIdx, offset := range offsets {
		endpoint := fmt.Sprintf("%s/HPImageArchive.aspx?format=js&idx=%d&n=8&mkt=zh-CN", h.bingBaseURL, offset)
		body, err := h.fetchLimitedJSON(ctx, endpoint)
		if err != nil {
			if batchIdx == 0 {
				if ctx.Err() == nil {
					if archived := h.getBingArchiveSnapshot(); len(archived) > 0 {
						h.logger.Warn("bing upstream failed; serving persisted archive fallback", zap.Error(err))
						return archived, nil
					}
				}
				return nil, fmt.Errorf("fetch bing wallpapers: %w", err)
			}
			h.logger.Warn("bing secondary batch fetch failed",
				zap.Int("idx", offset),
				zap.Error(err),
			)
			break
		}

		var parsed bingArchiveResponse
		if err := json.Unmarshal(body, &parsed); err != nil {
			if batchIdx == 0 {
				if archived := h.getBingArchiveSnapshot(); len(archived) > 0 {
					h.logger.Warn("bing decode failed; serving persisted archive fallback", zap.Error(err))
					return archived, nil
				}
				return nil, fmt.Errorf("decode bing response: %w", err)
			}
			h.logger.Warn("bing secondary batch decode failed",
				zap.Int("idx", offset),
				zap.Error(err),
			)
			break
		}

		for _, img := range parsed.Images {
			rawURL := strings.TrimSpace(img.URL)
			if rawURL == "" {
				continue
			}
			fullURL := rawURL
			if strings.HasPrefix(rawURL, "/") {
				fullURL = defaultBingBaseURL + rawURL
			}
			title := strings.TrimSpace(img.Title)
			if title == "" {
				title = strings.TrimSpace(img.Copyright)
			}
			if title == "" {
				title = "必应每日壁纸"
			}
			fallbackSeq++
			rawID := strings.TrimSpace(img.StartDate)
			if rawID == "" {
				rawID = strconv.Itoa(fallbackSeq)
			}
			itemID := "bing-" + rawID
			if _, exists := seen[itemID]; exists {
				continue
			}
			seen[itemID] = struct{}{}
			items = append(items, WallpaperItem{
				ID:       itemID,
				Title:    title,
				ThumbURL: fullURL,
				FullURL:  fullURL,
				Source:   "bing",
			})
		}
	}
	return h.mergeBingArchive(items), nil
}

type wallhavenSearchResponse struct {
	Data []wallhavenEntry `json:"data"`
}

type wallhavenEntry struct {
	ID         string          `json:"id"`
	Path       string          `json:"path"`
	Resolution string          `json:"resolution"`
	Category   string          `json:"category"`
	Thumbs     wallhavenThumbs `json:"thumbs"`
}

type wallhavenThumbs struct {
	Large    string `json:"large"`
	Original string `json:"original"`
	Small    string `json:"small"`
}

func (h *WallpaperHandler) fetchWallhavenWallpapers(
	ctx context.Context,
	category string,
	sortBy string,
	page int,
) ([]WallpaperItem, error) {
	q := url.Values{}
	q.Set("purity", "100")
	q.Set("atleast", "1920x1080")
	q.Set("sorting", sortBy)
	q.Set("page", strconv.Itoa(page))

	switch category {
	case "nature":
		q.Set("categories", "100")
		q.Set("q", "nature")
	case "anime":
		q.Set("categories", "010")
	case "art":
		q.Set("categories", "100")
		q.Set("q", "art")
	default:
		q.Set("categories", "111")
	}

	endpoint := h.wallhavenBaseURL + "/api/v1/search?" + q.Encode()
	var (
		body []byte
		err  error
	)
	for attempt := 0; attempt < 2; attempt++ {
		body, err = h.fetchLimitedJSON(ctx, endpoint)
		if err == nil {
			break
		}
		if attempt == 0 && shouldRetryWallhavenError(ctx, err) {
			timer := time.NewTimer(wallhavenRetryBackoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, fmt.Errorf("fetch wallhaven wallpapers: %w", ctx.Err())
			case <-timer.C:
			}
			continue
		}
		break
	}
	if err != nil {
		return nil, fmt.Errorf("fetch wallhaven wallpapers: %w", err)
	}

	var parsed wallhavenSearchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode wallhaven response: %w", err)
	}

	items := make([]WallpaperItem, 0, len(parsed.Data))
	for _, entry := range parsed.Data {
		fullURL := strings.TrimSpace(entry.Path)
		if fullURL == "" {
			continue
		}
		thumbURL := strings.TrimSpace(entry.Thumbs.Large)
		if thumbURL == "" {
			thumbURL = strings.TrimSpace(entry.Thumbs.Original)
		}
		if thumbURL == "" {
			thumbURL = fullURL
		}
		title := "Wallhaven"
		if entry.Resolution != "" {
			title = fmt.Sprintf("Wallhaven · %s", entry.Resolution)
		}
		items = append(items, WallpaperItem{
			ID:       "wh-" + strings.TrimSpace(entry.ID),
			Title:    title,
			ThumbURL: thumbURL,
			FullURL:  fullURL,
			Source:   "wallhaven",
		})
	}
	return items, nil
}

func shouldRetryWallhavenError(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	var statusErr upstreamStatusError
	if errors.As(err, &statusErr) {
		return statusErr.statusCode >= http.StatusInternalServerError
	}
	return true
}

func (h *WallpaperHandler) fetchLimitedJSON(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build upstream request: %w", err)
	}
	req.Header.Set("User-Agent", "XiangqiArena-Gateway/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := h.jsonClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute upstream request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, upstreamStatusError{statusCode: resp.StatusCode}
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamJSONBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read upstream body: %w", err)
	}
	if len(data) > maxUpstreamJSONBytes {
		return nil, errUpstreamBodyTooLarge
	}
	return data, nil
}

func parseWallhavenCategory(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "all":
		return "all", nil
	case "nature", "anime", "art":
		return strings.ToLower(strings.TrimSpace(raw)), nil
	default:
		return "", errors.New("invalid category")
	}
}

func parseWallhavenSort(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "toplist":
		return "toplist", nil
	case "date_added":
		return "date_added", nil
	default:
		return "", errors.New("invalid sort")
	}
}

func parseWallhavenPage(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 1, nil
	}
	page, err := strconv.Atoi(trimmed)
	if err != nil || page < 1 || page > maxWallhavenPage {
		return 0, errors.New("invalid page")
	}
	return page, nil
}

func parseOptionalBingPage(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	page, err := strconv.Atoi(trimmed)
	if err != nil || page < 1 || page > maxBingPage {
		return 0, errors.New("invalid page")
	}
	return page, nil
}

func paginateWallpapers(items []WallpaperItem, page, pageSize int) ([]WallpaperItem, bool) {
	if page <= 0 || pageSize <= 0 {
		return items, false
	}
	start := (page - 1) * pageSize
	if start >= len(items) {
		return []WallpaperItem{}, false
	}
	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}
	return items[start:end], end < len(items)
}

func parseImageContentType(rawHeader string) (string, string, error) {
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(rawHeader))
	if err != nil {
		return "", "", errUpstreamNonImage
	}
	lower := strings.ToLower(mediaType)
	switch lower {
	case "image/jpeg", "image/jpg":
		return "image/jpeg", ".jpg", nil
	case "image/png":
		return "image/png", ".png", nil
	case "image/webp":
		return "image/webp", ".webp", nil
	case "image/gif":
		return "image/gif", ".gif", nil
	case "image/avif":
		return "image/avif", ".avif", nil
	case "image/bmp":
		return "image/bmp", ".bmp", nil
	default:
		return "", "", errUpstreamNonImage
	}
}

func sanitizeDownloadFilename(rawName, ext string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(rawName) {
		if (r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') ||
			r == '-' || r == '_' {
			b.WriteRune(r)
			if b.Len() >= 48 {
				break
			}
		}
	}
	base := strings.Trim(b.String(), "-_")
	if base == "" {
		base = "wallpaper"
	}
	return base + ext
}

func writeWallpaperJSON(w http.ResponseWriter, items []WallpaperItem, maxAgeSec int) {
	if items == nil {
		items = []WallpaperItem{}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", maxAgeSec))
	_ = json.NewEncoder(w).Encode(map[string]any{
		"wallpapers": items,
	})
}

func writeBingWallpaperJSON(w http.ResponseWriter, items []WallpaperItem, hasMore bool, total int, maxAgeSec int) {
	if items == nil {
		items = []WallpaperItem{}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", maxAgeSec))
	_ = json.NewEncoder(w).Encode(map[string]any{
		"wallpapers": items,
		"has_more":   hasMore,
		"total":      total,
	})
}

func writeWallpaperError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error": msg,
	})
}
