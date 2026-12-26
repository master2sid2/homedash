// Package store keeps the whole configuration in one SQLite file.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite" // database driver

	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/secret"
)

// Errors returned to callers.
var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("changed by someone else")
	ErrLastPage = errors.New("the last page cannot be deleted")
	ErrSlug     = errors.New("slug is already used")
)

const keepRevisions = 50

var migrations = []string{
	`CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	CREATE TABLE pages (
		id INTEGER PRIMARY KEY AUTOINCREMENT, slug TEXT NOT NULL UNIQUE, title TEXT NOT NULL, icon TEXT NOT NULL DEFAULT '',
		position INTEGER NOT NULL, version INTEGER NOT NULL DEFAULT 1, grid TEXT NOT NULL, background TEXT,
		updated_at INTEGER NOT NULL);
	CREATE TABLE items (
		id TEXT NOT NULL, page_id INTEGER NOT NULL REFERENCES pages(id) ON DELETE CASCADE, widget TEXT NOT NULL,
		title TEXT NOT NULL DEFAULT '', icon TEXT NOT NULL DEFAULT '', href TEXT NOT NULL DEFAULT '',
		x INTEGER NOT NULL, y INTEGER NOT NULL, w INTEGER NOT NULL, h INTEGER NOT NULL,
		options TEXT NOT NULL DEFAULT '{}', style TEXT NOT NULL DEFAULT '{}', PRIMARY KEY (page_id, id));
	CREATE TABLE revisions (
		id INTEGER PRIMARY KEY AUTOINCREMENT, page_id INTEGER NOT NULL REFERENCES pages(id) ON DELETE CASCADE,
		created_at INTEGER NOT NULL, actor TEXT NOT NULL, snapshot TEXT NOT NULL);
	CREATE INDEX revisions_page ON revisions(page_id, id);
	CREATE TABLE tokens (
		id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, hash TEXT NOT NULL UNIQUE, prefix TEXT NOT NULL,
		scope TEXT NOT NULL, created_at INTEGER NOT NULL, last_used_at INTEGER NOT NULL DEFAULT 0);
	CREATE TABLE assets (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, mime TEXT NOT NULL, size INTEGER NOT NULL, data BLOB NOT NULL,
		created_at INTEGER NOT NULL);`,
	`ALTER TABLE items ADD COLUMN parent TEXT NOT NULL DEFAULT '';
	ALTER TABLE pages ADD COLUMN source TEXT NOT NULL DEFAULT '';
	ALTER TABLE pages ADD COLUMN locked INTEGER NOT NULL DEFAULT 0;`,
	// Secrets are encrypted (see unlock). The number keeps older programs from
	// taking the sealed text for a password.
	`SELECT 1;`,
}

// Store is the SQLite storage.
type Store struct {
	db  *sql.DB
	box *secret.Box
}

// Open opens (and migrates) the database file. The key encrypts the secrets of
// the widgets; a missing key file is created for a new database.
func Open(ctx context.Context, path string, key secret.Key) (*Store, error) {
	s, err := open(ctx, path)
	if err != nil {
		return nil, err
	}
	if err := s.unlock(ctx, key); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func open(ctx context.Context, path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=secure_delete(1)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Ping checks the database.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *Store) migrate(ctx context.Context) error {
	var v int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > len(migrations) {
		return fmt.Errorf("schema version %d is newer than this program", v)
	}
	for i := v; i < len(migrations); i++ {
		if err := s.tx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1))
			return err
		}); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	return nil
}

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func toJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // plain data structures always marshal
	}
	return string(b)
}

// Settings returns the stored settings over the defaults.
func (s *Store) Settings(ctx context.Context) (board.Settings, error) {
	out := board.DefaultSettings()
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='board'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal([]byte(raw), &out)
}

// SaveSettings replaces the settings.
func (s *Store) SaveSettings(ctx context.Context, v board.Settings) error {
	return saveSettings(ctx, s.db, v)
}

type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

const pageCols = "id,slug,title,icon,position,version,grid,background,source,locked"

func scanPage(sc interface{ Scan(...any) error }) (board.Page, error) {
	var p board.Page
	var grid string
	var bg sql.NullString
	if err := sc.Scan(&p.ID, &p.Slug, &p.Title, &p.Icon, &p.Position, &p.Version, &grid, &bg, &p.Source, &p.Locked); err != nil {
		return p, err
	}
	p.Items = []board.Item{}
	if err := json.Unmarshal([]byte(grid), &p.Grid); err != nil {
		return p, err
	}
	if bg.Valid {
		if err := json.Unmarshal([]byte(bg.String), &p.Background); err != nil {
			return p, err
		}
	}
	return p, nil
}

// Pages returns every page with its items.
func (s *Store) Pages(ctx context.Context) ([]board.Page, error) { return s.loadPages(ctx, s.db, 0) }

// Page returns one page.
func (s *Store) Page(ctx context.Context, id int64) (board.Page, error) {
	return s.loadPage(ctx, s.db, id)
}

func (s *Store) loadPage(ctx context.Context, q querier, id int64) (board.Page, error) {
	ps, err := s.loadPages(ctx, q, id)
	if err != nil {
		return board.Page{}, err
	}
	if len(ps) == 0 {
		return board.Page{}, ErrNotFound
	}
	return ps[0], nil
}

func (s *Store) loadPages(ctx context.Context, q querier, id int64) ([]board.Page, error) {
	pages := []board.Page{}
	rows, err := q.QueryContext(ctx, "SELECT "+pageCols+" FROM pages WHERE ?1=0 OR id=?1 ORDER BY position,id", id)
	if err != nil {
		return nil, err
	}
	index := map[int64]int{}
	for rows.Next() {
		p, err := scanPage(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		index[p.ID] = len(pages)
		pages = append(pages, p)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	rows, err = q.QueryContext(ctx, "SELECT page_id,id,widget,parent,title,icon,href,x,y,w,h,options,style FROM items WHERE ?1=0 OR page_id=?1 ORDER BY parent,y,x", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pid int64
		var it board.Item
		var opts, style string
		if err := rows.Scan(&pid, &it.ID, &it.Widget, &it.Parent, &it.Title, &it.Icon, &it.Href, &it.X, &it.Y, &it.W, &it.H, &opts, &style); err != nil {
			return nil, err
		}
		if opts, err = s.open(opts); err != nil {
			return nil, fmt.Errorf("widget %s: %w", it.ID, err)
		}
		if err := errors.Join(json.Unmarshal([]byte(opts), &it.Options), json.Unmarshal([]byte(style), &it.Style)); err != nil {
			return nil, err
		}
		p := &pages[index[pid]]
		p.Items = append(p.Items, it)
	}
	return pages, rows.Err()
}

func bgValue(b *board.Background) any {
	if b == nil {
		return nil
	}
	return toJSON(b)
}

func slugErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "pages.slug") {
		return ErrSlug
	}
	return err
}

func (s *Store) writeItems(ctx context.Context, tx *sql.Tx, p board.Page) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM items WHERE page_id=?", p.ID); err != nil {
		return err
	}
	for _, it := range p.Items {
		opts, err := s.seal(toJSON(it.Options))
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO items(page_id,id,widget,parent,title,icon,href,x,y,w,h,options,style) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)",
			p.ID, it.ID, it.Widget, it.Parent, it.Title, it.Icon, it.Href, it.X, it.Y, it.W, it.H, opts, toJSON(it.Style)); err != nil {
			return err
		}
	}
	return nil
}

// CreatePage appends a page. The slug is made unique.
func (s *Store) CreatePage(ctx context.Context, p board.Page) (board.Page, error) {
	var out board.Page
	err := s.tx(ctx, func(tx *sql.Tx) (err error) {
		out, err = s.createPage(ctx, tx, p)
		return err
	})
	return out, err
}

func (s *Store) createPage(ctx context.Context, tx *sql.Tx, p board.Page) (out board.Page, err error) {
	err = func() error {
		base := p.Slug
		for n := 2; ; n++ {
			var c int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM pages WHERE slug=?", p.Slug).Scan(&c); err != nil {
				return err
			}
			if c == 0 {
				break
			}
			p.Slug = fmt.Sprintf("%s-%d", base, n)
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO pages(slug,title,icon,position,grid,background,source,locked,updated_at)
			VALUES(?,?,?,(SELECT coalesce(max(position),0)+1 FROM pages),?,?,?,?,?)`,
			p.Slug, p.Title, p.Icon, toJSON(p.Grid), bgValue(p.Background), p.Source, p.Locked, time.Now().Unix())
		if err != nil {
			return err
		}
		if p.ID, err = res.LastInsertId(); err != nil {
			return err
		}
		if err := s.writeItems(ctx, tx, p); err != nil {
			return err
		}
		out, err = s.loadPage(ctx, tx, p.ID)
		return err
	}()
	return out, err
}

// UpdatePage loads the page, lets fn change it and stores the result as a new
// version. The previous state becomes a revision. A non-zero expect must match
// the current version.
func (s *Store) UpdatePage(ctx context.Context, id, expect int64, actor string, fn func(*board.Page) error) (board.Page, error) {
	var out board.Page
	err := s.tx(ctx, func(tx *sql.Tx) (err error) {
		out, err = s.updatePage(ctx, tx, id, expect, actor, fn)
		return err
	})
	return out, err
}

func (s *Store) updatePage(ctx context.Context, tx *sql.Tx, id, expect int64, actor string, fn func(*board.Page) error) (out board.Page, err error) {
	err = func() error {
		p, err := s.loadPage(ctx, tx, id)
		if err != nil {
			return err
		}
		if expect != 0 && expect != p.Version {
			return ErrConflict
		}
		before, err := s.seal(toJSON(p))
		if err != nil {
			return err
		}
		if err := fn(&p); err != nil {
			return err
		}
		if err := p.Validate(); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE pages SET slug=?,title=?,icon=?,version=version+1,grid=?,background=?,source=?,locked=?,updated_at=? WHERE id=?",
			p.Slug, p.Title, p.Icon, toJSON(p.Grid), bgValue(p.Background), p.Source, p.Locked, time.Now().Unix(), id); err != nil {
			return slugErr(err)
		}
		p.ID = id
		if err := s.writeItems(ctx, tx, p); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO revisions(page_id,created_at,actor,snapshot) VALUES(?,?,?,?)", id, time.Now().Unix(), actor, before); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM revisions WHERE page_id=?1 AND id NOT IN (SELECT id FROM revisions WHERE page_id=?1 ORDER BY id DESC LIMIT ?2)", id, keepRevisions); err != nil {
			return err
		}
		out, err = s.loadPage(ctx, tx, id)
		return err
	}()
	return out, err
}

// DeletePage removes a page with its widgets, history and the uploads nothing
// else uses; keep protects uploads used outside the database. The last page
// stays.
func (s *Store) DeletePage(ctx context.Context, id int64, keep func(asset string) bool) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM pages WHERE id<>?", id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrLastPage
		}
		return s.deletePage(ctx, tx, id, keep)
	})
}

var uploadRe = regexp.MustCompile(`/uploads/([0-9a-f]{24})`)

func (s *Store) deletePage(ctx context.Context, tx *sql.Tx, id int64, keep func(asset string) bool) error {
	p, err := s.loadPage(ctx, tx, id)
	if err != nil {
		return err
	}
	used := toJSON(p)
	rows, err := tx.QueryContext(ctx, "SELECT snapshot FROM revisions WHERE page_id=?", id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var snapshot string
		if err := rows.Scan(&snapshot); err != nil {
			_ = rows.Close()
			return err
		}
		used += snapshot
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	// Items and revisions go with the page (ON DELETE CASCADE).
	if err := affected(tx.ExecContext(ctx, "DELETE FROM pages WHERE id=?", id)); err != nil {
		return err
	}
	for _, m := range uploadRe.FindAllStringSubmatch(used, -1) {
		if keep != nil && keep(m[1]) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM assets WHERE id=?1
			AND NOT EXISTS (SELECT 1 FROM settings WHERE instr(value,?1))
			AND NOT EXISTS (SELECT 1 FROM pages WHERE instr(icon,?1) OR instr(coalesce(background,''),?1))
			AND NOT EXISTS (SELECT 1 FROM items WHERE instr(icon,?1) OR instr(options,?1))
			AND NOT EXISTS (SELECT 1 FROM revisions WHERE instr(snapshot,?1))`, m[1]); err != nil {
			return err
		}
	}
	return nil
}

// OrderPages sets the tab order; unlisted pages go last.
func (s *Store) OrderPages(ctx context.Context, ids []int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE pages SET position=position+100000"); err != nil {
			return err
		}
		for i, id := range ids {
			if _, err := tx.ExecContext(ctx, "UPDATE pages SET position=? WHERE id=?", i+1, id); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "UPDATE pages SET position=(SELECT count(*) FROM pages p2 WHERE p2.position<=pages.position)")
		return err
	})
}

// Revision is an earlier state of a page.
type Revision struct {
	ID        int64  `json:"id"`
	CreatedAt int64  `json:"created_at"`
	Actor     string `json:"actor"`
	Items     int    `json:"items"`
	Columns   int    `json:"columns"`
	Rows      int    `json:"rows"`
}

// Revisions lists the saved states of a page, newest first.
func (s *Store) Revisions(ctx context.Context, pageID int64) ([]Revision, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,created_at,actor,json_array_length(snapshot,'$.items'),
		json_array_length(snapshot,'$.grid.columns'),json_array_length(snapshot,'$.grid.rows')
		FROM revisions WHERE page_id=? ORDER BY id DESC`, pageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Revision{}
	for rows.Next() {
		var r Revision
		if err := rows.Scan(&r.ID, &r.CreatedAt, &r.Actor, &r.Items, &r.Columns, &r.Rows); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RestoreRevision puts an earlier state back (as a new version).
func (s *Store) RestoreRevision(ctx context.Context, pageID, revID int64, actor string) (board.Page, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT snapshot FROM revisions WHERE id=? AND page_id=?", revID, pageID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return board.Page{}, ErrNotFound
	}
	if err != nil {
		return board.Page{}, err
	}
	if raw, err = s.open(raw); err != nil {
		return board.Page{}, err
	}
	var old board.Page
	if err := json.Unmarshal([]byte(raw), &old); err != nil {
		return board.Page{}, err
	}
	return s.UpdatePage(ctx, pageID, 0, actor, func(p *board.Page) error {
		p.Grid, p.Items, p.Background, p.Title, p.Icon = old.Grid, old.Items, old.Background, old.Title, old.Icon
		return nil
	})
}

// Token scopes.
const (
	ScopeRead  = "read"
	ScopeWrite = "write"
)

// Token is an API token without its secret part.
type Token struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Prefix     string `json:"prefix"`
	Scope      string `json:"scope"`
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt int64  `json:"last_used_at"`
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// CreateToken stores a new token and returns its secret, shown only once.
func (s *Store) CreateToken(ctx context.Context, name, scope string) (Token, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 || !slices.Contains([]string{ScopeRead, ScopeWrite}, scope) {
		return Token{}, "", &board.ValidationError{Problems: []string{"a token needs a name (up to 80 characters) and the scope read or write"}}
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	secret := "homedash_" + base64.RawURLEncoding.EncodeToString(b)
	t := Token{Name: name, Prefix: secret[:17], Scope: scope, CreatedAt: time.Now().Unix()}
	res, err := s.db.ExecContext(ctx, "INSERT INTO tokens(name,hash,prefix,scope,created_at) VALUES(?,?,?,?,?)", t.Name, hashToken(secret), t.Prefix, t.Scope, t.CreatedAt)
	if err != nil {
		return Token{}, "", err
	}
	t.ID, err = res.LastInsertId()
	return t, secret, err
}

// Tokens lists the tokens.
func (s *Store) Tokens(ctx context.Context) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,prefix,scope,created_at,last_used_at FROM tokens ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		var t Token
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &t.Scope, &t.CreatedAt, &t.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CheckToken resolves a presented secret.
func (s *Store) CheckToken(ctx context.Context, secret string) (Token, error) {
	var t Token
	err := s.db.QueryRowContext(ctx, "SELECT id,name,prefix,scope,created_at,last_used_at FROM tokens WHERE hash=?", hashToken(secret)).
		Scan(&t.ID, &t.Name, &t.Prefix, &t.Scope, &t.CreatedAt, &t.LastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	if err != nil {
		return t, err
	}
	if now := time.Now().Unix(); now-t.LastUsedAt > 60 {
		_, err = s.db.ExecContext(ctx, "UPDATE tokens SET last_used_at=? WHERE id=?", now, t.ID)
	}
	return t, err
}

// DeleteToken revokes a token.
func (s *Store) DeleteToken(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM tokens WHERE id=?", id))
}

// Asset is an uploaded picture.
type Asset struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Mime      string `json:"mime"`
	Size      int    `json:"size"`
	CreatedAt int64  `json:"created_at"`
}

// SaveAsset stores a picture under its content hash.
func (s *Store) SaveAsset(ctx context.Context, name, mime string, data []byte) (Asset, error) {
	return saveAsset(ctx, s.db, name, mime, data)
}

func saveAsset(ctx context.Context, q querier, name, mime string, data []byte) (Asset, error) {
	h := sha256.Sum256(data)
	a := Asset{ID: hex.EncodeToString(h[:12]), Name: name, Mime: mime, Size: len(data), CreatedAt: time.Now().Unix()}
	_, err := q.ExecContext(ctx, "INSERT INTO assets(id,name,mime,size,data,created_at) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING", a.ID, a.Name, a.Mime, a.Size, data, a.CreatedAt)
	return a, err
}

// Assets lists the uploads, newest first.
func (s *Store) Assets(ctx context.Context) ([]Asset, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,mime,size,created_at FROM assets ORDER BY created_at DESC,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Asset{}
	for rows.Next() {
		var a Asset
		if err := rows.Scan(&a.ID, &a.Name, &a.Mime, &a.Size, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AssetData returns the bytes of an upload.
func (s *Store) AssetData(ctx context.Context, id string) (mime string, data []byte, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT mime,data FROM assets WHERE id=?", id).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return mime, data, err
}

// DeleteAsset removes an upload.
func (s *Store) DeleteAsset(ctx context.Context, id string) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM assets WHERE id=?", id))
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return ErrNotFound
}
