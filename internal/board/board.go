// Package board defines the dashboard model (pages, grid, items, background,
// settings) and its validation. It has no storage or HTTP knowledge, so the
// REST API and the MCP server share exactly the same rules.
package board

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Limits of the model.
const (
	MaxColumns = 24
	MaxRows    = 60
	MaxItems   = 300

	maxFields = 60 // or blocks, of one widget
)

// Grid is the sliced canvas of a page. Tracks are CSS sizes: "1fr", "240px"
// or "auto".
type Grid struct {
	Columns  []string `json:"columns"`
	Rows     []string `json:"rows"`
	Gap      int      `json:"gap"`
	Padding  int      `json:"padding"`
	MaxWidth int      `json:"max_width"` // 0 = full width
}

// Item is one widget placed on the grid. X and Y are zero-based. Inside a
// container the grid has as many columns as the container is wide and as many
// rows as its items need.
type Item struct {
	ID      string         `json:"id"`
	Widget  string         `json:"widget"`
	Parent  string         `json:"parent,omitempty"` // id of the container it lies in; x and y then count from its corner
	Title   string         `json:"title"`
	Icon    string         `json:"icon"`
	Href    string         `json:"href"`
	X       int            `json:"x"`
	Y       int            `json:"y"`
	W       int            `json:"w"`
	H       int            `json:"h"`
	Options map[string]any `json:"options"`
	Style   ItemStyle      `json:"style"`

	// CopyOf names the item a duplicate was made from, so its secrets can be
	// copied on the server. Never stored.
	CopyOf string `json:"copy_of,omitempty"`
}

// ItemStyle overrides the board look for one item.
type ItemStyle struct {
	Card   string `json:"card"`   // "" = board default
	Accent string `json:"accent"` // "" = board accent
	Align  string `json:"align"`  // "", start, center, end (vertical)
	Header string `json:"header"` // "", hide

	Density string `json:"density"` // "" = board default, normal, compact
	Fold    string `json:"fold"`    // "" = cannot be folded, open, closed (initial state); containers: "" = open, locked = cannot be folded
	Scale   string `json:"scale"`   // "", fit = shrink the content instead of scrolling

	Blocks []string `json:"blocks,omitempty"` // blocks to show, in this order; empty = all
	Fields []string `json:"fields,omitempty"` // values to show, in this order; empty = all
}

// Background is the bottom layer of a page: a fill, image filters and an
// optional animated effect (a plugin of kind "effect").
type Background struct {
	Type       string         `json:"type"` // color, gradient, image
	Color      string         `json:"color"`
	Colors     []string       `json:"colors"`
	Angle      int            `json:"angle"`
	Animate    bool           `json:"animate"`
	Image      string         `json:"image"`
	Fit        string         `json:"fit"`        // cover, contain, tile
	Blur       int            `json:"blur"`       // px
	Brightness int            `json:"brightness"` // percent
	Saturation int            `json:"saturation"` // percent
	Dim        int            `json:"dim"`        // percent
	Vignette   int            `json:"vignette"`   // percent
	Grain      int            `json:"grain"`      // percent
	Effect     string         `json:"effect"`
	Params     map[string]any `json:"params"`
}

// Page is one board with its own grid.
type Page struct {
	ID         int64       `json:"id"`
	Slug       string      `json:"slug"`
	Title      string      `json:"title"`
	Icon       string      `json:"icon"`
	Position   int         `json:"position"`
	Version    int64       `json:"version"`
	Grid       Grid        `json:"grid"`
	Background *Background `json:"background"` // nil = board background
	Items      []Item      `json:"items"`

	Source string `json:"source,omitempty"` // provisioning file the page comes from
	Locked bool   `json:"locked,omitempty"` // only that file may change it
}

// Settings are the board-wide preferences.
type Settings struct {
	Title       string     `json:"title"`
	Language    string     `json:"language"`
	Theme       string     `json:"theme"` // auto, light, dark
	Accent      string     `json:"accent"`
	Card        string     `json:"card"` // glass, solid, outline, plain
	CardOpacity int        `json:"card_opacity"`
	Radius      int        `json:"radius"`
	Density     string     `json:"density"` // "" = normal, compact
	Background  Background `json:"background"`
}

// DefaultSettings is the look of a fresh installation.
func DefaultSettings() Settings {
	return Settings{
		Title: "HomeDash", Language: "", Theme: "auto", Accent: "#ff7a4d", Card: "glass", CardOpacity: 62, Radius: 14,
		Background: DefaultBackground(),
	}
}

// DefaultBackground is the fill used by new installations. The gradient with
// no colours follows the light/dark theme.
func DefaultBackground() Background {
	return Background{
		Type: "gradient", Colors: []string{}, Angle: 160, Fit: "cover", Brightness: 100, Saturation: 100,
		Grain: 12, Params: map[string]any{},
	}
}

// DefaultGrid is a 12-column canvas with a few rows.
func DefaultGrid() Grid {
	return Grid{Columns: Repeat("1fr", 12), Rows: Repeat("84px", 8), Gap: 14, Padding: 24}
}

// Repeat returns n copies of a track size.
func Repeat(size string, n int) []string { return slices.Repeat([]string{size}, n) }

// NewID returns a random item id.
func NewID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ValidationError lists everything wrong with a submitted object.
type ValidationError struct{ Problems []string }

func (e *ValidationError) Error() string { return strings.Join(e.Problems, "; ") }

// ErrInvalid reports whether err is a ValidationError.
func ErrInvalid(err error) bool {
	_, ok := errors.AsType[*ValidationError](err)
	return ok
}

type problems []string

func (p *problems) add(format string, args ...any) { *p = append(*p, fmt.Sprintf(format, args...)) }
func (p problems) err() error {
	if len(p) == 0 {
		return nil
	}
	return &ValidationError{Problems: p}
}

var (
	trackRe  = regexp.MustCompile(`^(auto|\d{1,4}(\.\d{1,3})?(fr|px))$`)
	colorRe  = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	slugRe   = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}_-]{0,63}$`)
	itemIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
	nonSlug  = regexp.MustCompile(`[^\p{L}\p{N}]+`)
)

// ValidColor reports whether s is a hex colour.
func ValidColor(s string) bool { return colorRe.MatchString(s) }

// Slugify derives a URL slug from a title.
func Slugify(title string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	if s == "" {
		s = "page"
	}
	return s
}

// SafeURL accepts http(s) and scheme-less links, so a stored link can never be
// a javascript: URL.
func SafeURL(s string) bool {
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "", "http", "https", "ssh", "rdp", "vnc", "mailto", "tel", "smb", "ftp", "steam":
		return true
	}
	return false
}

func oneOf(p *problems, field, v string, allowed ...string) {
	if !slices.Contains(allowed, v) {
		p.add("%s: %q is not one of %s", field, v, strings.Join(allowed, ", "))
	}
}

func between(p *problems, field string, v, lo, hi int) {
	if v < lo || v > hi {
		p.add("%s: %d is outside %d..%d", field, v, lo, hi)
	}
}

func maxLen(p *problems, field, v string, n int) {
	if utf8.RuneCountInString(v) > n {
		p.add("%s: longer than %d characters", field, n)
	}
}

// Validate normalises and checks a page.
func (pg *Page) Validate() error {
	var p problems
	pg.Title = strings.TrimSpace(pg.Title)
	if pg.Title == "" {
		p.add("title: required")
	}
	maxLen(&p, "title", pg.Title, 80)
	maxLen(&p, "icon", pg.Icon, 500)
	if pg.Slug == "" {
		pg.Slug = Slugify(pg.Title)
	}
	if !slugRe.MatchString(pg.Slug) {
		p.add("slug: use letters, digits, '-' and '_'")
	}
	g := &pg.Grid
	between(&p, "grid.columns", len(g.Columns), 1, MaxColumns)
	between(&p, "grid.rows", len(g.Rows), 1, MaxRows)
	for i, t := range g.Columns {
		if !trackRe.MatchString(t) {
			p.add("grid.columns[%d]: %q is not a size like 1fr, 240px or auto", i, t)
		}
	}
	for i, t := range g.Rows {
		if !trackRe.MatchString(t) {
			p.add("grid.rows[%d]: %q is not a size like 1fr, 84px or auto", i, t)
		}
	}
	between(&p, "grid.gap", g.Gap, 0, 80)
	between(&p, "grid.padding", g.Padding, 0, 200)
	between(&p, "grid.max_width", g.MaxWidth, 0, 6000)
	if pg.Background != nil {
		pg.Background.validate(&p, "background")
	}
	if pg.Items == nil {
		pg.Items = []Item{}
	}
	if len(pg.Items) > MaxItems {
		p.add("items: more than %d", MaxItems)
		return p.err()
	}
	seen, byID := map[string]bool{}, map[string]Item{}
	for _, it := range pg.Items {
		byID[it.ID] = it
	}
	for i := range pg.Items {
		it := &pg.Items[i]
		if it.ID == "" {
			it.ID = NewID()
		}
		name := fmt.Sprintf("items[%s]", it.ID)
		if !itemIDRe.MatchString(it.ID) {
			p.add("items[%d].id: invalid", i)
		}
		if seen[it.ID] {
			p.add("%s: duplicate id", name)
		}
		seen[it.ID] = true
		if it.Widget == "" {
			p.add("%s.widget: required", name)
		}
		if it.Options == nil {
			it.Options = map[string]any{}
		}
		maxLen(&p, name+".title", it.Title, 120)
		maxLen(&p, name+".icon", it.Icon, 500)
		if !SafeURL(it.Href) {
			p.add("%s.href: unsupported link", name)
		}
		oneOf(&p, name+".style.card", it.Style.Card, "", "glass", "solid", "outline", "plain")
		oneOf(&p, name+".style.align", it.Style.Align, "", "start", "center", "end")
		oneOf(&p, name+".style.header", it.Style.Header, "", "hide")
		oneOf(&p, name+".style.density", it.Style.Density, "", "normal", "compact")
		oneOf(&p, name+".style.fold", it.Style.Fold, "", "open", "closed", "locked")
		oneOf(&p, name+".style.scale", it.Style.Scale, "", "fit")
		for key, ids := range map[string][]string{"blocks": it.Style.Blocks, "fields": it.Style.Fields} {
			if len(ids) > maxFields {
				p.add("%s.style.%s: at most %d", name, key, maxFields)
			}
			for _, id := range ids {
				maxLen(&p, name+".style."+key, id, 120)
			}
		}
		if it.Style.Accent != "" && !ValidColor(it.Style.Accent) {
			p.add("%s.style.accent: not a hex colour", name)
		}
		cols, rows := len(g.Columns), len(g.Rows)
		if it.Parent != "" {
			box, ok := byID[it.Parent]
			if !ok || box.Parent != "" || it.Parent == it.ID {
				p.add("%s.parent: %q is not a container on this page", name, it.Parent)
				continue
			}
			cols, rows = box.W, MaxRows
		}
		if it.W < 1 || it.H < 1 || it.X < 0 || it.Y < 0 || it.X+it.W > cols || it.Y+it.H > rows {
			p.add("%s: x=%d y=%d w=%d h=%d does not fit the %dx%d grid", name, it.X, it.Y, it.W, it.H, cols, rows)
			continue
		}
		for _, o := range pg.Items[:i] {
			if it.Overlaps(o) {
				p.add("%s overlaps items[%s]", name, o.ID)
			}
		}
	}
	return p.err()
}

// Overlaps reports whether two items share a cell.
func (it Item) Overlaps(o Item) bool {
	return it.Parent == o.Parent && it.X < o.X+o.W && o.X < it.X+it.W && it.Y < o.Y+o.H && o.Y < it.Y+it.H
}

// FindSpot returns the first free place for a w x h item, reading order.
// parent is the container to look in, "" = the page.
func (pg *Page) FindSpot(parent string, w, h int) (x, y int, ok bool) {
	cols, rows := len(pg.Grid.Columns), len(pg.Grid.Rows)
	if parent != "" {
		cols, rows = 0, MaxRows
		for _, it := range pg.Items {
			if it.ID == parent {
				cols = it.W
			}
		}
	}
	for y := 0; y+h <= rows; y++ {
		for x := 0; x+w <= cols; x++ {
			c := Item{Parent: parent, X: x, Y: y, W: w, H: h}
			if !slices.ContainsFunc(pg.Items, c.Overlaps) {
				return x, y, true
			}
		}
	}
	return 0, 0, false
}

func (b *Background) validate(p *problems, f string) {
	oneOf(p, f+".type", b.Type, "color", "gradient", "image")
	if b.Fit == "" {
		b.Fit = "cover"
	}
	oneOf(p, f+".fit", b.Fit, "cover", "contain", "tile")
	if b.Color != "" && !ValidColor(b.Color) {
		p.add("%s.color: not a hex colour", f)
	}
	if b.Colors == nil {
		b.Colors = []string{}
	}
	if len(b.Colors) > 6 {
		p.add("%s.colors: at most 6", f)
	}
	for _, c := range b.Colors {
		if !ValidColor(c) {
			p.add("%s.colors: %q is not a hex colour", f, c)
		}
	}
	if b.Image != "" {
		if u, err := url.Parse(b.Image); err != nil || !slices.Contains([]string{"", "http", "https"}, u.Scheme) {
			p.add("%s.image: not an http(s) address", f)
		}
	}
	between(p, f+".angle", b.Angle, 0, 360)
	between(p, f+".blur", b.Blur, 0, 80)
	between(p, f+".brightness", b.Brightness, 0, 200)
	between(p, f+".saturation", b.Saturation, 0, 200)
	between(p, f+".dim", b.Dim, 0, 100)
	between(p, f+".vignette", b.Vignette, 0, 100)
	between(p, f+".grain", b.Grain, 0, 100)
	if b.Params == nil {
		b.Params = map[string]any{}
	}
}

// Validate normalises and checks the settings.
func (s *Settings) Validate(langs []string) error {
	var p problems
	s.Title = strings.TrimSpace(s.Title)
	if s.Title == "" {
		p.add("title: required")
	}
	maxLen(&p, "title", s.Title, 60)
	oneOf(&p, "theme", s.Theme, "auto", "light", "dark")
	oneOf(&p, "card", s.Card, "glass", "solid", "outline", "plain")
	oneOf(&p, "density", s.Density, "", "compact")
	oneOf(&p, "language", s.Language, append([]string{""}, langs...)...)
	if !ValidColor(s.Accent) {
		p.add("accent: not a hex colour")
	}
	between(&p, "card_opacity", s.CardOpacity, 0, 100)
	between(&p, "radius", s.Radius, 0, 40)
	s.Background.validate(&p, "background")
	return p.err()
}
