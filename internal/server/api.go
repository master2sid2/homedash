package server

import (
	"cmp"
	"errors"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/i18n"
	"github.com/master2sid2/homedash/internal/module"
	"github.com/master2sid2/homedash/internal/version"
)

const maxUpload = 20 << 20

func (s *Server) apiRoutes(mux *http.ServeMux) {
	handle := func(pattern string, fn func(w http.ResponseWriter, r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			v, err := fn(w, r)
			switch {
			case err != nil:
				s.fail(w, r, err)
			case v == nil:
				w.WriteHeader(http.StatusNoContent)
			default:
				writeJSON(w, http.StatusOK, v)
			}
		})
	}
	handle("GET /api/state", s.getState)
	handle("PUT /api/settings", s.putSettings)
	handle("POST /api/pages", s.postPage)
	handle("PUT /api/pages/order", s.orderPages)
	handle("GET /api/pages/{id}", s.getPage)
	handle("PUT /api/pages/{id}", s.putPage)
	handle("DELETE /api/pages/{id}", s.deletePage)
	handle("GET /api/pages/{id}/revisions", s.getRevisions)
	handle("POST /api/pages/{id}/revisions/{rev}/restore", s.restoreRevision)
	handle("GET /api/pages/{id}/items/{item}/render", s.renderItem)
	handle("POST /api/render", s.renderDraft)
	handle("GET /api/widgets", s.getWidgets)
	handle("GET /api/widgets/{id}", s.getWidget)
	handle("POST /api/widgets", s.postWidget)
	handle("PUT /api/widgets/{id}", s.putWidget)
	handle("DELETE /api/widgets/{id}", s.deleteWidget)
	handle("POST /api/widgets/convert", s.convertWidget)
	handle("POST /api/widgets/preview", s.previewWidget)
	handle("GET /api/assets", func(_ http.ResponseWriter, r *http.Request) (any, error) { return s.Service.Store.Assets(r.Context()) })
	handle("POST /api/assets", s.postAsset)
	handle("DELETE /api/assets/{id}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.Service.Store.DeleteAsset(r.Context(), r.PathValue("id"))
	})
	handle("GET /api/tokens", s.getTokens)
	handle("POST /api/tokens", s.postToken)
	handle("DELETE /api/tokens/{id}", s.deleteToken)
	handle("POST /api/import", s.postImport)
	handle("GET /api/provisioning", func(http.ResponseWriter, *http.Request) (any, error) { return s.Service.ProvisionStatus(), nil })
	mux.HandleFunc("GET /api/export", s.getExport)
	mux.HandleFunc("GET /api/events", s.events)
	mux.HandleFunc("GET /api/docs/modules", s.moduleDocs)
}

func langOf(r *http.Request) string {
	if l := r.URL.Query().Get("lang"); i18n.Get(l) != nil {
		return l
	}
	return i18n.Default
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id < 1 {
		return 0, &httpError{http.StatusNotFound, "not_found", "not found"}
	}
	return id, nil
}

func masked(pages []board.Page) []board.Page {
	out := make([]board.Page, len(pages))
	for i, p := range pages {
		out[i] = p.Masked()
	}
	return out
}

func (s *Server) getState(_ http.ResponseWriter, r *http.Request) (any, error) {
	st, err := s.Service.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	pages, err := s.Service.Store.Pages(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"settings": st, "pages": masked(pages), "version": version.Get(), "read_only": s.ReadOnly, "languages": i18n.Langs,
	}, nil
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) (any, error) {
	v := board.DefaultSettings()
	if err := readJSON(w, r, &v); err != nil {
		return nil, err
	}
	return s.Service.SaveSettings(r.Context(), actorOf(r), v)
}

func (s *Server) getPage(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	p, err := s.Service.Store.Page(r.Context(), id)
	return p.Masked(), err
}

func (s *Server) postPage(w http.ResponseWriter, r *http.Request) (any, error) {
	var p board.Page
	if err := readJSON(w, r, &p); err != nil {
		return nil, err
	}
	out, err := s.Service.CreatePage(r.Context(), actorOf(r), p)
	return out.Masked(), err
}

// putPage saves a page; "version" must be the version the edit started from.
func (s *Server) putPage(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	var p board.Page
	if err := readJSON(w, r, &p); err != nil {
		return nil, err
	}
	if p.Version == 0 {
		return nil, &httpError{http.StatusUnprocessableEntity, "version_required", "send the version you started from"}
	}
	p.ID = id
	out, err := s.Service.SavePage(r.Context(), actorOf(r), p, p.Version)
	return out.Masked(), err
}

func (s *Server) deletePage(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return nil, s.Service.DeletePage(r.Context(), actorOf(r), id)
}

func (s *Server) orderPages(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	if err := s.Service.Store.OrderPages(r.Context(), in.IDs); err != nil {
		return nil, err
	}
	s.Service.changed(actorOf(r), "pages", 0)
	return nil, nil
}

func (s *Server) getRevisions(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return s.Service.Store.Revisions(r.Context(), id)
}

func (s *Server) restoreRevision(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	rev, err := pathID(r, "rev")
	if err != nil {
		return nil, err
	}
	p, err := s.Service.RestorePage(r.Context(), actorOf(r), id, rev)
	if err != nil {
		return nil, err
	}
	return p.Masked(), nil
}

func (s *Server) renderItem(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return s.Service.RenderItem(r.Context(), id, r.PathValue("item"), langOf(r))
}

// renderDraft renders an item that is being edited and not saved yet.
func (s *Server) renderDraft(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		PageID  int64          `json:"page_id"`
		ItemID  string         `json:"item_id"`
		Widget  string         `json:"widget"`
		Options map[string]any `json:"options"`
		Fields  []string       `json:"fields"`
		Blocks  []string       `json:"blocks"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	def, ok := s.Service.Reg.Widget(in.Widget)
	if !ok {
		return nil, module.ErrNotFound
	}
	opts, err := s.Service.draftOptions(r.Context(), def, in.PageID, in.ItemID, in.Options)
	if err != nil {
		return nil, err
	}
	return s.Service.Engine.Render(r.Context(), def.Arrange(in.Blocks, in.Fields), opts, langOf(r), false), nil
}

type widgetInfo struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Icon        string          `json:"icon"`
	Category    string          `json:"category"`
	Author      string          `json:"author,omitempty"`
	Size        module.Size     `json:"size"`
	Header      string          `json:"header,omitempty"`
	Container   bool            `json:"container,omitempty"`
	Options     []module.Option `json:"options"`
	Builtin     bool            `json:"builtin"`
	Blocks      []module.Part   `json:"blocks"` // can be hidden and moved, as can the values in them
}

func infoOf(w *module.Widget, lang string, dict map[string]string) widgetInfo {
	parts := w.LocalParts(lang, dict)
	w = w.Localize(lang, dict)
	return widgetInfo{w.ID, w.Name, w.Description, w.Icon, w.Category, w.Author, w.Size, w.Header, w.Container, w.Options, w.Builtin, parts}
}

func (s *Server) getWidgets(_ http.ResponseWriter, r *http.Request) (any, error) {
	lang, reg := langOf(r), s.Service.Reg
	widgets := []widgetInfo{}
	for _, w := range reg.Widgets() {
		widgets = append(widgets, infoOf(w, lang, reg.Dict(lang)))
	}
	plugins := []*module.Plugin{}
	for _, p := range reg.Plugins() {
		plugins = append(plugins, p.Localize(lang, reg.Dict(lang)))
	}
	return map[string]any{"widgets": widgets, "plugins": plugins, "problems": reg.Problems(), "dir": reg.Dir()}, nil
}

func (s *Server) getWidget(_ http.ResponseWriter, r *http.Request) (any, error) {
	w, ok := s.Service.Reg.Widget(r.PathValue("id"))
	if !ok {
		return nil, module.ErrNotFound
	}
	return map[string]any{"definition": w, "yaml": w.Source, "builtin": w.Builtin}, nil
}

type yamlBody struct {
	YAML string `json:"yaml"`
}

func (s *Server) saveWidget(w http.ResponseWriter, r *http.Request, id string) (any, error) {
	var in yamlBody
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	def, err := module.ParseWidget(in.YAML)
	if err != nil {
		return nil, &board.ValidationError{Problems: []string{err.Error()}}
	}
	if id != "" && def.ID != id {
		return nil, &board.ValidationError{Problems: []string{"id: cannot be changed for an existing widget"}}
	}
	def, err = s.Service.Reg.SaveWidget(in.YAML, id == "")
	if err != nil {
		return nil, moduleWriteError(err)
	}
	s.Service.changed(actorOf(r), "modules", 0)
	return map[string]any{"definition": def, "yaml": def.Source}, nil
}

func moduleWriteError(err error) error {
	if errors.Is(err, module.ErrExists) || errors.Is(err, module.ErrBuiltin) || errors.Is(err, module.ErrNotFound) {
		return err
	}
	return &httpError{http.StatusInternalServerError, "widget_write", err.Error()}
}

func (s *Server) postWidget(w http.ResponseWriter, r *http.Request) (any, error) {
	return s.saveWidget(w, r, "")
}

func (s *Server) putWidget(w http.ResponseWriter, r *http.Request) (any, error) {
	return s.saveWidget(w, r, r.PathValue("id"))
}

func (s *Server) deleteWidget(_ http.ResponseWriter, r *http.Request) (any, error) {
	if err := s.Service.Reg.DeleteWidget(r.PathValue("id")); err != nil {
		return nil, moduleWriteError(err)
	}
	s.Service.changed(actorOf(r), "modules", 0)
	return nil, nil
}

type draftWidget struct {
	YAML       string         `json:"yaml"`
	Definition *module.Widget `json:"definition"`
}

// parse accepts either form; the error text is meant for the editor.
func (d draftWidget) parse() (*module.Widget, error) {
	if d.Definition == nil {
		return module.ParseWidget(d.YAML)
	}
	// The round trip applies the same rules as for files.
	src, err := d.Definition.YAML()
	if err != nil {
		return nil, err
	}
	return module.ParseWidget(src)
}

// convertWidget translates between the visual editor's JSON and YAML.
func (s *Server) convertWidget(w http.ResponseWriter, r *http.Request) (any, error) {
	var in draftWidget
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	def, err := in.parse()
	out := map[string]any{"definition": def, "error": ""}
	if err != nil {
		out["error"] = err.Error()
	}
	switch {
	case def != nil && in.Definition == nil:
		out["yaml"] = in.YAML
	case def != nil:
		out["yaml"] = def.Source
	case in.Definition != nil:
		src, _ := in.Definition.YAML()
		out["yaml"] = src
	}
	return out, nil
}

// previewWidget runs an unsaved definition and returns the raw data too.
func (s *Server) previewWidget(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		draftWidget
		Options map[string]any `json:"options"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	def, err := in.parse()
	if err != nil {
		return map[string]any{"error": err.Error()}, nil
	}
	return map[string]any{"error": "", "result": s.Service.Engine.Render(r.Context(), def, in.Options, langOf(r), true)}, nil
}

func (s *Server) postAsset(w http.ResponseWriter, r *http.Request) (any, error) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
	if err != nil {
		return nil, err
	}
	mime := pictureType(data, r.Header.Get("Content-Type"))
	if mime == "" {
		return nil, &httpError{http.StatusUnsupportedMediaType, "not_image", "only pictures can be uploaded"}
	}
	name := path.Base(cmp.Or(r.URL.Query().Get("name"), "image"))
	if n := []rune(name); len(n) > 100 {
		name = string(n[:100])
	}
	return s.Service.Store.SaveAsset(r.Context(), name, mime, data)
}

// pictureType returns the media type of a picture, "" for anything else. SVG and
// AVIF need the claimed type, because they are not recognised by content.
func pictureType(data []byte, claimed string) string {
	mime, _, _ := strings.Cut(http.DetectContentType(data), ";")
	switch {
	case strings.HasPrefix(claimed, "image/svg") && strings.Contains(string(data[:min(len(data), 2048)]), "<svg"):
		return "image/svg+xml"
	case strings.HasPrefix(claimed, "image/avif") && len(data) > 12 && string(data[4:8]) == "ftyp":
		return "image/avif"
	case strings.HasPrefix(mime, "image/"):
		return mime
	}
	return ""
}

// browserOnly keeps tokens from creating more tokens.
func (s *Server) browserOnly(r *http.Request) error {
	if tokenOf(r.Context()) != nil {
		return &httpError{http.StatusForbidden, "browser_only", "tokens cannot manage tokens"}
	}
	if s.ReadOnly {
		return &httpError{http.StatusForbidden, "read_only", "the board is read-only"}
	}
	return nil
}

func (s *Server) getTokens(_ http.ResponseWriter, r *http.Request) (any, error) {
	if err := s.browserOnly(r); err != nil {
		return nil, err
	}
	return s.Service.Store.Tokens(r.Context())
}

func (s *Server) postToken(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := s.browserOnly(r); err != nil {
		return nil, err
	}
	var in struct {
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	t, secret, err := s.Service.Store.CreateToken(r.Context(), in.Name, in.Scope)
	return map[string]any{"token": t, "secret": secret}, err
}

func (s *Server) deleteToken(_ http.ResponseWriter, r *http.Request) (any, error) {
	if err := s.browserOnly(r); err != nil {
		return nil, err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return nil, s.Service.Store.DeleteToken(r.Context(), id)
}

// events streams changes to open boards (server-sent events).
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	ch, cancel := s.Service.Hub.subscribe()
	defer cancel()
	_, _ = io.WriteString(w, ": connected\n\n")
	if rc.Flush() != nil {
		return
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		msg := []byte(": ping\n\n")
		select {
		case <-r.Context().Done():
			return
		case <-s.stop:
			return
		case <-ping.C:
		case b := <-ch:
			msg = append(append([]byte("data: "), b...), "\n\n"...)
		}
		if _, err := w.Write(msg); err != nil || rc.Flush() != nil {
			return
		}
	}
}
