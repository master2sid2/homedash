package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/master2sid2/homedash/internal/board"
)

func TestChosenFields(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"queries":{"total":10,"blocked":5,"percent_blocked":50},"clients":{"active":3}}`))
	}))
	defer api.Close()
	e := start(t, false)
	labels := func(body string) []string {
		var r struct {
			Blocks []struct{ Items []struct{ Label string } }
		}
		if err := json.Unmarshal([]byte(body), &r); err != nil || len(r.Blocks) != 1 {
			t.Fatalf("%v: %s", err, body)
		}
		var out []string
		for _, i := range r.Blocks[0].Items {
			out = append(out, i.Label)
		}
		return out
	}
	want := func(name, body string, l ...string) {
		if got := labels(body); !slices.Equal(got, l) {
			t.Errorf("%s: %v, want %v", name, got, l)
		}
	}
	item := `{"id":"p","widget":"pihole","w":4,"h":1,"options":{"url":"` + api.URL + `"},"style":{"fields":["Clients","Queries"]}}`
	e.call("PUT", "/api/pages/1", pageJSON(1, item), 200, ui)
	want("saved", e.call("GET", "/api/pages/1/items/p/render?lang=en", "", 200), "Clients", "Queries")
	want("translated", e.call("GET", "/api/pages/1/items/p/render?lang=ru", "", 200), "\u041a\u043b\u0438\u0435\u043d\u0442\u044b", "\u0417\u0430\u043f\u0440\u043e\u0441\u044b")
	draft := `{"page_id":1,"item_id":"p","widget":"pihole","options":{"url":"` + api.URL + `"},"fields":`
	want("draft", e.call("POST", "/api/render?lang=en", draft+`["Share"]}`, 200, ui), "Share")
	want("all", e.call("POST", "/api/render?lang=en", draft+`[]}`, 200, ui), "Queries", "Blocked", "Share", "Clients")

	many, _ := json.Marshal(slices.Repeat([]string{"x"}, 61))
	for _, key := range []string{"fields", "blocks"} {
		if b := e.call("PUT", "/api/pages/1", pageJSON(2, strings.Replace(item, `"fields":["Clients","Queries"]`, `"`+key+`":`+string(many), 1)), 422, ui); !strings.Contains(b, "style."+key) {
			t.Errorf("too many: %s", b)
		}
	}
}

func TestFieldsTravel(t *testing.T) {
	a := service(t)
	it := board.Item{ID: "p", Widget: "pihole", W: 4, H: 1, Style: board.ItemStyle{Blocks: []string{"stats"}, Fields: []string{"Share", "Queries"}}}
	if _, err := a.CreatePage(t.Context(), actor{}, board.Page{Title: "x", Grid: board.DefaultGrid(), Items: []board.Item{it}}); err != nil {
		t.Fatal(err)
	}
	src, err := a.Export(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	b := service(t)
	load(t, b, src, importOptions{Replace: true})
	if x, y := pagesOf(t, a), pagesOf(t, b); x != y || !strings.Contains(y, "Share") {
		t.Errorf("the copy differs:\n%s\n%s", x, y)
	}

	var f itemFields
	if err := json.Unmarshal([]byte(`{"fields":["Clients"],"blocks":["stats"]}`), &f); err != nil {
		t.Fatal(err)
	}
	f.apply(&it)
	if !slices.Equal(it.Style.Fields, []string{"Clients"}) || !slices.Equal(it.Style.Blocks, []string{"stats"}) {
		t.Errorf("assistant: %+v", it.Style)
	}
}

// A request is sent only when something on the screen needs it.
func TestUnusedRequests(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"session":{"sid":"s"},"queries":{},"clients":{},"history":[{"timestamp":1,"total":2}]}`))
	}))
	defer api.Close()
	e := start(t, false)
	draft := `{"widget":"pihole","options":{"url":"` + api.URL + `","password":"p"},"blocks":`
	for _, c := range []struct {
		blocks string
		want   []string
	}{
		{`[]`, []string{"/api/auth", "/api/stats/summary"}},
		{`["Queries chart"]`, []string{"/api/history"}}, // the login is cached
	} {
		asked = nil
		if b := e.call("POST", "/api/render?lang=en", draft+c.blocks+`}`, 200, ui); !strings.Contains(b, `"problems":[]`) {
			t.Error(b)
		}
		if !slices.Equal(asked, c.want) {
			t.Errorf("%s: %v", c.blocks, asked)
		}
	}
}
