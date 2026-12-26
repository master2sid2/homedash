package server

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/module"
	"github.com/master2sid2/homedash/internal/render"
	"github.com/master2sid2/homedash/internal/secret"
	"github.com/master2sid2/homedash/internal/source"
	"github.com/master2sid2/homedash/internal/store"
	"github.com/master2sid2/homedash/modules"
	"github.com/master2sid2/homedash/web"
)

type env struct {
	*testing.T
	srv *httptest.Server
	st  *store.Store
	dir string
}

func start(t *testing.T, readOnly bool) env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(t.Context(), filepath.Join(dir, "t.db"), secret.Key{File: filepath.Join(dir, "secret.key")})
	if err != nil {
		t.Fatal(err)
	}
	reg, err := module.NewRegistry(modules.FS, dir)
	if err != nil {
		t.Fatal(err)
	}
	static, _ := fs.Sub(web.FS, "static")
	svc := &Service{Store: st, Reg: reg, Engine: render.New(reg, source.New(reg)), Hub: NewHub()}
	if _, err := st.CreatePage(t.Context(), board.Page{Title: "Home", Slug: "home", Grid: board.DefaultGrid()}); err != nil {
		t.Fatal(err)
	}
	h, err := New(Config{Service: svc, Static: static, IconDir: dir, ReadOnly: readOnly, AllowedHosts: []string{"dash.lan"}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(func() { srv.Close(); _ = st.Close() })
	return env{t, srv, st, dir}
}

// call sends a request; header is "Name: value" pairs.
func (e env) call(method, path, body string, want int, header ...string) string {
	e.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, e.srv.URL+path, strings.NewReader(body))
	if err != nil {
		e.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "text/html, application/json")
	for _, h := range header {
		k, v, _ := strings.Cut(h, ": ")
		if k == "Host" {
			req.Host = v
		}
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		e.Errorf("%s %s: status %d, want %d: %.300s", method, path, resp.StatusCode, want, b)
	}
	return string(b)
}

const ui = "X-HomeDash-CSRF: 1"

func pageJSON(version int, items string) string {
	g, _ := json.Marshal(board.DefaultGrid())
	v, _ := json.Marshal(version)
	return `{"title":"Home","slug":"home","version":` + string(v) + `,"grid":` + string(g) + `,"items":[` + items + `]}`
}

func TestGuards(t *testing.T) {
	e := start(t, false)
	e.call("POST", "/api/pages", `{"title":"x"}`, 403)
	e.call("POST", "/api/pages", `{"title":"x"}`, 403, ui, "Sec-Fetch-Site: cross-site")
	e.call("GET", "/api/state", "", 421, "Host: evil.example")
	e.call("GET", "/api/state", "", 200, "Host: dash.lan")
	e.call("POST", "/mcp", `{}`, 401)
	e.call("GET", "/api/state", "", 401, "Authorization: Bearer nope")
	if b := e.call("GET", "/nope", "", 404); !strings.Contains(b, "<html") {
		t.Error("unknown page is not HTML")
	}
	if b := e.call("GET", "/api/nope", "", 404); !strings.Contains(b, `"not_found"`) {
		t.Error("unknown API path is not a JSON error")
	}
	if b := e.call("POST", "/", "", 405); !strings.Contains(b, "HomeDash") {
		t.Error("405 has no styled page")
	}
}

func TestReadOnlyAndScopes(t *testing.T) {
	e := start(t, true)
	_, read, _ := e.st.CreateToken(t.Context(), "r", "read")
	_, write, _ := e.st.CreateToken(t.Context(), "w", "write")
	e.call("POST", "/api/pages", `{"title":"x"}`, 403, ui)
	e.call("GET", "/api/tokens", "", 403)
	e.call("POST", "/api/pages", `{"title":"x"}`, 403, "Authorization: Bearer "+read)
	e.call("POST", "/api/pages", `{"title":"x"}`, 200, "Authorization: Bearer "+write)
	e.call("POST", "/api/tokens", `{"name":"a","scope":"write"}`, 403, "Authorization: Bearer "+write)
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	accept := "Accept: application/json, text/event-stream"
	if b := e.call("POST", "/mcp", list, 200, "Authorization: Bearer "+read, accept); strings.Contains(b, "add_item") || !strings.Contains(b, "get_board") {
		t.Error("read token has the wrong MCP tools")
	}
	if b := e.call("POST", "/mcp", list, 200, "Authorization: Bearer "+write, accept); !strings.Contains(b, "add_item") {
		t.Error("write token cannot write over MCP")
	}
}

func TestSecretsAndHistory(t *testing.T) {
	e := start(t, false)
	item := func(id, opts, extra string) string {
		return `{"id":"` + id + `","widget":"pihole","x":0,"y":0,"w":2,"h":2` + extra + `,"options":` + opts + `}`
	}
	b := e.call("PUT", "/api/pages/1", pageJSON(1, item("a", `{"password":"hunter2"}`, "")), 200, ui)
	if strings.Contains(b, "hunter2") || !strings.Contains(b, `{"$secret":true}`) {
		t.Errorf("secret is not masked: %s", b)
	}
	e.call("PUT", "/api/pages/1", pageJSON(1, ""), 409, ui)
	dup := strings.Replace(item("b", `{"password":{"$secret":true}}`, `,"copy_of":"a"`), `"x":0`, `"x":4`, 1)
	e.call("PUT", "/api/pages/1", pageJSON(2, item("a", `{"password":{"$secret":true}}`, "")+","+dup), 200, ui)
	p, _ := e.st.Page(t.Context(), 1)
	for _, it := range p.Items {
		if board.RevealOptions(it.Options)["password"] != "hunter2" {
			t.Errorf("item %s lost its secret: %v", it.ID, it.Options)
		}
	}
	e.call("PUT", "/api/pages/1", pageJSON(3, item("a", `{}`, "")+","+item("b", `{}`, "")), 422, ui) // overlap
	e.call("PUT", "/api/pages/1", pageJSON(3, ""), 200, ui)
	revs, _ := e.st.Revisions(t.Context(), 1)
	if len(revs) != 3 || revs[0].Items != 2 {
		t.Fatalf("revisions: %+v", revs)
	}
	p, err := e.st.RestoreRevision(t.Context(), 1, revs[0].ID, "test")
	if err != nil || len(p.Items) != 2 || board.RevealOptions(p.Items[0].Options)["password"] != "hunter2" {
		t.Errorf("restore: %v %+v", err, p.Items)
	}
	e.call("DELETE", "/api/pages/1", "", 409, ui)
}

func TestModules(t *testing.T) {
	e := start(t, false)
	src := `{"yaml":"id: mine\nname: Mine\nview:\n  - {type: text, text: hi}\n"}`
	e.call("POST", "/api/widgets", src, 200, ui)
	e.call("POST", "/api/widgets", src, 409, ui)
	e.call("POST", "/api/widgets", strings.Replace(src, "id: mine", "id: ../x", 1), 422, ui)
	e.call("POST", "/api/widgets", strings.Replace(src, "id: mine", "id: clock", 1), 409, ui)
	e.call("DELETE", "/api/widgets/clock", "", 409, ui)
	if err := os.WriteFile(filepath.Join(e.dir, "widgets", "bad.yaml"), []byte("id: bad\nwat: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.call("DELETE", "/api/widgets/mine", "", 204, ui) // reloads the directory
	if b := e.call("GET", "/api/widgets?lang=ru", "", 200); !strings.Contains(b, "widgets/bad.yaml") {
		t.Error("broken file is not reported")
	}
	for _, p := range []string{"/plugins/aurora/..%2f..%2fmodules.go", "/plugins/nope/effect.js"} {
		e.call("GET", p, "", 404)
	}
	e.call("GET", "/plugins/aurora/effect.js", "", 200)
}

func TestDependentRequestsAndErrors(t *testing.T) {
	e := start(t, false)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			_, _ = io.WriteString(w, `{"sid":"42"}`)
			return
		}
		if r.Header.Get("X-Sid") != "42" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"n":1234567.5}`)
	}))
	defer api.Close()
	run := func(yaml string) string {
		b, _ := json.Marshal(map[string]string{"yaml": "id: t\nname: T\n" + yaml})
		return e.call("POST", "/api/widgets/preview", string(b), 200, ui)
	}
	out := run("data:\n  auth: {url: " + api.URL + "/login}\n  v: {url: " + api.URL + "/v, headers: {X-Sid: '{{ auth.sid }}'}}\nview:\n  - {type: hero, value: '{{ number(v.n, 1) }}'}\n")
	if !strings.Contains(out, "1,234,567.5") {
		t.Errorf("chained request: %s", out)
	}
	if out = run("data:\n  a: {url: 'http://x/{{ b }}'}\n  b: {url: 'http://x/{{ a }}'}\nview: [{type: text}]\n"); !strings.Contains(out, "circle") {
		t.Errorf("cycle: %s", out)
	}
	if out = run("data:\n  a: {url: 'http://127.0.0.1:1/?key=TOPSECRET'}\nview: [{type: text}]\n"); !strings.Contains(out, "refused") || strings.Contains(out, "TOPSECRET") {
		t.Errorf("error text: %s", out)
	}
}

func TestSiteIcon(t *testing.T) {
	e := start(t, false)
	png := "\x89PNG\r\n\x1a\n0000"
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `<html><head><link rel="shortcut icon" href="small.ico"><link rel="icon" sizes="64x64" href="big.png"></head>`)
		case "/app/big.png":
			_, _ = io.WriteString(w, png)
		case "/none/":
			_, _ = io.WriteString(w, "<html></html>")
		default:
			_, _ = io.WriteString(w, "<html>a login page instead of an icon</html>")
		}
	}))
	defer site.Close()
	b, _ := json.Marshal(map[string]any{"widget": "links", "options": map[string]any{"text": "App " + site.URL + "/app/?key=SECRET"}})
	var r render.Result
	if err := json.Unmarshal([]byte(e.call("POST", "/api/render", string(b), 200, ui)), &r); err != nil {
		t.Fatal(err)
	}
	icon := r.Blocks[0].Items[0].Icon
	if got := e.call("GET", icon, "", 200); got != png {
		t.Errorf("icon: %q", got)
	}
	parts := strings.Split(icon, "/")
	e.call("GET", "/site-icon/"+parts[2]+"/aHR0cDovL290aGVyLw", "", 404) // not signed
	s := newSiteIcons(t.TempDir())
	if s.find(t.Context(), site.URL+"/none/") != nil {
		t.Error("an HTML page was taken for an icon")
	}
	if s.address("javascript:alert(1)") != "" {
		t.Error("only web links have icons")
	}
	e.call("GET", "/streams/unknown", "", 404)
}
