package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/master2sid2/homedash/internal/board"
)

// AssetFile is an upload with its content.
type AssetFile struct {
	Name, Mime string
	Data       []byte
}

// Import is a set of changes applied together or not at all.
type Import struct {
	Settings *board.Settings
	Pages    []board.Page // matched to the stored ones by address (slug)
	Assets   []AssetFile
	Replace  bool // delete the pages that are not listed, except provisioned ones
	DryRun   bool
	Actor    string
	// Prepare completes a page before it is validated; stored is nil for a new
	// page.
	Prepare func(p, stored *board.Page) error
	Keep    func(asset string) bool // see DeletePage
}

// Imported lists what an import did, by page title.
type Imported struct {
	Created []string `json:"created"`
	Updated []string `json:"updated"`
	Deleted []string `json:"deleted"`
}

var errDryRun = errors.New("dry run")

// Import applies a set of changes in one transaction.
func (s *Store) Import(ctx context.Context, in Import) (Imported, error) {
	out := Imported{Created: []string{}, Updated: []string{}, Deleted: []string{}}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		old, err := s.loadPages(ctx, tx, 0)
		if err != nil {
			return err
		}
		for _, a := range in.Assets {
			if _, err := saveAsset(ctx, tx, a.Name, a.Mime, a.Data); err != nil {
				return err
			}
		}
		for i, p := range in.Pages {
			at := slices.IndexFunc(old, func(o board.Page) bool { return o.Slug == p.Slug })
			if at >= 0 {
				p, err = s.updatePage(ctx, tx, old[at].ID, 0, in.Actor, func(cur *board.Page) error {
					stored := *cur
					p.ID, p.Version, p.Position = cur.ID, cur.Version, cur.Position
					*cur = p
					return in.Prepare(cur, &stored)
				})
				out.Updated = append(out.Updated, p.Title)
			} else {
				if err = errors.Join(in.Prepare(&p, nil), p.Validate()); err == nil {
					p, err = s.createPage(ctx, tx, p)
				}
				out.Created = append(out.Created, p.Title)
			}
			if err != nil {
				return err
			}
			in.Pages[i] = p
			if in.Replace {
				if _, err := tx.ExecContext(ctx, "UPDATE pages SET position=? WHERE id=?", i+1, p.ID); err != nil {
					return err
				}
			}
		}
		if in.Settings != nil {
			if err := saveSettings(ctx, tx, *in.Settings); err != nil {
				return err
			}
		}
		if in.Replace && len(in.Pages) > 0 {
			for _, o := range old {
				if o.Source != "" || slices.ContainsFunc(in.Pages, func(p board.Page) bool { return p.ID == o.ID }) {
					continue
				}
				if err := s.deletePage(ctx, tx, o.ID, in.Keep); err != nil {
					return err
				}
				out.Deleted = append(out.Deleted, o.Title)
			}
		}
		if in.DryRun {
			return errDryRun
		}
		return nil
	})
	if errors.Is(err, errDryRun) {
		err = nil
	}
	return out, err
}

// Unlink turns a provisioned page into an ordinary one.
func (s *Store) Unlink(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE pages SET source='', locked=0 WHERE id=?", id)
	return err
}

// Value reads a small piece of internal state, "" when it is not set.
func (s *Store) Value(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetValue stores a small piece of internal state.
func (s *Store) SetValue(ctx context.Context, key, value string) error {
	return setValue(ctx, s.db, key, value)
}

func setValue(ctx context.Context, q querier, key, value string) error {
	_, err := q.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}

func saveSettings(ctx context.Context, q querier, v board.Settings) error {
	return setValue(ctx, q, "board", toJSON(v))
}
