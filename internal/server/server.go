// Package server is the HTTP side of HomeDash: the UI, the REST API, live
// updates and the MCP endpoint for AI assistants.
package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/i18n"
	"github.com/master2sid2/homedash/internal/logging"
	"github.com/master2sid2/homedash/internal/module"
	"github.com/master2sid2/homedash/internal/store"
	"github.com/master2sid2/homedash/internal/version"
)

// Config configures the server.
type Config struct {
	Service      *Service
	Static       fs.FS
	StaticDev    bool // read files on every request, no caching
	IconDir      string
	AccessLog    *logging.AccessLog
	TrustProxy   bool
	AllowedHosts []string // besides localhost and IP addresses; "*" = any
	ReadOnly     bool     // the web page cannot change anything; tokens still can
}

// Server handles HTTP requests.
type Server struct {
	Config
	icons    *iconCache
	sites    *siteIcons
	errorTpl *template.Template
	stop     chan struct{}
	handler  http.Handler
}

const csrfHeader = "X-HomeDash-CSRF"

// New builds the server.
func New(cfg Config) (*Server, error) {
	raw, err := fs.ReadFile(cfg.Static, "error.html")
	if err != nil {
		return nil, err
	}
	tpl, err := template.New("error").Parse(string(raw))
	if err != nil {
		return nil, err
	}
	s := &Server{Config: cfg, errorTpl: tpl, icons: newIconCache(cfg.IconDir), sites: newSiteIcons(cfg.IconDir), stop: make(chan struct{})}
	cfg.Service.Engine.SiteIcon = s.sites.address
	s.handler = s.routes()
	return s, nil
}

// Shutdown ends long-lived event streams.
func (s *Server) Shutdown() { close(s.stop) }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

type ctxKey int

const (
	tokenKey ctxKey = iota
	requestIDKey
)

func tokenOf(ctx context.Context) *store.Token {
	t, _ := ctx.Value(tokenKey).(*store.Token)
	return t
}

func actorOf(r *http.Request) actor {
	if t := tokenOf(r.Context()); t != nil {
		return actor{Name: "token: " + t.Name}
	}
	c := r.Header.Get("X-HomeDash-Client")
	if !requestIDRe.MatchString(c) {
		c = ""
	}
	return actor{Name: "browser", Client: c}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	s.apiRoutes(mux)
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /i18n/{file}", s.catalog)
	mux.HandleFunc("GET /icons/{set}/{name}", s.icons.serve)
	mux.HandleFunc("GET /site-icon/{sig}/{page}", s.sites.serve)
	mux.HandleFunc("GET /streams/{id}", s.stream)
	mux.HandleFunc("GET /plugins/{id}/{file...}", s.pluginFile)
	mux.HandleFunc("GET /uploads/{id}", s.upload)
	mux.HandleFunc("GET /static/", s.static)
	mux.Handle("/mcp", s.mcpHandler())
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		s.writeError(w, r, http.StatusNotFound, "not_found", "there is no such API method", nil)
	})
	mux.HandleFunc("/", s.page)

	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.writeError(w, r, http.StatusForbidden, "cross_origin", "cross-origin request refused", nil)
	}))
	var h http.Handler = mux
	h = s.authorize(h)
	h = cop.Handler(h)
	h = s.checkHost(h)
	h = s.securityHeaders(h)
	h = s.recoverer(h)
	return s.accessLog(h)
}

// authorize handles the two kinds of callers: the web page (no login by
// design) and API tokens.
func (s *Server) authorize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		safe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			t, err := s.Service.Store.CheckToken(r.Context(), strings.TrimSpace(h[len("Bearer "):]))
			if err != nil {
				if !errors.Is(err, store.ErrNotFound) {
					s.fail(w, r, err)
					return
				}
				w.Header().Set("WWW-Authenticate", `Bearer realm="homedash"`)
				s.writeError(w, r, http.StatusUnauthorized, "bad_token", "unknown or revoked token", nil)
				return
			}
			if !safe && t.Scope != store.ScopeWrite && r.URL.Path != "/mcp" { // MCP offers read tools only
				s.writeError(w, r, http.StatusForbidden, "read_token", "this token can only read", nil)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tokenKey, &t)))
			return
		}
		if r.URL.Path == "/mcp" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="homedash"`)
			s.writeError(w, r, http.StatusUnauthorized, "token_required", "send Authorization: Bearer <token>", nil)
			return
		}
		if !safe && strings.HasPrefix(r.URL.Path, "/api/") {
			if r.Header.Get(csrfHeader) != "1" {
				s.writeError(w, r, http.StatusForbidden, "csrf", "missing "+csrfHeader+" header", nil)
				return
			}
			if s.ReadOnly {
				s.writeError(w, r, http.StatusForbidden, "read_only", "the board is read-only", nil)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// checkHost stops DNS rebinding: without it any web site could reach an open
// board in the home network through the visitor's browser.
func (s *Server) checkHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" && !s.hostAllowed(r.Host) {
			slog.Warn("host refused", "host", r.Host, "hint", "add it to -allowed-hosts / HOMEDASH_ALLOWED_HOSTS")
			s.writeError(w, r, http.StatusMisdirectedRequest, "host_not_allowed", "this host name is not listed in HOMEDASH_ALLOWED_HOSTS", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) hostAllowed(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	return slices.ContainsFunc(s.AllowedHosts, func(a string) bool {
		if suffix, ok := strings.CutPrefix(a, "*."); ok {
			return strings.HasSuffix(host, "."+strings.ToLower(suffix))
		}
		return a == "*" || strings.EqualFold(a, host)
	})
}

const csp = "default-src 'self'; script-src 'self'; style-src 'self'; font-src 'self'; connect-src 'self'; " +
	"img-src 'self' data: blob: http: https:; frame-src http: https:; frame-ancestors 'self'; base-uri 'self'; form-action 'self' http: https:; object-src 'none'"

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler { //nolint:errorlint // sentinel compared as documented
				panic(v)
			}
			slog.Error("panic", "method", r.Method, "uri", redactURI(r.URL.RequestURI()), "panic", v, "stack", string(debug.Stack()))
			if sw, ok := w.(*statusWriter); !ok || sw.status == 0 {
				s.writeError(w, r, http.StatusInternalServerError, "internal", "internal error", nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

func (w *statusWriter) Flush() { _ = http.NewResponseController(w.ResponseWriter).Flush() }

// Unwrap lets http.ResponseController reach the real writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

var requestIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := r.Header.Get("X-Request-ID")
		if !requestIDRe.MatchString(id) {
			id = strings.ToLower(rand.Text()[:12])
		}
		w.Header().Set("X-Request-ID", id)
		sw := &statusWriter{ResponseWriter: w}
		ip := s.clientIP(r)
		defer func() {
			if r.URL.Path == "/healthz" && sw.status == http.StatusOK && (ip == "127.0.0.1" || ip == "::1") {
				return
			}
			if strings.HasPrefix(r.URL.Path, "/streams/") && sw.status < http.StatusBadRequest { // several frames a second
				return
			}
			s.AccessLog.Log(&logging.AccessEntry{Time: start, RemoteIP: ip, Method: r.Method, URI: redactURI(r.URL.RequestURI()), Proto: r.Proto,
				Status: sw.status, Bytes: sw.bytes, Referer: redactURI(r.Referer()), UserAgent: r.UserAgent()})
		}()
		next.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

func (s *Server) clientIP(r *http.Request) string {
	if s.TrustProxy {
		first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ",")
		for _, v := range []string{first, r.Header.Get("X-Real-IP")} {
			if a, err := netip.ParseAddr(strings.TrimSpace(v)); err == nil {
				return a.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func redactURI(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery == "" {
		return raw
	}
	q := u.Query()
	hit := false
	for _, k := range []string{"token", "code", "state", "password", "secret", "key"} {
		if q.Has(k) {
			q.Set(k, "REDACTED")
			hit = true
		}
	}
	if hit {
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// --- errors ---

func wantsJSON(r *http.Request) bool {
	if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp" || strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return true
	}
	accept := r.Header.Get("Accept")
	return strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html")
}

// writeError is the only way handlers report errors.
func (s *Server) writeError(w http.ResponseWriter, r *http.Request, status int, code, msg string, details any) {
	w.Header().Set("Cache-Control", "no-store")
	if wantsJSON(r) {
		body := map[string]any{"error": msg, "code": code}
		if details != nil {
			body["details"] = details
		}
		writeJSON(w, status, body)
		return
	}
	lang := i18n.Match(r.Header.Get("Accept-Language"))
	key := "error_page." + strconv.Itoa(status)
	if i18n.T(i18n.Default, key+".title") == key+".title" {
		key = "error_page.500"
	}
	id := ""
	if status >= 500 {
		id, _ = r.Context().Value(requestIDKey).(string)
	}
	var buf bytes.Buffer
	if err := s.errorTpl.Execute(&buf, map[string]any{
		"Lang": lang, "Status": status, "Title": i18n.T(lang, key+".title"), "Text": i18n.T(lang, key+".text"),
		"Home": i18n.T(lang, "error_page.home"), "Retry": i18n.T(lang, "error_page.retry"), "CanRetry": status >= 500 || status == 429, "RequestID": id,
	}); err != nil {
		http.Error(w, msg, status)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = buf.WriteTo(w)
	}
}

// fail maps domain errors to responses.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if ve, ok := errors.AsType[*board.ValidationError](err); ok {
		s.writeError(w, r, http.StatusUnprocessableEntity, "invalid", ve.Error(), map[string]any{"problems": ve.Problems})
		return
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		s.writeError(w, r, http.StatusRequestEntityTooLarge, "too_large", "the request is too large", nil)
		return
	}
	if he, ok := errors.AsType[*httpError](err); ok {
		s.writeError(w, r, he.status, he.code, he.msg, nil)
		return
	}
	for _, m := range []struct {
		err    error
		status int
		code   string
	}{
		{store.ErrNotFound, http.StatusNotFound, "not_found"}, {module.ErrNotFound, http.StatusNotFound, "no_module"},
		{store.ErrConflict, http.StatusConflict, "conflict"}, {store.ErrLastPage, http.StatusConflict, "last_page"},
		{store.ErrSlug, http.StatusConflict, "slug_taken"}, {module.ErrExists, http.StatusConflict, "widget_exists"},
		{module.ErrBuiltin, http.StatusConflict, "builtin"},
	} {
		if errors.Is(err, m.err) {
			s.writeError(w, r, m.status, m.code, err.Error(), nil)
			return
		}
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	s.writeError(w, r, http.StatusInternalServerError, "internal", "internal error", nil)
}

type httpError struct {
	status    int
	code, msg string
}

func (e *httpError) Error() string { return e.msg }

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		slog.Error("encode response", "error", err)
		status, b = http.StatusInternalServerError, []byte(`{"error":"internal error","code":"internal"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func readJSON(w http.ResponseWriter, r *http.Request, into any) error {
	if ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); strings.TrimSpace(ct) != "application/json" {
		return &httpError{http.StatusUnsupportedMediaType, "json_only", "send application/json"}
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	d.DisallowUnknownFields()
	err := d.Decode(into)
	if err == nil {
		if _, extra := d.Token(); !errors.Is(extra, io.EOF) {
			err = errors.New("unexpected data after the JSON body")
		}
	}
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return err
	}
	return &httpError{http.StatusBadRequest, "bad_json", "bad JSON: " + err.Error()}
}

// --- pages and files ---

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.Service.Store.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": version.Get()})
}

func (s *Server) catalog(w http.ResponseWriter, r *http.Request) {
	c := i18n.Get(strings.TrimSuffix(r.PathValue("file"), ".json"))
	if c == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("ETag", c.ETag)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(c.JSON))
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	s.serveFile(w, r, strings.TrimPrefix(path.Clean(r.URL.Path), "/static/"), http.StatusOK)
}

func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, name string, status int) {
	b, err := fs.ReadFile(s.Static, name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	sum := sha256.Sum256(b)
	w.Header().Set("Cache-Control", "no-cache") // always revalidated by ETag
	if strings.HasSuffix(name, ".woff2") {
		w.Header().Set("Content-Type", "font/woff2")
		w.Header().Set("Cache-Control", "public, max-age=604800")
	}
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write(b)
		return
	}
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:8])+`"`)
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
}

// page serves the UI. Unknown paths get it with status 404 and show the
// "not found" view.
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		s.writeError(w, r, http.StatusMethodNotAllowed, "method", "method not allowed", nil)
		return
	}
	if r.URL.Path == "/favicon.ico" {
		http.Redirect(w, r, "/static/favicon.svg", http.StatusFound)
		return
	}
	status := http.StatusNotFound
	if r.URL.Path == "/" {
		status = http.StatusOK
	} else if slug, ok := strings.CutPrefix(r.URL.Path, "/p/"); ok {
		pages, err := s.Service.Store.Pages(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if slices.ContainsFunc(pages, func(p board.Page) bool { return p.Slug == slug }) {
			status = http.StatusOK
		}
	}
	if status != http.StatusOK && wantsJSON(r) {
		s.writeError(w, r, status, "not_found", "not found", nil)
		return
	}
	s.serveFile(w, r, "index.html", status)
}

func (s *Server) pluginFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	b, err := s.Service.Reg.OpenPlugin(r.PathValue("id"), name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	sum := sha256.Sum256(b)
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sum[:8]))
	http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(b))
}

const fileCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox"

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	mime, data, err := s.Service.Store.AssetData(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Security-Policy", fileCSP)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // the id is a content hash
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}
