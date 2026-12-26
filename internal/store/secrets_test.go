package store

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/secret"
)

func passwordOf(t *testing.T, s *Store) any {
	t.Helper()
	pages, err := s.Pages(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return board.RevealOptions(pages[0].Items[0].Options)["password"]
}

func TestSecretsAreEncrypted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")
	key := path + ".key"
	// A database of an older version, with plain text in a widget and in the history.
	s, err := open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	const item = `{"password":{"$secret":"hunter2-plain"},"url":"http://a"}`
	for _, q := range []string{
		`INSERT INTO pages (id, slug, title, position, grid, updated_at) VALUES (1, 'a', 'A', 1, '{"columns":["1fr"],"rows":["84px"],"gap":14,"padding":24}', 1)`,
		`INSERT INTO items (id, page_id, widget, x, y, w, h, options) VALUES ('i', 1, 'pihole', 0, 0, 1, 1, '` + item + `')`,
		`INSERT INTO revisions (page_id, created_at, actor, snapshot) VALUES (1, 1, 'x', '{"title":"A","grid":{"columns":["1fr"],"rows":["84px"],"gap":14,"padding":24},"items":[{"id":"i","widget":"pihole","w":1,"h":1,"options":` + item + `}]}')`,
	} {
		if _, err := s.db.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Close()

	if s, err = Open(t.Context(), path, secret.Key{File: key}); err != nil {
		t.Fatal(err)
	}
	if got := passwordOf(t, s); got != "hunter2-plain" {
		t.Errorf("after the upgrade: %v", got)
	}
	if _, err := s.RestoreRevision(t.Context(), 1, 1, "x"); err != nil {
		t.Fatal(err)
	}
	if got := passwordOf(t, s); got != "hunter2-plain" {
		t.Errorf("after a restore: %v", got)
	}
	files, _ := filepath.Glob(path + "*")
	for _, f := range files {
		if b, _ := os.ReadFile(f); bytes.Contains(b, []byte("hunter2-plain")) {
			t.Errorf("%s holds the password as plain text", f)
		}
	}
	_ = s.Close()
	if st, err := os.Stat(key); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v %v", st, err)
	}

	// The same key as text, for example from the environment.
	text, _ := os.ReadFile(key)
	if s, err = Open(t.Context(), path, secret.Key{Text: string(text)}); err != nil {
		t.Fatal(err)
	}
	if got := passwordOf(t, s); got != "hunter2-plain" {
		t.Errorf("with the key as text: %v", got)
	}
	_ = s.Close()

	// Another key or none: refuse to start instead of losing the passwords.
	other := path + ".other"
	if err := os.WriteFile(other, bytes.Repeat([]byte("x"), 40), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, k := range []secret.Key{{File: other}, {File: path + ".none"}, {Text: strings.Repeat("y", 40)}, {Text: "short"}} {
		if s, err := Open(t.Context(), path, k); err == nil {
			_ = s.Close()
			t.Errorf("opened with %v", k)
		}
	}
	if err := ForgetSecrets(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(t.Context(), path, secret.Key{File: other}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if got := passwordOf(t, s); got != "" {
		t.Errorf("after a reset: %v", got)
	}
}
