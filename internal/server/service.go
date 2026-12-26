package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/i18n"
	"github.com/master2sid2/homedash/internal/module"
	"github.com/master2sid2/homedash/internal/render"
	"github.com/master2sid2/homedash/internal/store"
)

// Service holds the operations shared by the REST API and the MCP server.
type Service struct {
	Store  *store.Store
	Reg    *module.Registry
	Engine *render.Engine
	Hub    *Hub

	provision provisioner
}

var errLocked = &httpError{http.StatusConflict, "page_locked", "the page is managed by a provisioning file"}

// event tells open boards what changed.
type event struct {
	Type   string `json:"type"` // page, pages, settings, modules
	PageID int64  `json:"page_id,omitempty"`
	Client string `json:"client,omitempty"` // tab that made the change
	Actor  string `json:"actor,omitempty"`
}

// actor identifies who makes a change.
type actor struct {
	Name   string // "browser" or "token: <name>"
	Client string
}

func (s *Service) changed(a actor, typ string, page int64) {
	slog.Info("changed", "what", typ, "page", page, "actor", a.Name)
	s.Hub.Send(event{Type: typ, PageID: page, Client: a.Client, Actor: a.Name})
}

// prepareItems wraps new secrets, resolves masked ones against the stored page
// and refuses unknown widgets (unless they were already there).
func (s *Service) prepareItems(items []board.Item, stored []board.Item) error {
	return prepareItems(s.Reg.Widget, items, stored)
}

func prepareItems(widget func(id string) (*module.Widget, bool), items []board.Item, stored []board.Item) error {
	old := map[string]board.Item{}
	for _, it := range stored {
		old[it.ID] = it
	}
	var problems []string
	for i, it := range items {
		box := slices.IndexFunc(items, func(o board.Item) bool { return o.ID == it.Parent })
		if it.Parent == "" || box < 0 {
			continue // Validate reports unknown parents
		}
		if w, ok := widget(items[box].Widget); ok && !w.Container {
			problems = append(problems, fmt.Sprintf("items[%d]: a %s cannot hold other widgets", i, w.ID))
		}
	}
	for i := range items {
		it := &items[i]
		prev, had := old[it.ID]
		if !had && it.CopyOf != "" {
			prev = old[it.CopyOf]
		}
		it.CopyOf = ""
		if prev.Widget != it.Widget {
			prev.Options = nil // a secret belongs to its widget
		}
		w, ok := widget(it.Widget)
		if !ok && (!had || prev.Widget != it.Widget) {
			problems = append(problems, fmt.Sprintf("items[%d]: there is no widget %q", i, it.Widget))
			continue
		}
		it.Options = board.MergeSecrets(it.Options, prev.Options, func(k string) bool { return ok && w.IsSecret(k) })
	}
	if len(problems) > 0 {
		return &board.ValidationError{Problems: problems}
	}
	return nil
}

// SavePage replaces the content of a page.
func (s *Service) SavePage(ctx context.Context, a actor, in board.Page, expect int64) (board.Page, error) {
	return s.EditPage(ctx, a, in.ID, expect, func(p *board.Page) error {
		p.Title, p.Slug, p.Icon, p.Grid, p.Background, p.Items = in.Title, in.Slug, in.Icon, in.Grid, in.Background, in.Items
		return nil
	})
}

// EditPage changes a page through fn; items may carry new or masked secrets.
func (s *Service) EditPage(ctx context.Context, a actor, id, expect int64, fn func(*board.Page) error) (board.Page, error) {
	p, err := s.Store.UpdatePage(ctx, id, expect, a.Name, func(p *board.Page) error {
		if p.Locked {
			return errLocked
		}
		stored := p.Items
		p.Items = append([]board.Item(nil), p.Items...)
		if err := fn(p); err != nil {
			return err
		}
		return s.prepareItems(p.Items, stored)
	})
	if err != nil {
		return p, err
	}
	s.changed(a, "page", id)
	return p, nil
}

// DeletePage removes a page and everything only it used.
func (s *Service) DeletePage(ctx context.Context, a actor, id int64) error {
	if err := s.unlocked(ctx, id); err != nil {
		return err
	}
	if err := s.Store.DeletePage(ctx, id, s.assetInWidget); err != nil {
		return err
	}
	s.changed(a, "pages", id)
	return nil
}

// RestorePage puts an earlier state back.
func (s *Service) RestorePage(ctx context.Context, a actor, id, rev int64) (board.Page, error) {
	if err := s.unlocked(ctx, id); err != nil {
		return board.Page{}, err
	}
	p, err := s.Store.RestoreRevision(ctx, id, rev, a.Name)
	if err == nil {
		s.changed(a, "page", id)
	}
	return p, err
}

func (s *Service) unlocked(ctx context.Context, id int64) error {
	p, err := s.Store.Page(ctx, id)
	if err == nil && p.Locked {
		err = errLocked
	}
	return err
}

// assetInWidget reports whether a custom widget shows an upload.
func (s *Service) assetInWidget(id string) bool {
	return slices.ContainsFunc(s.Reg.Widgets(), func(w *module.Widget) bool { return !w.Builtin && strings.Contains(w.Source, id) })
}

// CreatePage adds a page.
func (s *Service) CreatePage(ctx context.Context, a actor, p board.Page) (board.Page, error) {
	p.Source, p.Locked = "", false
	if len(p.Grid.Columns) == 0 {
		p.Grid = board.DefaultGrid()
	}
	if err := s.prepareItems(p.Items, nil); err != nil {
		return p, err
	}
	if err := p.Validate(); err != nil {
		return p, err
	}
	out, err := s.Store.CreatePage(ctx, p)
	if err == nil {
		s.changed(a, "pages", out.ID)
	}
	return out, err
}

// SaveSettings validates and stores the settings.
func (s *Service) SaveSettings(ctx context.Context, a actor, v board.Settings) (board.Settings, error) {
	if err := v.Validate(i18n.Codes()); err != nil {
		return v, err
	}
	if err := s.Store.SaveSettings(ctx, v); err != nil {
		return v, err
	}
	s.changed(a, "settings", 0)
	return v, nil
}

// RenderItem renders a stored item.
func (s *Service) RenderItem(ctx context.Context, pageID int64, itemID, lang string) (render.Result, error) {
	p, err := s.Store.Page(ctx, pageID)
	if err != nil {
		return render.Result{}, err
	}
	for _, it := range p.Items {
		if it.ID != itemID {
			continue
		}
		w, ok := s.Reg.Widget(it.Widget)
		if !ok {
			return render.Result{}, fmt.Errorf("%w: %s", module.ErrNotFound, it.Widget)
		}
		return s.Engine.Render(ctx, w.Arrange(it.Style.Blocks, it.Style.Fields), board.RevealOptions(it.Options), lang, false), nil
	}
	return render.Result{}, store.ErrNotFound
}

// draftOptions resolves the options of an unsaved item.
func (s *Service) draftOptions(ctx context.Context, w *module.Widget, pageID int64, itemID string, in map[string]any) (map[string]any, error) {
	var stored map[string]any
	if pageID != 0 && itemID != "" {
		p, err := s.Store.Page(ctx, pageID)
		if err != nil {
			return nil, err
		}
		for _, it := range p.Items {
			if it.ID == itemID && it.Widget == w.ID {
				stored = it.Options
			}
		}
	}
	return board.RevealOptions(board.MergeSecrets(in, stored, w.IsSecret)), nil
}

// Hub broadcasts events to the open boards.
type Hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

// NewHub creates a hub.
func NewHub() *Hub { return &Hub{subs: map[chan []byte]struct{}{}} }

// Send delivers an event; a subscriber that does not keep up misses it.
func (h *Hub) Send(e event) {
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- b:
		default:
		}
	}
}

func (h *Hub) subscribe() (<-chan []byte, func()) {
	ch := make(chan []byte, 16)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}

// ModulesChanged tells the open boards that module files changed on disk.
func (s *Service) ModulesChanged() { s.changed(actor{Name: "disk"}, "modules", 0) }
