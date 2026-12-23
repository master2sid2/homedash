package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Provisioning: every configuration file of a directory is applied at start
// and whenever it changes. Its pages belong to the file until the file is gone.

const provisionKey = "provisioned" // store: file name -> hash of the applied content

type provisioner struct {
	mu     sync.Mutex
	sig    string
	status []ProvisionFile
}

// ProvisionFile is the state of one provisioning file.
type ProvisionFile struct {
	File  string   `json:"file"`
	Pages []string `json:"pages"`
	Error string   `json:"error,omitempty"`
}

// ProvisionStatus lists the provisioning files.
func (s *Service) ProvisionStatus() []ProvisionFile {
	s.provision.mu.Lock()
	defer s.provision.mu.Unlock()
	return append([]ProvisionFile{}, s.provision.status...)
}

// WatchProvision applies changes of the directory until ctx ends.
func (s *Service) WatchProvision(ctx context.Context, dir string, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.Provision(ctx, dir); err != nil && ctx.Err() == nil {
				slog.Error("provisioning", "dir", dir, "error", err)
			}
		}
	}
}

// Provision applies the files that changed since the last time. A broken file
// is reported and leaves the board as it was.
func (s *Service) Provision(ctx context.Context, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	files, sig := []string{}, ""
	for _, e := range entries {
		if !slices.Contains([]string{".yaml", ".yml", ".json"}, filepath.Ext(e.Name())) || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		st, err := os.Stat(filepath.Join(dir, e.Name())) // follows links, as Kubernetes mounts need
		if err != nil || st.IsDir() {
			continue
		}
		files = append(files, e.Name())
		sig += fmt.Sprintln(e.Name(), st.Size(), st.ModTime().UnixNano())
	}
	s.provision.mu.Lock()
	defer s.provision.mu.Unlock()
	if sig == s.provision.sig && s.provision.status != nil {
		return nil
	}

	applied := map[string]string{}
	stored, err := s.Store.Value(ctx, provisionKey)
	if err != nil {
		return err
	}
	if stored != "" {
		if err := json.Unmarshal([]byte(stored), &applied); err != nil {
			return err
		}
	}
	status, owner, broken := []ProvisionFile{}, map[string]string{}, map[string]bool{}
	for _, name := range files {
		st := ProvisionFile{File: name, Pages: []string{}}
		if err := s.provisionFile(ctx, dir, name, applied, owner, &st); err != nil {
			st.Error = err.Error()
			broken[name] = true
			slog.Error("provisioning", "file", name, "error", err)
		}
		status = append(status, st)
	}
	// Pages that are no longer in any file stay, as ordinary pages.
	pages, err := s.Store.Pages(ctx)
	if err != nil {
		return err
	}
	for _, p := range pages {
		if p.Source == "" || owner[p.Slug] == p.Source || broken[p.Source] {
			continue
		}
		if err := s.Store.Unlink(ctx, p.ID); err != nil {
			return err
		}
		slog.Info("page is no longer provisioned", "page", p.Slug, "file", p.Source)
		s.changed(actor{Name: "provisioning"}, "pages", p.ID)
	}
	for name := range applied {
		if !slices.Contains(files, name) {
			delete(applied, name)
		}
	}
	if err := s.Store.SetValue(ctx, provisionKey, string(raw(applied))); err != nil {
		return err
	}
	s.provision.sig, s.provision.status = sig, status
	return nil
}

func (s *Service) provisionFile(ctx context.Context, dir, name string, applied, owner map[string]string, st *ProvisionFile) error {
	src, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	if len(src) > maxConfig {
		return errors.New("the file is too large")
	}
	f, err := parseConfig(src, expandTree)
	if err != nil {
		return err
	}
	current := true
	for _, cp := range f.Pages {
		p, err := cp.page(s.Reg.Widget)
		if err != nil {
			return fmt.Errorf("page %q: %w", cp.Title, err)
		}
		if other := owner[p.Slug]; other != "" {
			return fmt.Errorf("the page address %q is already used by %s", p.Slug, other)
		}
		st.Pages = append(st.Pages, p.Title)
		current = current && s.hasPage(ctx, p.Slug, name)
	}
	sum := sha256.Sum256(raw(f))
	hash := hex.EncodeToString(sum[:])
	if !current || applied[name] != hash {
		// A page may move from one file to another.
		if err := s.release(ctx, f, name, dir); err != nil {
			return err
		}
		rep, err := s.Import(ctx, actor{Name: "provisioning"}, f, importOptions{Source: name})
		if err != nil {
			return err
		}
		applied[name] = hash
		slog.Info("provisioned", "file", name, "created", rep.Created, "updated", rep.Updated)
		if len(rep.Missing) > 0 {
			slog.Warn("provisioning: secrets without a value", "file", name, "options", rep.Missing)
		}
	}
	for _, cp := range f.Pages {
		p, _ := cp.page(s.Reg.Widget)
		owner[p.Slug] = name
	}
	return nil
}

func (s *Service) hasPage(ctx context.Context, slug, file string) bool {
	pages, err := s.Store.Pages(ctx)
	if err != nil {
		return false
	}
	for _, p := range pages {
		if p.Slug == slug && p.Source == file {
			return true
		}
	}
	return false
}

// release unlinks the pages of f from files that do not exist any more.
func (s *Service) release(ctx context.Context, f configFile, name, dir string) error {
	pages, err := s.Store.Pages(ctx)
	if err != nil {
		return err
	}
	for _, cp := range f.Pages {
		slug := cp.Slug
		if p, err := cp.page(s.Reg.Widget); err == nil {
			slug = p.Slug
		}
		for _, p := range pages {
			if p.Slug != slug || p.Source == "" || p.Source == name {
				continue
			}
			if _, err := os.Stat(filepath.Join(dir, p.Source)); !errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err := s.Store.Unlink(ctx, p.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

var placeholderRe = regexp.MustCompile(`\$\$|\$\{(file:[^}]+|[A-Za-z_][A-Za-z0-9_]*)\}`)

// expandTree fills ${NAME} from the environment and ${file:/path} from a file
// in every string of a provisioning file; "$$" is a plain "$". Widget sources
// are left alone.
func expandTree(v any) (any, error) {
	switch t := v.(type) {
	case string:
		var errs []error
		out := placeholderRe.ReplaceAllStringFunc(t, func(m string) string {
			if m == "$$" {
				return "$"
			}
			name := m[2 : len(m)-1]
			if file, ok := strings.CutPrefix(name, "file:"); ok {
				b, err := os.ReadFile(file)
				errs = append(errs, err)
				return strings.TrimRight(string(b), "\r\n")
			}
			val, ok := os.LookupEnv(name)
			if !ok {
				errs = append(errs, fmt.Errorf("the environment variable %s is not set", name))
			}
			return val
		})
		return out, errors.Join(errs...)
	case []any:
		for i := range t {
			var err error
			if t[i], err = expandTree(t[i]); err != nil {
				return nil, err
			}
		}
	case map[string]any:
		for k := range t {
			if k == "widgets" || k == "assets" {
				continue
			}
			var err error
			if t[k], err = expandTree(t[k]); err != nil {
				return nil, err
			}
		}
	}
	return v, nil
}
