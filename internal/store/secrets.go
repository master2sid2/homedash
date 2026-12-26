package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"

	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/secret"
)

const (
	keyCheck = "secret_check" // a sealed word that tells whether the key is the right one
	keyClean = "secret_clean" // set once no plain text of an older version is left in the file
)

// unlock loads the key, or creates it for a database that has none yet, and
// seals the secrets an older version has stored as plain text.
func (s *Store) unlock(ctx context.Context, key secret.Key) error {
	check, err := s.Value(ctx, keyCheck)
	if err != nil {
		return err
	}
	s.box, err = secret.Load(key)
	if errors.Is(err, fs.ErrNotExist) {
		if check != "" {
			return fmt.Errorf("the key of the stored passwords, %s, is missing: put it back or set HOMEDASH_SECRET_KEY, or run \"homedash secrets reset\" to forget the passwords", key)
		}
		s.box, err = secret.Create(key.File)
	}
	if err != nil {
		return fmt.Errorf("key of the stored passwords: %w", err)
	}
	if check != "" {
		if _, err := s.box.Open(check); err != nil {
			return fmt.Errorf("%s is not the key the stored passwords were encrypted with", key)
		}
	} else if err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := mapSecrets(ctx, tx, s.seal); err != nil {
			return err
		}
		return setValue(ctx, tx, keyCheck, s.box.Seal("homedash"))
	}); err != nil {
		return err
	}
	if clean, err := s.Value(ctx, keyClean); err != nil || clean != "" {
		return err
	}
	// Changed rows leave their old text in the free space of the file.
	for _, q := range []string{"VACUUM", "PRAGMA wal_checkpoint(TRUNCATE)"} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return s.SetValue(ctx, keyClean, "1")
}

func (s *Store) seal(raw string) (string, error) {
	return board.MapSecrets(raw, func(v string) (any, error) { return board.WrapSecret(s.box.Seal(v)), nil })
}

func (s *Store) open(raw string) (string, error) {
	return board.MapSecrets(raw, func(v string) (any, error) {
		v, err := s.box.Open(v)
		return board.WrapSecret(v), err
	})
}

// SealSecret encrypts a value for a file outside the database.
func (s *Store) SealSecret(v string) string { return s.box.Seal(v) }

// OpenSecret is the reverse of SealSecret; plain values are returned unchanged.
func (s *Store) OpenSecret(v string) (string, error) { return s.box.Open(v) }

// ForgetSecrets empties every stored password of a database whose key is lost.
func ForgetSecrets(ctx context.Context, path string) error {
	s, err := open(ctx, path)
	if err != nil {
		return err
	}
	return errors.Join(s.tx(ctx, func(tx *sql.Tx) error {
		if err := mapSecrets(ctx, tx, func(raw string) (string, error) {
			return board.MapSecrets(raw, func(string) (any, error) { return "", nil })
		}); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key=?", keyCheck)
		return err
	}), s.Close())
}

// mapSecrets rewrites the options of all widgets, the page history included.
func mapSecrets(ctx context.Context, tx *sql.Tx, fn func(raw string) (string, error)) error {
	for _, t := range []struct{ table, column string }{{"items", "options"}, {"revisions", "snapshot"}} {
		rows, err := tx.QueryContext(ctx, "SELECT rowid,"+t.column+" FROM "+t.table)
		if err != nil {
			return err
		}
		changed := map[int64]string{}
		for rows.Next() {
			var id int64
			var raw string
			if err := rows.Scan(&id, &raw); err != nil {
				return errors.Join(err, rows.Close())
			}
			out, err := fn(raw)
			if err != nil {
				return errors.Join(err, rows.Close())
			}
			if out != raw {
				changed[id] = out
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for id, raw := range changed {
			if _, err := tx.ExecContext(ctx, "UPDATE "+t.table+" SET "+t.column+"=? WHERE rowid=?", raw, id); err != nil {
				return err
			}
		}
	}
	return nil
}
