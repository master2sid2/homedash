package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

// siteIcons finds the icon a web site declares for itself (its favicon) and
// keeps it on disk. Addresses are signed: only pages that a widget links to can
// be asked for, so other web sites cannot use the endpoint to probe the network.
type siteIcons struct {
	dir    string
	key    []byte
	client *http.Client
	slots  chan struct{}

	mu     sync.Mutex
	absent map[string]time.Time
}

const siteIconAge = 14 * 24 * time.Hour

func newSiteIcons(dir string) *siteIcons {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // public pictures, often behind self-signed certificates
	return &siteIcons{dir: filepath.Join(dir, "sites"), key: key, client: &http.Client{Timeout: 8 * time.Second, Transport: t}, slots: make(chan struct{}, 6), absent: map[string]time.Time{}}
}

func (c *siteIcons) sign(page string) string {
	m := hmac.New(sha256.New, c.key)
	m.Write([]byte(page))
	return hex.EncodeToString(m.Sum(nil)[:12])
}

// address returns the icon address for a link, or "".
func (c *siteIcons) address(href string) string {
	u, err := url.Parse(href)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	page := (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
	return "/site-icon/" + c.sign(page) + "/" + base64.RawURLEncoding.EncodeToString([]byte(page))
}

func (c *siteIcons) serve(w http.ResponseWriter, r *http.Request) {
	raw, err := base64.RawURLEncoding.DecodeString(r.PathValue("page"))
	page := string(raw)
	if err != nil || !hmac.Equal([]byte(c.sign(page)), []byte(r.PathValue("sig"))) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	sum := sha256.Sum256(raw)
	name := hex.EncodeToString(sum[:16])
	file := filepath.Join(c.dir, name)
	old, readErr := os.ReadFile(file)
	if st, err := os.Stat(file); err == nil && readErr == nil && time.Since(st.ModTime()) < siteIconAge {
		writeSiteIcon(w, old)
		return
	}
	c.mu.Lock()
	until := c.absent[name]
	c.mu.Unlock()
	if time.Now().After(until) {
		c.slots <- struct{}{}
		b := c.find(r.Context(), page)
		<-c.slots
		if b != nil {
			if os.MkdirAll(c.dir, 0o755) == nil {
				_ = os.WriteFile(file, b, 0o644) //nolint:gosec // public icons
			}
			writeSiteIcon(w, b)
			return
		}
		if r.Context().Err() == nil {
			c.mu.Lock()
			if len(c.absent) > 5000 {
				clear(c.absent)
			}
			c.absent[name] = time.Now().Add(10 * time.Minute)
			c.mu.Unlock()
		}
	}
	if readErr == nil { // the site is down: an old icon beats none
		writeSiteIcon(w, old)
		return
	}
	http.Error(w, "not found", http.StatusNotFound)
}

// find reads the page, tries the icons it declares and then /favicon.ico.
func (c *siteIcons) find(ctx context.Context, page string) []byte {
	base, err := url.Parse(page)
	if err != nil {
		return nil
	}
	var candidates []string
	if body, final := c.get(ctx, page, 512<<10); body != nil {
		base = final
		candidates = declaredIcons(body, base)
	}
	candidates = append(candidates[:min(len(candidates), 4)], base.Scheme+"://"+base.Host+"/favicon.ico")
	for _, a := range candidates {
		var b []byte
		if data, ok := strings.CutPrefix(a, "data:"); ok {
			b = dataURL(data)
		} else {
			b, _ = c.get(ctx, a, 1<<20)
		}
		if imageType(b) != "" {
			return b
		}
	}
	return nil
}

func (c *siteIcons) get(ctx context.Context, address string, limit int64) ([]byte, *url.URL) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; homedash)")
	req.Header.Set("Accept", "text/html,image/*,*/*;q=0.5")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, nil
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	// Login pages often answer 401 or 403 and still declare an icon.
	if err != nil || (resp.StatusCode >= 400 && resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden) {
		return nil, nil
	}
	return b, resp.Request.URL
}

// declaredIcons lists <link rel="icon"> addresses, the best first.
func declaredIcons(page []byte, base *url.URL) []string {
	type icon struct {
		href  string
		score int
	}
	var found []icon
	z := html.NewTokenizer(bytes.NewReader(page))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		t := z.Token()
		if t.Data == "body" {
			break
		}
		attr := map[string]string{}
		for _, a := range t.Attr {
			attr[a.Key] = strings.TrimSpace(a.Val)
		}
		if t.Data == "base" && attr["href"] != "" {
			if u, err := base.Parse(attr["href"]); err == nil {
				base = u
			}
		}
		rel := " " + strings.ToLower(attr["rel"]) + " "
		touch := strings.Contains(rel, " apple-touch-icon")
		if t.Data != "link" || attr["href"] == "" || (!touch && !strings.Contains(rel, " icon ")) {
			continue
		}
		size, _, _ := strings.Cut(strings.ToLower(attr["sizes"]), "x")
		score, _ := strconv.Atoi(size)
		switch {
		case strings.Contains(attr["type"], "svg") || strings.HasSuffix(attr["href"], ".svg"):
			score = 1000
		case score > 256: // needlessly large
			score = 60
		case touch && score == 0:
			score = 50
		}
		href := attr["href"]
		if !strings.HasPrefix(href, "data:") {
			u, err := base.Parse(href)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
				continue
			}
			href = u.String()
		}
		found = append(found, icon{href, score})
	}
	out := make([]string, 0, len(found))
	for len(found) > 0 {
		best := 0
		for i := range found {
			if found[i].score > found[best].score {
				best = i
			}
		}
		out = append(out, found[best].href)
		found = append(found[:best], found[best+1:]...)
	}
	return out
}

func dataURL(s string) []byte {
	head, body, _ := strings.Cut(s, ",")
	if strings.HasSuffix(head, ";base64") {
		b, _ := base64.StdEncoding.DecodeString(body)
		return b
	}
	v, _ := url.PathUnescape(body)
	return []byte(v)
}

// imageType recognises pictures by content; servers often lie about favicons.
func imageType(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if t := http.DetectContentType(b); strings.HasPrefix(t, "image/") {
		return t
	}
	head := bytes.ToLower(b[:min(len(b), 1024)])
	if bytes.Contains(head, []byte("<svg")) && !bytes.Contains(head, []byte("<html")) {
		return "image/svg+xml"
	}
	return ""
}

func writeSiteIcon(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", imageType(b))
	w.Header().Set("Content-Security-Policy", fileCSP)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(b)
}
