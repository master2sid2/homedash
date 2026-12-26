package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/module"
	"github.com/master2sid2/homedash/internal/secret"
	"github.com/master2sid2/homedash/internal/source"
	"github.com/master2sid2/homedash/internal/store"

	"github.com/master2sid2/homedash/internal/render"
	"github.com/master2sid2/homedash/modules"
)

func service(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(t.Context(), filepath.Join(dir, "t.db"), secret.Key{File: filepath.Join(dir, "secret.key")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	reg, err := module.NewRegistry(modules.FS, dir)
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Store: st, Reg: reg, Engine: render.New(reg, source.New(reg)), Hub: NewHub()}
}

const tricky = "  two spaces\n\n# not a comment: 'x' \"y\" \\ {{ a }}\ntrailing \n\ttab\n"

func fullBoard(t *testing.T) *Service {
	s := service(t)
	a, err := s.Store.SaveAsset(t.Context(), "bg.gif", "image/gif", []byte("GIF89a..."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reg.SaveWidget("id: mine\nname: Mine\nview:\n  - type: text\n    text: |\n      {{ 1 + 1 }}\n", true); err != nil {
		t.Fatal(err)
	}
	bg := board.DefaultBackground()
	bg.Type, bg.Image, bg.Blur = "image", "/uploads/"+a.ID, 12
	_, err = s.CreatePage(t.Context(), actor{}, board.Page{Title: "D\u043e\u043c: 1", Slug: "2024", Grid: board.DefaultGrid(), Background: &bg, Items: []board.Item{
		{ID: "box", Widget: "heading", W: 6, H: 3, Style: board.ItemStyle{Fold: "closed"}},
		{ID: "in", Widget: "note", Parent: "box", X: 2, W: 4, H: 9, Options: map[string]any{"text": tricky}},
		{ID: "pi", Widget: "pihole", X: 6, W: 4, H: 2, Options: map[string]any{"url": "http://pi", "password": "hunter2", "n": 1.5, "yes": "no", "num": "007"}},
		{ID: "my", Widget: "mine", X: 6, Y: 2, W: 1, H: 1},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func pagesOf(t *testing.T, s *Service) string {
	t.Helper()
	pages, err := s.Store.Pages(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for i := range pages {
		pages[i].ID, pages[i].Version, pages[i].Position = 0, 0, 0
	}
	return string(raw(pages))
}

func load(t *testing.T, s *Service, src []byte, o importOptions) ImportReport {
	t.Helper()
	f, err := parseConfig(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := s.Import(t.Context(), actor{Name: "test"}, f, o)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func TestExportImport(t *testing.T) {
	a := fullBoard(t)
	full, err := a.Export(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	if json.Valid(full) {
		t.Error("the export fell back to JSON")
	}
	b := service(t)
	load(t, b, full, importOptions{Replace: true})
	if x, y := pagesOf(t, a), pagesOf(t, b); x != y {
		t.Errorf("the copy differs:\n%s\n%s", x, y)
	}
	if as, _ := b.Store.Assets(t.Context()); len(as) != 1 {
		t.Error("the picture is missing")
	}
	if _, ok := b.Reg.Widget("mine"); !ok {
		t.Error("the custom widget is missing")
	}

	// Without secrets: nothing leaks, the same board keeps its own.
	open, err := a.Export(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(open), "hunter2") {
		t.Fatal("the export shows a password")
	}
	before := pagesOf(t, a)
	if rep := load(t, a, open, importOptions{}); len(rep.Missing) != 0 || len(rep.Updated) != 1 {
		t.Errorf("report %+v", rep)
	}
	if pagesOf(t, a) != before {
		t.Error("an import of the own export changed the board")
	}
	files, _ := filepath.Glob(filepath.Join(a.Reg.Dir(), "backups", "*.yaml"))
	if len(files) != 1 {
		t.Fatalf("backups: %v", files)
	}
	if st, _ := os.Stat(files[0]); st.Mode().Perm() != 0o600 {
		t.Errorf("backup mode %v", st.Mode())
	}
	// The backup has its secrets encrypted: this board can read them, another cannot.
	kept, _ := os.ReadFile(files[0])
	if strings.Contains(string(kept), "hunter2") || !strings.Contains(string(kept), "enc:v1:") {
		t.Error("the backup shows a password")
	}
	if load(t, a, kept, importOptions{}); pagesOf(t, a) != before {
		t.Error("the own backup changed the board")
	}
	if rep := load(t, service(t), kept, importOptions{DryRun: true}); len(rep.Missing) != 1 {
		t.Errorf("a foreign backup: %+v", rep)
	}
	full, err = a.Export(t.Context(), true)
	if err != nil || !strings.Contains(string(full), "hunter2") {
		t.Fatalf("the full export lacks the password: %v", err)
	}
	if err := errors.Join(os.WriteFile(files[0], full, 0o600), a.SealBackups()); err != nil {
		t.Fatal(err)
	}
	kept, _ = os.ReadFile(files[0])
	if strings.Contains(string(kept), "hunter2") {
		t.Error("an old backup still shows a password")
	}
	if load(t, a, kept, importOptions{}); pagesOf(t, a) != before {
		t.Error("the encrypted old backup changed the board")
	}
	c := service(t)
	if rep := load(t, c, open, importOptions{DryRun: true}); len(rep.Missing) != 1 || len(rep.Created) != 1 {
		t.Errorf("dry run report %+v", rep)
	}
	if pagesOf(t, c) != "[]" {
		t.Error("a dry run changed the board")
	}
	if _, ok := c.Reg.Widget("mine"); ok {
		t.Error("a dry run wrote a widget")
	}
}

func TestImportRefuses(t *testing.T) {
	s := fullBoard(t)
	before := pagesOf(t, s)
	for name, src := range map[string]string{
		"not a config": "a: 1", "no version": "pages: []", "typo": "homedash: 1\npages: [{title: a, itms: []}]",
		"unknown widget": "homedash: 1\nwidgets: {good: \"id: good\\nname: G\\nview: [{type: text}]\"}\npages: [{title: a, items: [{widget: nope}]}]",
		"overlap":        "homedash: 1\npages: [{title: b, items: []}, {title: a, items: [{widget: note, x: 0, y: 0}, {widget: note, x: 0, y: 0}]}]",
		"same address":   "homedash: 1\npages: [{title: a, items: []}, {title: a, items: []}]",
		"in a note":      "homedash: 1\npages: [{title: a, items: [{id: n, widget: note, x: 0, y: 0}, {widget: note, parent: n, x: 0, y: 0, w: 1}]}]",
		"built-in":       "homedash: 1\nwidgets: {note: \"id: note\\nname: G\\nview: [{type: text}]\"}",
		"asset":          "homedash: 1\nassets: [{name: x, mime: text/html, data: " + base64.StdEncoding.EncodeToString([]byte("<script>")) + "}]",
	} {
		f, err := parseConfig([]byte(src), nil)
		if err == nil {
			_, err = s.Import(t.Context(), actor{}, f, importOptions{Replace: name != "asset"})
		}
		if !board.ErrInvalid(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, ok := s.Reg.Widget("good"); ok {
		t.Error("a refused import left a widget file")
	}
	if pagesOf(t, s) != before {
		t.Error("a refused import changed the board")
	}
}

func TestProvision(t *testing.T) {
	s := fullBoard(t)
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func() ProvisionFile {
		t.Helper()
		if err := s.Provision(t.Context(), dir); err != nil {
			t.Fatal(err)
		}
		if st := s.ProvisionStatus(); len(st) > 0 {
			return st[0]
		}
		return ProvisionFile{}
	}
	get := func(slug string) board.Page {
		pages, _ := s.Store.Pages(t.Context())
		if i := slices.IndexFunc(pages, func(p board.Page) bool { return p.Slug == slug }); i >= 0 {
			return pages[i]
		}
		return board.Page{}
	}
	secret := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(secret, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	text := "homedash: 1\npages:\n  - title: Net\n    items:\n      - {widget: heading, options: {text: \"${HD_NAME} $$5\"}}\n      - {widget: service, parent: i1, options: {name: a, url: http://a}}\n" +
		"      - {widget: pihole, options: {url: http://pi, password: \"${file:" + secret + "}\"}}\n"
	write("net.yaml", text)
	if st := run(); !strings.Contains(st.Error, "HD_NAME") || get("net").ID != 0 {
		t.Fatalf("missing variable: %+v", st)
	}
	t.Setenv("HD_NAME", "Rack")
	write("net.yaml", text+"\n")
	if st := run(); st.Error != "" {
		t.Fatal(st.Error)
	}
	p := get("net")
	byID := map[string]board.Item{}
	for _, it := range p.Items {
		byID[it.ID] = it
	}
	if !p.Locked || p.Source != "net.yaml" || byID["i1"].Options["text"] != "Rack $5" || byID["i2"].Parent != "i1" || board.RevealOptions(byID["i3"].Options)["password"] != "s3cret" {
		t.Errorf("page: %+v", p)
	}
	if !strings.Contains(string(raw(byID["i3"].Options)), "$secret") {
		t.Error("the password is not stored as a secret")
	}

	// The page belongs to the file.
	if _, err := s.SavePage(t.Context(), actor{}, p, 0); !errors.Is(err, errLocked) {
		t.Errorf("save: %v", err)
	}
	if err := s.DeletePage(t.Context(), actor{}, p.ID); !errors.Is(err, errLocked) {
		t.Errorf("delete: %v", err)
	}
	f, _ := parseConfig([]byte("homedash: 1\npages: [{title: Net, items: []}]"), nil)
	if _, err := s.Import(t.Context(), actor{}, f, importOptions{}); err == nil {
		t.Error("an import overwrote a provisioned page")
	}
	f, _ = parseConfig([]byte("homedash: 1\npages: [{title: Other, items: []}]"), nil)
	if rep, err := s.Import(t.Context(), actor{}, f, importOptions{Replace: true}); err != nil || len(rep.Deleted) != 1 || get("net").ID == 0 {
		t.Errorf("replace: %+v %v", rep, err)
	}

	// A broken edit keeps the page, "editable" opens it, a restart changes nothing.
	write("net.yaml", "homedash: 1\npages: [{title: Net, items: [{widget: nope}]}]")
	if st := run(); st.Error == "" || !get("net").Locked || len(get("net").Items) != 3 {
		t.Errorf("broken file: %+v", st)
	}
	write("net.yaml", "homedash: 1\neditable: true\n"+strings.TrimPrefix(text, "homedash: 1\n"))
	run()
	if p = get("net"); p.Locked {
		t.Fatal("still locked")
	}
	p.Title = "Mine"
	if _, err := s.SavePage(t.Context(), actor{}, p, 0); err != nil {
		t.Fatal(err)
	}
	s.provision = provisioner{}
	if run(); get("net").Title != "Mine" {
		t.Error("a restart undid an allowed edit")
	}
	// Renamed file, then no file: the page moves, then becomes ordinary.
	if err := os.Rename(filepath.Join(dir, "net.yaml"), filepath.Join(dir, "b.yaml")); err != nil {
		t.Fatal(err)
	}
	if st := run(); st.Error != "" || get("net").Source != "b.yaml" || get("net").ID != p.ID {
		t.Errorf("renamed: %+v %+v", st, get("net"))
	}
	_ = os.Remove(filepath.Join(dir, "b.yaml"))
	if run(); get("net").Source != "" || get("net").ID != p.ID {
		t.Error("the page of a deleted file must stay as an ordinary page")
	}
}

func TestDeletePageCleansUp(t *testing.T) {
	s := fullBoard(t)
	pages, _ := s.Store.Pages(t.Context())
	first := pages[0]
	other, err := s.CreatePage(t.Context(), actor{}, board.Page{Title: "B", Grid: board.DefaultGrid(), Icon: first.Background.Image})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePage(t.Context(), actor{}, other.ID); err != nil {
		t.Fatal(err)
	}
	if as, _ := s.Store.Assets(t.Context()); len(as) != 1 {
		t.Fatal("a picture in use was deleted")
	}
	if err := s.DeletePage(t.Context(), actor{}, first.ID); !errors.Is(err, store.ErrLastPage) {
		t.Errorf("last page: %v", err)
	}
	if _, err := s.CreatePage(t.Context(), actor{}, board.Page{Title: "C", Grid: board.DefaultGrid()}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePage(t.Context(), actor{}, first.ID); err != nil {
		t.Fatal(err)
	}
	if as, _ := s.Store.Assets(t.Context()); len(as) != 0 {
		t.Error("the picture of a deleted page stayed")
	}
}

func TestToYAML(t *testing.T) {
	texts := []string{"", " ", "a", "no", "NULL", "1", "0x1", "1e3", "-", "- a", "a: b", "a #b", "2026-01-02", "\u0434\u043e\u043c", "\U0001f3e0", "a\nb", "a\nb\n", "a\n\n b\n\n\nc\n", "a\nb \n", "\na\n", " a\nb\n", "a\r\nb\n", "a\tb\n",
		"a\n\tb\n", "{{ x }}", "'", "\"", "\\n", "<b>&", "\u2028", "~", "a\nb\n\n", "|", "a b: c", "@x", "%y", "...", "---\na\n", "a\n---\nb\n", tricky, "<<", "="}
	in := map[string]any{"list": texts, "nested": []any{[]any{1, []any{}}, map[string]any{}, map[string]any{"a": map[string]any{"b": []any{map[string]any{"c": nil, "d": true}}}}}}
	for i, s := range texts {
		if s != "" && !strings.Contains(s, "\n") {
			in[s] = i
		}
	}
	for _, s := range texts {
		for _, v := range []any{s, []string{s}, map[string]any{s: 1}, map[string]any{"k": map[string]string{"k": s}}} {
			if m, ok := v.(map[string]any); ok && strings.Contains(s, "\n") && m["k"] == nil {
				continue
			}
			if out, _ := configYAML(configFile{Version: 1, Settings: raw(v)}); json.Valid(out) {
				t.Errorf("not readable as YAML: %s", raw(v))
			}
		}
	}
	f := configFile{Version: 1, Settings: raw(in)}
	out, err := configYAML(f)
	if err != nil {
		t.Fatal(err)
	}
	if json.Valid(out) {
		y, _ := toYAML(raw(f))
		t.Errorf("fell back to JSON; YAML was:\n%s", y)
	}
}

func TestDocsPage(t *testing.T) {
	p, err := renderDocs()
	if err != nil {
		t.Fatal(err)
	}
	if p.Title == "" || len(p.Headings) < 8 || strings.Contains(string(p.Body), "<h1") || !strings.Contains(string(p.Body), "<table>") {
		t.Errorf("title %q, headings %v", p.Title, p.Headings)
	}
	for _, h := range p.Headings {
		if !strings.Contains(string(p.Body), `id="`+h.ID+`"`) || h.Text == "" {
			t.Errorf("dead link in the contents: %+v", h)
		}
	}
}
