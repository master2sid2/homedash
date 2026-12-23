package module

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/goccy/go-yaml"
)

// Errors of the registry.
var (
	ErrNotFound = errors.New("module not found")
	ErrBuiltin  = errors.New("built-in modules cannot be changed")
	ErrExists   = errors.New("a widget with this id already exists")
)

const maxModuleFile = 256 << 10

// Problem is a module file that could not be loaded.
type Problem struct {
	File  string `json:"file"`
	Error string `json:"error"`
}

type snapshot struct {
	widgets  map[string]*Widget
	plugins  map[string]*Plugin
	problems []Problem
}

// Registry holds the built-in modules and the ones found on disk:
//
//	<dir>/widgets/*.yaml, <dir>/widgets/<name>/*.yaml
//	<dir>/plugins/<name>/plugin.yaml plus optional widget files beside it
type Registry struct {
	builtin fs.FS
	dir     string
	dict    map[string]map[string]string // lang -> English -> translation

	mu   sync.RWMutex
	snap snapshot
	sig  string
}

// NewRegistry loads all modules. dir may be empty (built-ins only).
func NewRegistry(builtin fs.FS, dir string) (*Registry, error) {
	r := &Registry{builtin: builtin, dir: dir, dict: map[string]map[string]string{}}
	files, _ := fs.Glob(builtin, "locales/*.yaml")
	for _, f := range files {
		b, err := fs.ReadFile(builtin, f)
		if err != nil {
			return nil, err
		}
		d := map[string]string{}
		if err := yaml.Unmarshal(b, &d); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		r.dict[strings.TrimSuffix(path.Base(f), ".yaml")] = d
	}
	if dir != "" {
		for _, d := range []string{"widgets", "plugins"} {
			if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
				return nil, err
			}
		}
	}
	r.Reload()
	return r, nil
}

// Dir returns the directory of user modules.
func (r *Registry) Dir() string { return r.dir }

// Dict returns the shared dictionary of a language.
func (r *Registry) Dict(lang string) map[string]string { return r.dict[lang] }

// Reload reads all modules again.
func (r *Registry) Reload() {
	s := snapshot{widgets: map[string]*Widget{}, plugins: map[string]*Plugin{}, problems: []Problem{}}
	load(r.builtin, "", &s)
	sig := ""
	if r.dir != "" {
		sig = signature(r.dir)
		load(os.DirFS(r.dir), r.dir, &s)
	}
	r.mu.Lock()
	r.snap, r.sig = s, sig
	r.mu.Unlock()
}

// load adds the modules of one tree. dir is "" for built-ins.
func load(fsys fs.FS, dir string, s *snapshot) {
	fail := func(file string, err error) {
		s.problems = append(s.problems, Problem{File: file, Error: err.Error()})
	}
	addWidget := func(file string) {
		src, err := readFile(fsys, file)
		if err != nil {
			fail(file, err)
			return
		}
		w, err := ParseWidget(src)
		if err != nil {
			fail(file, err)
			return
		}
		if old := s.widgets[w.ID]; old != nil {
			where := old.Path
			if old.Builtin {
				where = "a built-in widget"
			}
			fail(file, fmt.Errorf("id %q is already used by %s", w.ID, where))
			return
		}
		w.Builtin, w.Path = dir == "", file
		w.allowSelfSigned()
		s.widgets[w.ID] = w
	}
	for _, pattern := range []string{"widgets/*.y*ml", "widgets/*/*.y*ml"} {
		files, _ := fs.Glob(fsys, pattern)
		for _, f := range files {
			addWidget(f)
		}
	}
	files, _ := fs.Glob(fsys, "plugins/*/*.y*ml")
	for _, f := range files {
		if name := path.Base(f); name != "plugin.yaml" && name != "plugin.yml" {
			addWidget(f)
			continue
		}
		p, err := parsePlugin(fsys, f)
		if err != nil {
			fail(f, err)
			continue
		}
		if s.plugins[p.ID] != nil {
			fail(f, fmt.Errorf("plugin id %q is already used", p.ID))
			continue
		}
		p.Builtin = dir == ""
		if dir != "" {
			p.Dir = filepath.Join(dir, filepath.FromSlash(path.Dir(f)))
		}
		s.plugins[p.ID] = p
	}
}

func readFile(fsys fs.FS, name string) (string, error) {
	st, err := fs.Stat(fsys, name)
	if err != nil {
		return "", err
	}
	if st.Size() > maxModuleFile {
		return "", errors.New("the file is larger than 256 KiB")
	}
	b, err := fs.ReadFile(fsys, name)
	return string(b), err
}

func parsePlugin(fsys fs.FS, file string) (*Plugin, error) {
	src, err := readFile(fsys, file)
	if err != nil {
		return nil, err
	}
	var p Plugin
	if err := decode(src, &p); err != nil {
		return nil, err
	}
	var errs []error
	if !ValidID(p.ID) {
		errs = append(errs, fmt.Errorf("id: use lowercase letters, digits and '-' (got %q)", p.ID))
	}
	// Assets are served by directory name, so both names must agree.
	if dir := path.Base(path.Dir(file)); p.ID != dir {
		errs = append(errs, fmt.Errorf("id %q must equal the directory name %q", p.ID, dir))
	}
	if p.Name == "" {
		p.Name = p.ID
	}
	errs = append(errs, checkOptions("options", p.Options)...)
	h := sha256.New()
	h.Write([]byte(src))
	switch p.Kind {
	case KindEffect:
		if p.Script == "" {
			p.Script = "effect.js"
		}
		js, err := fs.ReadFile(fsys, path.Join(path.Dir(file), path.Clean("/" + p.Script)[1:]))
		if err != nil {
			errs = append(errs, fmt.Errorf("script: %w", err))
		}
		h.Write(js)
	case KindSource:
		if len(p.Command) == 0 {
			errs = append(errs, errors.New("command: required for a source plugin"))
		}
	default:
		errs = append(errs, fmt.Errorf("kind: %q is not effect or source", p.Kind))
	}
	p.Rev = hex.EncodeToString(h.Sum(nil))[:10]
	return &p, errors.Join(errs...)
}

// Widget returns a definition.
func (r *Registry) Widget(id string) (*Widget, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	w, ok := r.snap.widgets[id]
	return w, ok
}

// Plugin returns a plugin.
func (r *Registry) Plugin(id string) (*Plugin, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.snap.plugins[id]
	return p, ok
}

// Widgets lists the definitions, sorted by category and name.
func (r *Registry) Widgets() []*Widget {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Widget, 0, len(r.snap.widgets))
	for _, w := range r.snap.widgets {
		out = append(out, w)
	}
	slices.SortFunc(out, func(a, b *Widget) int {
		return cmp.Or(cmp.Compare(a.Category, b.Category), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// Plugins lists the plugins by id.
func (r *Registry) Plugins() []*Plugin {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Plugin, 0, len(r.snap.plugins))
	for _, p := range r.snap.plugins {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b *Plugin) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// Problems lists broken module files.
func (r *Registry) Problems() []Problem {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.snap.problems)
}

// OpenPlugin opens a file of a plugin.
func (r *Registry) OpenPlugin(id, name string) ([]byte, error) {
	p, ok := r.Plugin(id)
	if !ok || !fs.ValidPath(name) {
		return nil, ErrNotFound
	}
	if p.Builtin {
		return fs.ReadFile(r.builtin, path.Join("plugins", id, name))
	}
	// os.Root refuses symlinks that lead out of the plugin directory.
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(name)
}

// SaveWidget writes a user widget. create refuses to replace an existing one.
func (r *Registry) SaveWidget(src string, create bool) (*Widget, error) {
	w, err := ParseWidget(src)
	if err != nil {
		return nil, err
	}
	if r.dir == "" {
		return nil, errors.New("there is no module directory")
	}
	file := path.Join("widgets", w.ID+".yaml")
	if old, ok := r.Widget(w.ID); ok {
		switch {
		case old.Builtin:
			return nil, ErrBuiltin
		case create:
			return nil, ErrExists
		}
		file = old.Path
	} else if _, err := os.Stat(filepath.Join(r.dir, file)); err == nil {
		// A broken file with that name is not in the registry; keep it.
		return nil, fmt.Errorf("%w: %s", ErrExists, file)
	}
	full := filepath.Join(r.dir, filepath.FromSlash(file))
	tmp, err := os.CreateTemp(filepath.Dir(full), ".widget-*")
	if err != nil {
		return nil, fmt.Errorf("the widget directory is not writable: %w", err)
	}
	_, err = tmp.WriteString(src)
	if err = errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), full)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return nil, err
	}
	r.Reload()
	saved, ok := r.Widget(w.ID)
	if !ok {
		return nil, ErrNotFound
	}
	return saved, nil
}

// DeleteWidget removes the file of a user widget.
func (r *Registry) DeleteWidget(id string) error {
	w, ok := r.Widget(id)
	if !ok {
		return ErrNotFound
	}
	if w.Builtin {
		return ErrBuiltin
	}
	if err := os.Remove(filepath.Join(r.dir, filepath.FromSlash(w.Path))); err != nil {
		return err
	}
	r.Reload()
	return nil
}

func signature(dir string) string {
	h := sha256.New()
	for _, sub := range []string{"widgets", "plugins"} {
		_ = filepath.WalkDir(filepath.Join(dir, sub), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil //nolint:nilerr // unreadable parts are reported by load
			}
			if st, err := d.Info(); err == nil {
				fmt.Fprintln(h, p, st.Size(), st.ModTime().UnixNano())
			}
			return nil
		})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Watch polls the module directory (works on network and Docker mounts, where
// file events do not) and calls changed after a reload.
func (r *Registry) Watch(ctx context.Context, every time.Duration, changed func()) {
	if r.dir == "" {
		return
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		r.mu.RLock()
		old := r.sig
		r.mu.RUnlock()
		if signature(r.dir) == old {
			continue
		}
		r.Reload()
		slog.Info("modules reloaded", "widgets", len(r.Widgets()), "plugins", len(r.Plugins()), "problems", len(r.Problems()))
		for _, p := range r.Problems() {
			slog.Warn("module skipped", "file", p.File, "error", p.Error)
		}
		changed()
	}
}
