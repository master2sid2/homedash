package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/i18n"
	"github.com/master2sid2/homedash/internal/module"
	"github.com/master2sid2/homedash/internal/secret"
	"github.com/master2sid2/homedash/internal/store"
)

// The configuration file: used for backups, for moving a board and for
// provisioning. Everything but "homedash" is optional.

const (
	configVersion = 1
	maxConfig     = 128 << 20
	keepBackups   = 10
)

type configFile struct {
	Version  int               `json:"homedash"`
	Editable bool              `json:"editable,omitempty"` // provisioning: the page may be edited in the browser
	Settings json.RawMessage   `json:"settings,omitempty"`
	Pages    []configPage      `json:"pages,omitempty"`
	Widgets  map[string]string `json:"widgets,omitempty"` // custom widgets: id -> YAML source
	Assets   []configAsset     `json:"assets,omitempty"`
}

type configPage struct {
	Title      string          `json:"title"`
	Slug       string          `json:"slug,omitempty"`
	Icon       string          `json:"icon,omitempty"`
	Grid       json.RawMessage `json:"grid,omitempty"`
	Background json.RawMessage `json:"background,omitempty"`
	Items      []configItem    `json:"items"`
}

type configItem struct {
	ID      string         `json:"id,omitempty"`
	Widget  string         `json:"widget"`
	Parent  string         `json:"parent,omitempty"`
	Title   string         `json:"title,omitempty"`
	Icon    string         `json:"icon,omitempty"`
	Href    string         `json:"href,omitempty"`
	X       *int           `json:"x,omitempty"`
	Y       *int           `json:"y,omitempty"`
	W       int            `json:"w,omitempty"`
	H       int            `json:"h,omitempty"`
	Options map[string]any `json:"options,omitempty"`
	Style   map[string]any `json:"style,omitempty"`
}

type configAsset struct {
	Name string `json:"name"`
	Mime string `json:"mime"`
	Data []byte `json:"data"` // base64
}

func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // plain data structures always marshal
	}
	return b
}

// Export writes the whole board as YAML. Without secrets their places stay
// marked, and an import into the same board keeps the stored values.
func (s *Service) Export(ctx context.Context, secrets bool) ([]byte, error) {
	if secrets {
		return s.export(ctx, func(o map[string]any) map[string]any { return o })
	}
	return s.export(ctx, board.MaskOptions)
}

func (s *Service) export(ctx context.Context, options func(map[string]any) map[string]any) ([]byte, error) {
	st, err := s.Store.Settings(ctx)
	if err != nil {
		return nil, err
	}
	pages, err := s.Store.Pages(ctx)
	if err != nil {
		return nil, err
	}
	out := configFile{Version: configVersion, Settings: raw(st), Widgets: map[string]string{}}
	for _, p := range pages {
		cp := configPage{Title: p.Title, Slug: p.Slug, Icon: p.Icon, Grid: raw(p.Grid), Items: []configItem{}}
		if p.Background != nil {
			cp.Background = raw(p.Background)
		}
		for _, it := range p.Items {
			var style map[string]any
			_ = json.Unmarshal(raw(it.Style), &style)
			for k, v := range style {
				if v == "" {
					delete(style, k)
				}
			}
			cp.Items = append(cp.Items, configItem{ID: it.ID, Widget: it.Widget, Parent: it.Parent, Title: it.Title, Icon: it.Icon, Href: it.Href,
				X: &it.X, Y: &it.Y, W: it.W, H: it.H, Options: options(it.Options), Style: style})
		}
		out.Pages = append(out.Pages, cp)
	}
	for _, w := range s.Reg.Widgets() {
		if !w.Builtin && strings.HasPrefix(w.Path, "widgets/") { // the others belong to a plugin
			out.Widgets[w.ID] = w.Source
		}
	}
	assets, err := s.Store.Assets(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range assets {
		mime, data, err := s.Store.AssetData(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		out.Assets = append(out.Assets, configAsset{Name: a.Name, Mime: mime, Data: data})
	}
	return configYAML(out)
}

func configYAML(f configFile) ([]byte, error) {
	src := raw(f)
	out, err := toYAML(src)
	if err == nil {
		// A backup that reads back differently is worse than an ugly one.
		var a, b any
		back, err := yaml.YAMLToJSON(out)
		if err == nil && json.Unmarshal(src, &a) == nil && json.Unmarshal(back, &b) == nil && reflect.DeepEqual(a, b) {
			return out, nil
		}
		slog.Warn("export: YAML does not survive a round trip, writing JSON")
	}
	var pretty bytes.Buffer // JSON is YAML too
	err = json.Indent(&pretty, src, "", "  ")
	return pretty.Bytes(), err
}

func parseConfig(src []byte, change func(tree any) (any, error)) (configFile, error) {
	var f configFile
	bad := func(err error) (configFile, error) {
		return f, &board.ValidationError{Problems: []string{err.Error()}}
	}
	b := src
	if !json.Valid(src) {
		var err error
		if b, err = yaml.YAMLToJSON(src); err != nil {
			return bad(errors.New(yaml.FormatError(err, false, true)))
		}
	}
	if change != nil {
		var tree any
		if err := json.Unmarshal(b, &tree); err != nil {
			return bad(err)
		}
		tree, err := change(tree)
		if err != nil {
			return bad(err)
		}
		b = raw(tree)
	}
	if err := strict(b, &f); err != nil {
		return bad(err)
	}
	if f.Version != configVersion {
		return bad(fmt.Errorf("not a HomeDash configuration: it must contain \"homedash: %d\"", configVersion))
	}
	return f, nil
}

func strict(b []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(into)
}

type importOptions struct {
	Replace bool // the board becomes exactly the file
	DryRun  bool
	Source  string // provisioning file
}

// ImportReport says what an import changed, or would change.
type ImportReport struct {
	store.Imported
	Settings bool     `json:"settings"`
	Widgets  []string `json:"widgets"`
	Assets   int      `json:"assets"`
	Missing  []string `json:"missing_secrets"` // "page: widget: option"
}

// Import applies a configuration file.
func (s *Service) Import(ctx context.Context, a actor, f configFile, o importOptions) (ImportReport, error) {
	rep := ImportReport{Widgets: []string{}, Missing: []string{}, Assets: len(f.Assets), Settings: f.Settings != nil}
	in := store.Import{Replace: o.Replace, DryRun: o.DryRun, Actor: a.Name, Keep: s.assetInWidget}
	var problems []string
	bad := func(where string, err error) {
		if ve, ok := errors.AsType[*board.ValidationError](err); ok {
			for _, p := range ve.Problems {
				problems = append(problems, where+": "+p)
			}
		} else if err != nil {
			problems = append(problems, where+": "+err.Error())
		}
	}

	defs := map[string]*module.Widget{}
	for id, src := range f.Widgets {
		w, err := module.ParseWidget(src)
		if old, ok := s.Reg.Widget(id); err == nil && ok && old.Builtin {
			err = module.ErrBuiltin
		}
		if err == nil && w.ID != id {
			err = fmt.Errorf("the definition has the id %q", w.ID)
		}
		if err != nil {
			bad("widgets."+id, err)
			continue
		}
		defs[id] = w
		rep.Widgets = append(rep.Widgets, id)
	}
	slices.Sort(rep.Widgets)
	widget := func(id string) (*module.Widget, bool) {
		if w, ok := defs[id]; ok {
			return w, true
		}
		return s.Reg.Widget(id)
	}
	if f.Settings != nil {
		st := board.DefaultSettings()
		err := strict(f.Settings, &st)
		if err == nil {
			err = st.Validate(i18n.Codes())
		}
		bad("settings", err)
		in.Settings = &st
	}
	for i, asset := range f.Assets {
		mime := pictureType(asset.Data, asset.Mime)
		if mime == "" {
			bad(fmt.Sprintf("assets[%d]", i), errors.New("not a picture"))
			continue
		}
		in.Assets = append(in.Assets, store.AssetFile{Name: asset.Name, Mime: mime, Data: asset.Data})
	}
	slugs := map[string]bool{}
	for i, cp := range f.Pages {
		p, err := cp.page(widget)
		where := fmt.Sprintf("pages[%d]", i)
		if err == nil && slugs[p.Slug] {
			err = fmt.Errorf("the address %q is used twice", p.Slug)
		}
		slugs[p.Slug] = true
		bad(where, err)
		for i := range p.Items {
			p.Items[i].Options = board.ReplaceSecrets(p.Items[i].Options, func(v string) any {
				if v, err := s.Store.OpenSecret(v); err == nil {
					return board.WrapSecret(v)
				}
				return map[string]any{"$secret": true} // sealed on another board: to be entered again
			})
		}
		p.Source, p.Locked = o.Source, o.Source != "" && !f.Editable
		in.Pages = append(in.Pages, p)
	}
	if o.Replace && len(in.Pages) == 0 {
		bad("pages", errors.New("a board needs at least one page"))
	}
	if len(problems) > 0 {
		return rep, &board.ValidationError{Problems: problems}
	}
	in.Prepare = func(p, stored *board.Page) error {
		var items []board.Item
		if stored != nil {
			if stored.Source != "" && stored.Source != o.Source {
				return &board.ValidationError{Problems: []string{fmt.Sprintf("page %q is managed by the provisioning file %s", stored.Slug, stored.Source)}}
			}
			items = stored.Items
		}
		var wanted []map[string]any
		for _, it := range p.Items {
			wanted = append(wanted, it.Options)
		}
		if err := prepareItems(widget, p.Items, items); err != nil {
			return err
		}
		for i, it := range p.Items {
			for k := range wanted[i] {
				if _, ok := it.Options[k]; !ok && board.IsMasked(wanted[i][k]) {
					rep.Missing = append(rep.Missing, fmt.Sprintf("%s: %s: %s", p.Title, cmp.Or(it.Title, it.Widget), k))
				}
			}
		}
		return nil
	}
	if !o.DryRun {
		// Check everything before a widget file or the backup is written.
		dry := in
		dry.DryRun, dry.Pages = true, slices.Clone(in.Pages)
		if _, err := s.Store.Import(ctx, dry); err != nil {
			return rep, err
		}
		rep.Missing = []string{}
		if o.Source == "" {
			if err := s.backup(ctx); err != nil {
				return rep, fmt.Errorf("backup before the import: %w", err)
			}
		}
		for _, id := range rep.Widgets {
			if old, ok := s.Reg.Widget(id); ok && old.Source == f.Widgets[id] {
				continue
			}
			if _, err := s.Reg.SaveWidget(f.Widgets[id], false); err != nil {
				return rep, moduleWriteError(err)
			}
			s.changed(a, "modules", 0)
		}
	}
	var err error
	if rep.Imported, err = s.Store.Import(ctx, in); err != nil {
		return rep, err
	}
	slices.Sort(rep.Missing)
	if !o.DryRun {
		s.changed(a, "pages", 0)
	}
	return rep, nil
}

// page completes a page from the file: sizes and places may be left out.
func (cp configPage) page(widget func(string) (*module.Widget, bool)) (board.Page, error) {
	p := board.Page{Title: strings.TrimSpace(cp.Title), Slug: cp.Slug, Icon: cp.Icon, Grid: board.DefaultGrid(), Items: []board.Item{}}
	if p.Slug == "" {
		p.Slug = board.Slugify(p.Title)
	}
	if cp.Grid != nil {
		if err := strict(cp.Grid, &p.Grid); err != nil {
			return p, fmt.Errorf("grid: %w", err)
		}
	}
	if cp.Background != nil {
		bg := board.DefaultBackground()
		if err := strict(cp.Background, &bg); err != nil {
			return p, fmt.Errorf("background: %w", err)
		}
		p.Background = &bg
	}
	if len(p.Grid.Columns) == 0 || len(p.Grid.Rows) == 0 {
		return p, errors.New("grid: needs columns and rows")
	}
	width := map[string]int{"": len(p.Grid.Columns)}
	// Containers first: their width limits what lies in them.
	order := slices.Clone(cp.Items)
	for i := range order {
		if order[i].ID == "" {
			order[i].ID = fmt.Sprintf("i%d", i+1) // stable, so secrets and folding survive the next import
		}
	}
	slices.SortStableFunc(order, func(a, b configItem) int { return cmp.Compare(min(len(a.Parent), 1), min(len(b.Parent), 1)) })
	for pass := range 2 { // items with a place first, then the rest around them
		for _, ci := range order {
			if (ci.X != nil && ci.Y != nil) != (pass == 0) {
				continue
			}
			it := board.Item{ID: ci.ID, Widget: ci.Widget, Parent: ci.Parent, Title: ci.Title, Icon: ci.Icon, Href: ci.Href, W: ci.W, H: ci.H, Options: ci.Options}
			if err := strict(raw(orEmpty(ci.Style)), &it.Style); err != nil {
				return p, fmt.Errorf("items[%s].style: %w", ci.ID, err)
			}
			w, known := widget(ci.Widget)
			if known {
				it.W, it.H = cmp.Or(it.W, w.Size.W), cmp.Or(it.H, w.Size.H)
			}
			it.W, it.H = cmp.Or(it.W, 3), cmp.Or(it.H, 2)
			if ci.W == 0 && width[it.Parent] > 0 {
				it.W = min(it.W, width[it.Parent])
			}
			if known && w.Container && it.Parent == "" {
				width[it.ID] = it.W
			}
			if pass == 0 {
				it.X, it.Y = *ci.X, *ci.Y
			} else {
				if it.Parent == "" { // room for one more at the bottom
					p.Grid.Rows = grow(p.Grid.Rows, bottom(p.Items, "")+it.H)
				}
				var ok bool
				if it.X, it.Y, ok = p.FindSpot(it.Parent, it.W, it.H); !ok {
					return p, fmt.Errorf("items[%s]: no place for %dx%d", ci.ID, it.W, it.H)
				}
			}
			p.Items = append(p.Items, it)
		}
	}
	p.Grid.Rows = grow(p.Grid.Rows, bottom(p.Items, ""))
	return p, nil
}

func bottom(items []board.Item, parent string) (n int) {
	for _, it := range items {
		if it.Parent == parent {
			n = max(n, it.Y+it.H)
		}
	}
	return n
}

func grow(rows []string, n int) []string {
	for len(rows) < min(n, board.MaxRows) {
		rows = append(rows, rows[len(rows)-1])
	}
	return rows
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// backup keeps the state before an import next to the database, with the
// secrets encrypted by the same key.
func (s *Service) backup(ctx context.Context) error {
	b, err := s.export(ctx, s.sealOptions)
	if err != nil {
		return err
	}
	dir := filepath.Join(s.Reg.Dir(), "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	const prefix = "before-import-"
	if err := os.WriteFile(filepath.Join(dir, prefix+time.Now().Format("20060102-150405.000")+".yaml"), b, 0o600); err != nil {
		return err
	}
	old, _ := filepath.Glob(filepath.Join(dir, prefix+"*.yaml")) // sorted, oldest first
	for _, f := range old[:max(0, len(old)-keepBackups)] {
		_ = os.Remove(f)
	}
	return nil
}

func (s *Service) sealOptions(o map[string]any) map[string]any {
	return board.ReplaceSecrets(o, func(v string) any { return board.WrapSecret(s.Store.SealSecret(v)) })
}

// SealBackups encrypts the secrets in backups written by older versions.
func (s *Service) SealBackups() error {
	files, _ := filepath.Glob(filepath.Join(s.Reg.Dir(), "backups", "before-import-*.yaml"))
	var problems []error
	for _, name := range files {
		if err := s.sealBackup(name); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", name, err))
		}
	}
	return errors.Join(problems...)
}

func (s *Service) sealBackup(name string) error {
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	f, err := parseConfig(b, nil)
	if err != nil {
		return err
	}
	plain := false
	for _, p := range f.Pages {
		for i, it := range p.Items {
			board.ReplaceSecrets(it.Options, func(v string) any { plain = plain || !secret.IsSealed(v); return nil })
			p.Items[i].Options = s.sealOptions(it.Options)
		}
	}
	if !plain {
		return nil
	}
	if b, err = configYAML(f); err != nil {
		return err
	}
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

func (s *Server) getExport(w http.ResponseWriter, r *http.Request) {
	b, err := s.Service.Export(r.Context(), false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="homedash-`+time.Now().Format("2006-01-02")+`.yaml"`)
	_, _ = w.Write(b)
}

// postImport takes the file as the body. ?mode=replace also deletes the pages
// that are not in it, ?dry=1 only reports.
func (s *Server) postImport(w http.ResponseWriter, r *http.Request) (any, error) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxConfig))
	if err != nil {
		return nil, err
	}
	f, err := parseConfig(b, nil)
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	return s.Service.Import(r.Context(), actorOf(r), f, importOptions{Replace: q.Get("mode") == "replace", DryRun: q.Get("dry") == "1"})
}

// ImportFile applies a configuration from the command line.
func (s *Service) ImportFile(ctx context.Context, src []byte, replace bool) (ImportReport, error) {
	f, err := parseConfig(src, nil)
	if err != nil {
		return ImportReport{}, err
	}
	return s.Import(ctx, actor{Name: "command line"}, f, importOptions{Replace: replace})
}
