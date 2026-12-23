package server

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// iconCache downloads service icons once and keeps them on disk, so the board
// works offline afterwards and visitors never contact the icon CDN.
type iconCache struct {
	dir    string
	client *http.Client
	mu     sync.Mutex
	absent map[string]time.Time
	slots  chan struct{}
}

func newIconCache(dir string) *iconCache {
	return &iconCache{dir: dir, client: &http.Client{Timeout: 10 * time.Second}, absent: map[string]time.Time{}, slots: make(chan struct{}, 6)}
}

var (
	iconNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	iconSets   = map[string][]struct{ url, ext string }{
		"di": {
			{"https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/svg/", ".svg"},
			{"https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/", ".png"},
		},
		"mdi": {{"https://cdn.jsdelivr.net/npm/@mdi/svg@7/svg/", ".svg"}},
		"si":  {{"https://cdn.jsdelivr.net/npm/simple-icons@13/icons/", ".svg"}},
	}
	iconTypes = map[string]string{".svg": "image/svg+xml", ".png": "image/png"}
)

func (c *iconCache) serve(w http.ResponseWriter, r *http.Request) {
	set, name := r.PathValue("set"), r.PathValue("name")
	sources, ok := iconSets[set]
	if !ok || !iconNameRe.MatchString(name) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	for _, src := range sources {
		if b, err := os.ReadFile(filepath.Join(c.dir, set, name+src.ext)); err == nil {
			writeIcon(w, src.ext, b)
			return
		}
	}
	key := set + "/" + name
	c.mu.Lock()
	until, miss := c.absent[key]
	c.mu.Unlock()
	if miss && time.Now().Before(until) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	c.slots <- struct{}{}
	defer func() { <-c.slots }()
	retry := time.Hour
	for _, src := range sources {
		b, status := c.fetch(r.Context(), src.url+name+src.ext)
		if status == http.StatusOK {
			file := filepath.Join(c.dir, set, name+src.ext)
			if os.MkdirAll(filepath.Dir(file), 0o755) == nil {
				_ = os.WriteFile(file, b, 0o644) //nolint:gosec // public icons
			}
			writeIcon(w, src.ext, b)
			return
		}
		if status == 0 { // no connection: try again soon
			retry = time.Minute
			break
		}
	}
	if r.Context().Err() == nil {
		c.mu.Lock()
		if len(c.absent) > 5000 {
			clear(c.absent)
		}
		c.absent[key] = time.Now().Add(retry)
		c.mu.Unlock()
	}
	http.Error(w, "not found", http.StatusNotFound)
}

func (c *iconCache) fetch(ctx context.Context, url string) ([]byte, int) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, 0
	}
	return b, resp.StatusCode
}

func writeIcon(w http.ResponseWriter, ext string, b []byte) {
	w.Header().Set("Content-Type", iconTypes[ext])
	w.Header().Set("Content-Security-Policy", fileCSP)
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write(b)
}
