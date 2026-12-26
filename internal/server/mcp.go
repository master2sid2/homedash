package server

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/master2sid2/homedash/docs"
	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/i18n"
	"github.com/master2sid2/homedash/internal/module"
	"github.com/master2sid2/homedash/internal/store"
	"github.com/master2sid2/homedash/internal/version"
)

const mcpInstructions = `HomeDash is a self-hosted dashboard. A page has a grid of columns and rows; widgets occupy rectangles of cells (x, y are zero-based, w, h are spans) and must not overlap.
Start with get_board and list_widgets. Changes appear in open browsers at once, and every change can be undone from the page history, so work in small steps and check the result with render_item.
Secret options are shown as {"$secret": true}; send that value back to keep the stored secret, or a plain string to replace it. Ask the user for credentials you do not have.
For a service without a built-in widget call get_widget_format, try a definition with preview_widget and store it with save_widget.`

// mcpHandler serves the Model Context Protocol, so an AI assistant can build
// the board. A read token gets only the reading tools.
func (s *Server) mcpHandler() http.Handler {
	return mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		t := tokenOf(r.Context())
		if t == nil {
			return nil
		}
		return s.mcpServer(actorOf(r), t.Scope == store.ScopeWrite)
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, DisableLocalhostProtection: true}) // Host is checked by checkHost
}

type none struct{}

type pageArg struct {
	PageID int64 `json:"page_id" jsonschema:"page id from get_board"`
}

type itemArg struct {
	PageID int64  `json:"page_id" jsonschema:"page id from get_board"`
	ItemID string `json:"item_id" jsonschema:"item id from get_board"`
}

type itemFields struct {
	Title   *string        `json:"title,omitempty" jsonschema:"title in the widget header; empty = the widget name"`
	Icon    *string        `json:"icon,omitempty" jsonschema:"dashboard-icons name such as jellyfin, mdi:name, ui:name, emoji or image URL"`
	Href    *string        `json:"href,omitempty" jsonschema:"link of the header"`
	X       *int           `json:"x,omitempty" jsonschema:"first column, from 0"`
	Y       *int           `json:"y,omitempty" jsonschema:"first row, from 0"`
	W       *int           `json:"w,omitempty" jsonschema:"width in columns"`
	H       *int           `json:"h,omitempty" jsonschema:"height in rows"`
	Options map[string]any `json:"options,omitempty" jsonschema:"widget options by key; only the listed keys change"`
	Card    *string        `json:"card,omitempty" jsonschema:"glass, solid, outline, plain, or empty for the board default"`
	Accent  *string        `json:"accent,omitempty" jsonschema:"hex colour or empty"`
	Density *string        `json:"density,omitempty" jsonschema:"compact, normal, or empty for the board default"`
	Fold    *string        `json:"fold,omitempty" jsonschema:"lets visitors fold the widget: open or closed is the initial state, empty = cannot be folded. A container with widgets inside can always be folded unless this is locked"`
	Scale   *string        `json:"scale,omitempty" jsonschema:"fit = shrink the content to the size of the widget instead of scrolling"`
	Blocks  *[]string      `json:"blocks,omitempty" jsonschema:"blocks of the widget to show, by id from list_widgets, in this order; an empty list = all of them"`
	Fields  *[]string      `json:"fields,omitempty" jsonschema:"values to show inside the blocks, by id from list_widgets, in this order; an empty list = all of them"`
	Parent  *string        `json:"parent,omitempty" jsonschema:"id of a container item (a widget with container: true, such as heading) to put this item in; x and y then count from its corner and it has as many columns as the container is wide. Give the container one row of height for its title plus the rows of its items. Empty = directly on the page"`
}

func (f itemFields) apply(it *board.Item) {
	set(&it.Title, f.Title)
	set(&it.Icon, f.Icon)
	set(&it.Href, f.Href)
	set(&it.X, f.X)
	set(&it.Y, f.Y)
	set(&it.W, f.W)
	set(&it.H, f.H)
	set(&it.Style.Card, f.Card)
	set(&it.Style.Accent, f.Accent)
	set(&it.Style.Density, f.Density)
	set(&it.Style.Fold, f.Fold)
	set(&it.Style.Scale, f.Scale)
	set(&it.Style.Blocks, f.Blocks)
	set(&it.Style.Fields, f.Fields)
	set(&it.Parent, f.Parent)
	opts := maps.Clone(it.Options)
	if opts == nil {
		opts = map[string]any{}
	}
	maps.Copy(opts, f.Options)
	it.Options = opts
}

func set[T any](dst, src *T) {
	if src != nil {
		*dst = *src
	}
}

type addItemArgs struct {
	PageID int64  `json:"page_id" jsonschema:"page id from get_board"`
	Widget string `json:"widget" jsonschema:"widget id from list_widgets"`
	itemFields
}

type updateItemArgs struct {
	PageID int64  `json:"page_id"`
	ItemID string `json:"item_id"`
	itemFields
}

type gridArgs struct {
	PageID   int64    `json:"page_id"`
	Columns  []string `json:"columns,omitempty" jsonschema:"column sizes: 1fr, 240px or auto; at most 24"`
	Rows     []string `json:"rows,omitempty" jsonschema:"row sizes: 84px, 1fr (shares the screen height) or auto; at most 60"`
	Gap      *int     `json:"gap,omitempty" jsonschema:"pixels between cells, 0..80"`
	Padding  *int     `json:"padding,omitempty" jsonschema:"pixels around the grid, 0..200"`
	MaxWidth *int     `json:"max_width,omitempty" jsonschema:"pixels, 0 = full width"`
}

type createPageArgs struct {
	Title   string   `json:"title"`
	Icon    string   `json:"icon,omitempty"`
	Columns []string `json:"columns,omitempty"`
	Rows    []string `json:"rows,omitempty"`
}

type appearanceArgs struct {
	Title       *string        `json:"title,omitempty" jsonschema:"board name"`
	Theme       *string        `json:"theme,omitempty" jsonschema:"auto, light or dark"`
	Accent      *string        `json:"accent,omitempty" jsonschema:"hex colour"`
	Card        *string        `json:"card,omitempty" jsonschema:"glass, solid, outline or plain"`
	CardOpacity *int           `json:"card_opacity,omitempty" jsonschema:"0..100"`
	Density     *string        `json:"density,omitempty" jsonschema:"compact, or empty for the normal size"`
	Radius      *int           `json:"radius,omitempty" jsonschema:"corner radius in pixels, 0..40"`
	Background  map[string]any `json:"background,omitempty" jsonschema:"fields to change, as shown by get_board: type (color, gradient, image), color, colors, angle, animate, image, fit, blur, brightness, saturation, dim, vignette, grain, effect (an effect plugin id from list_widgets), params (its options)"`
}

type draftArgs struct {
	YAML    string         `json:"yaml" jsonschema:"complete widget definition"`
	Options map[string]any `json:"options,omitempty" jsonschema:"option values for the test run"`
}

type yamlArgs struct {
	YAML string `json:"yaml" jsonschema:"complete widget definition"`
}

type idArg struct {
	ID string `json:"id"`
}

func (s *Server) mcpServer(a actor, write bool) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "homedash", Title: "HomeDash", Version: version.Get()}, &mcp.ServerOptions{Instructions: mcpInstructions})
	svc := s.Service

	tool(srv, "get_board", "All pages with their grids and items, plus the appearance settings", true, func(ctx context.Context, _ none) (any, error) {
		st, err := svc.Store.Settings(ctx)
		if err != nil {
			return nil, err
		}
		pages, err := svc.Store.Pages(ctx)
		return map[string]any{"settings": st, "pages": masked(pages)}, err
	})
	tool(srv, "list_widgets", "Available widgets with their options, effect and source plugins, and module files that failed to load", true, func(context.Context, none) (any, error) {
		list := []widgetInfo{}
		for _, w := range svc.Reg.Widgets() {
			list = append(list, infoOf(w, i18n.Default, nil))
		}
		return map[string]any{"widgets": list, "plugins": svc.Reg.Plugins(), "problems": svc.Reg.Problems()}, nil
	})
	tool(srv, "get_widget", "YAML source of a widget, useful as an example", true, func(_ context.Context, in idArg) (any, error) {
		w, ok := svc.Reg.Widget(in.ID)
		if !ok {
			return nil, module.ErrNotFound
		}
		return map[string]any{"yaml": w.Source, "builtin": w.Builtin}, nil
	})
	tool(srv, "get_widget_format", "Documentation of the YAML format for custom widgets", true, func(context.Context, none) (any, error) {
		return docs.Widgets, nil
	})
	tool(srv, "render_item", "What an item currently shows, including errors of its data requests", true, func(ctx context.Context, in itemArg) (any, error) {
		return svc.RenderItem(ctx, in.PageID, in.ItemID, i18n.Default)
	})
	if !write {
		return srv
	}

	tool(srv, "add_item", "Place a widget on a page. Without x and y the first free spot is used, without w and h the widget's own size", false, func(ctx context.Context, in addItemArgs) (any, error) {
		w, ok := svc.Reg.Widget(in.Widget)
		if !ok {
			return nil, module.ErrNotFound
		}
		id := board.NewID()
		p, err := svc.EditPage(ctx, a, in.PageID, 0, func(p *board.Page) error {
			it := board.Item{ID: id, Widget: w.ID, W: min(w.Size.W, len(p.Grid.Columns)), H: min(w.Size.H, len(p.Grid.Rows))}
			in.apply(&it)
			if in.X == nil || in.Y == nil {
				if it.X, it.Y, ok = p.FindSpot(it.Parent, it.W, it.H); !ok {
					return fmt.Errorf("no free %dx%d spot; add rows with set_grid or give a smaller size", it.W, it.H)
				}
			}
			p.Items = append(p.Items, it)
			return nil
		})
		if err != nil {
			return nil, err
		}
		return findItem(p, id), nil
	})
	tool(srv, "update_item", "Change the position, size, options or look of an item", false, func(ctx context.Context, in updateItemArgs) (any, error) {
		p, err := svc.EditPage(ctx, a, in.PageID, 0, func(p *board.Page) error {
			i := slices.IndexFunc(p.Items, func(it board.Item) bool { return it.ID == in.ItemID })
			if i < 0 {
				return store.ErrNotFound
			}
			in.apply(&p.Items[i])
			return nil
		})
		if err != nil {
			return nil, err
		}
		return findItem(p, in.ItemID), nil
	})
	tool(srv, "remove_item", "Remove an item from a page. A container goes with everything inside it", false, func(ctx context.Context, in itemArg) (any, error) {
		_, err := svc.EditPage(ctx, a, in.PageID, 0, func(p *board.Page) error {
			n := len(p.Items)
			p.Items = slices.DeleteFunc(p.Items, func(it board.Item) bool { return it.ID == in.ItemID || it.Parent == in.ItemID })
			if len(p.Items) == n {
				return store.ErrNotFound
			}
			return nil
		})
		return "removed", err
	})
	tool(srv, "set_grid", "Change the columns, rows and spacing of a page. Items must still fit", false, func(ctx context.Context, in gridArgs) (any, error) {
		p, err := svc.EditPage(ctx, a, in.PageID, 0, func(p *board.Page) error {
			if in.Columns != nil {
				p.Grid.Columns = in.Columns
			}
			if in.Rows != nil {
				p.Grid.Rows = in.Rows
			}
			set(&p.Grid.Gap, in.Gap)
			set(&p.Grid.Padding, in.Padding)
			set(&p.Grid.MaxWidth, in.MaxWidth)
			return nil
		})
		return p.Grid, err
	})
	tool(srv, "create_page", "Add a page (a tab of the board)", false, func(ctx context.Context, in createPageArgs) (any, error) {
		p := board.Page{Title: in.Title, Icon: in.Icon, Grid: board.DefaultGrid()}
		if in.Columns != nil {
			p.Grid.Columns = in.Columns
		}
		if in.Rows != nil {
			p.Grid.Rows = in.Rows
		}
		return svc.CreatePage(ctx, a, p)
	})
	tool(srv, "undo_page", "Return a page to its state before the last change", false, func(ctx context.Context, in pageArg) (any, error) {
		revs, err := svc.Store.Revisions(ctx, in.PageID)
		if err != nil {
			return nil, err
		}
		if len(revs) == 0 {
			return nil, store.ErrNotFound
		}
		p, err := svc.RestorePage(ctx, a, in.PageID, revs[0].ID)
		if err != nil {
			return nil, err
		}
		return p.Masked(), nil
	})
	tool(srv, "set_appearance", "Change the board name, theme, colours, card style and background", false, func(ctx context.Context, in appearanceArgs) (any, error) {
		st, err := svc.Store.Settings(ctx)
		if err != nil {
			return nil, err
		}
		set(&st.Title, in.Title)
		set(&st.Theme, in.Theme)
		set(&st.Accent, in.Accent)
		set(&st.Card, in.Card)
		set(&st.CardOpacity, in.CardOpacity)
		set(&st.Radius, in.Radius)
		set(&st.Density, in.Density)
		if in.Background != nil {
			raw, err := json.Marshal(in.Background)
			if err != nil {
				return nil, err
			}
			if _, ok := in.Background["params"]; ok {
				st.Background.Params = nil // replaced, not merged
			}
			if err := json.Unmarshal(raw, &st.Background); err != nil {
				return nil, fmt.Errorf("background: %w", err)
			}
		}
		return svc.SaveSettings(ctx, a, st)
	})
	tool(srv, "preview_widget", "Run a widget definition without saving it; returns the drawn blocks, the raw data and errors", false, func(ctx context.Context, in draftArgs) (any, error) {
		w, err := module.ParseWidget(in.YAML)
		if err != nil {
			return nil, err
		}
		return svc.Engine.Render(ctx, w, in.Options, i18n.Default, true), nil
	})
	tool(srv, "save_widget", "Create or replace a custom widget file", false, func(_ context.Context, in yamlArgs) (any, error) {
		w, err := svc.Reg.SaveWidget(in.YAML, false)
		if err != nil {
			return nil, err
		}
		svc.changed(a, "modules", 0)
		return map[string]any{"id": w.ID, "file": w.Path}, nil
	})
	return srv
}

func findItem(p board.Page, id string) board.Item {
	for _, it := range p.Masked().Items {
		if it.ID == id {
			return it
		}
	}
	return board.Item{}
}

// tool registers a tool that answers with JSON (or plain text).
func tool[In any](srv *mcp.Server, name, description string, readOnly bool, fn func(context.Context, In) (any, error)) {
	mcp.AddTool(srv, &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly}},
		func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			v, err := fn(ctx, in)
			if err != nil {
				return nil, nil, err
			}
			text, ok := v.(string)
			if !ok {
				b, err := json.Marshal(v)
				if err != nil {
					return nil, nil, err
				}
				text = string(b)
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
		})
}
