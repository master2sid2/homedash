package store

import (
	"path/filepath"
	"testing"

	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/secret"
)

// A board of the previous version keeps its pages and items.
func TestUpgradeFromV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	now := migrations
	migrations = now[:1]
	s, err := Open(t.Context(), path, secret.Key{File: path + ".key"})
	migrations = now
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(t.Context(), `INSERT INTO pages (slug, title, icon, position, grid, version, updated_at) VALUES ('a', 'A', '', 0, '{"columns":["1fr"],"rows":["84px"],"gap":14,"padding":24}', 3, 1)`); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s, err = Open(t.Context(), path, secret.Key{File: path + ".key"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	pages, err := s.Pages(t.Context())
	if err != nil || len(pages) != 1 || pages[0].Title != "A" || pages[0].Version != 3 || pages[0].Locked {
		t.Fatalf("%+v %v", pages, err)
	}
	pages[0].Items = []board.Item{{ID: "h", Widget: "heading", W: 1, H: 1}, {ID: "n", Widget: "note", Parent: "h", W: 1, H: 1}}
	if _, err := s.CreatePage(t.Context(), board.Page{Title: "B", Slug: "b", Grid: pages[0].Grid, Items: pages[0].Items}); err != nil {
		t.Fatal(err)
	}
}
