// Package module loads widgets and plugins: small YAML files that are built in
// or dropped into the data directory.
package module

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
)

// Option is one field of a settings form. Widgets and plugins share it.
type Option struct {
	Key         string   `yaml:"key" json:"key"`
	Label       string   `yaml:"label,omitempty" json:"label"`
	Type        string   `yaml:"type,omitempty" json:"type"`
	Default     any      `yaml:"default,omitempty" json:"default,omitempty"`
	Required    bool     `yaml:"required,omitempty" json:"required,omitempty"`
	Placeholder string   `yaml:"placeholder,omitempty" json:"placeholder,omitempty"`
	Multiline   bool     `yaml:"multiline,omitempty" json:"multiline,omitempty"` // secret: a text area, for keys and certificates
	Help        string   `yaml:"help,omitempty" json:"help,omitempty"`
	Choices     []Choice `yaml:"choices,omitempty" json:"choices,omitempty"`
	Min         *float64 `yaml:"min,omitempty" json:"min,omitempty"`
	Max         *float64 `yaml:"max,omitempty" json:"max,omitempty"`
	Step        *float64 `yaml:"step,omitempty" json:"step,omitempty"`
	Fields      []Option `yaml:"fields,omitempty" json:"fields,omitempty"` // type: list
}

// Choice is one entry of a select option.
type Choice struct {
	Value string `yaml:"value" json:"value"`
	Label string `yaml:"label,omitempty" json:"label"`
}

// OptionTypes are the supported form fields.
var OptionTypes = []string{"text", "textarea", "number", "range", "bool", "select", "url", "secret", "color", "icon", "list"}

// Request is one named data source of a widget.
type Request struct {
	Source   string            `yaml:"source,omitempty" json:"source,omitempty"`
	When     string            `yaml:"when,omitempty" json:"when,omitempty"`
	Cache    string            `yaml:"cache,omitempty" json:"cache,omitempty"`
	URL      string            `yaml:"url,omitempty" json:"url,omitempty"`
	Method   string            `yaml:"method,omitempty" json:"method,omitempty"`
	Headers  map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	Query    map[string]string `yaml:"query,omitempty" json:"query,omitempty"`
	JSON     any               `yaml:"json,omitempty" json:"json,omitempty"`
	Form     map[string]string `yaml:"form,omitempty" json:"form,omitempty"`
	Body     string            `yaml:"body,omitempty" json:"body,omitempty"`
	Format   string            `yaml:"format,omitempty" json:"format,omitempty"`
	Full     bool              `yaml:"full,omitempty" json:"full,omitempty"`
	Insecure any               `yaml:"insecure,omitempty" json:"insecure,omitempty"`
	Timeout  string            `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Plugin   string            `yaml:"plugin,omitempty" json:"plugin,omitempty"`
	Args     map[string]any    `yaml:"args,omitempty" json:"args,omitempty"`
}

// Entry is one line, tile, bar or ring of a block.
type Entry struct {
	Hidden  bool   `yaml:"hidden,omitempty" json:"hidden,omitempty"` // offered in the settings, off until chosen
	When    string `yaml:"when,omitempty" json:"when,omitempty"`
	Label   string `yaml:"label,omitempty" json:"label,omitempty"`
	Value   string `yaml:"value,omitempty" json:"value,omitempty"`
	Note    string `yaml:"note,omitempty" json:"note,omitempty"`
	Icon    string `yaml:"icon,omitempty" json:"icon,omitempty"`
	Image   string `yaml:"image,omitempty" json:"image,omitempty"`
	Href    string `yaml:"href,omitempty" json:"href,omitempty"`
	Status  string `yaml:"status,omitempty" json:"status,omitempty"`
	Color   string `yaml:"color,omitempty" json:"color,omitempty"`
	Percent string `yaml:"percent,omitempty" json:"percent,omitempty"`
	Group   string `yaml:"group,omitempty" json:"group,omitempty"` // links: subheading
}

// Column is one column of a table block.
type Column struct {
	Label string `yaml:"label" json:"label"`
	Value string `yaml:"value" json:"value"`
	Align string `yaml:"align,omitempty" json:"align,omitempty"`
}

// Block is one visual part of a widget.
type Block struct {
	Type    string   `yaml:"type" json:"type"`
	Name    string   `yaml:"name,omitempty" json:"name,omitempty"`     // shown in the settings of a placed widget
	Hidden  bool     `yaml:"hidden,omitempty" json:"hidden,omitempty"` // offered in the settings, off until chosen
	When    string   `yaml:"when,omitempty" json:"when,omitempty"`
	Items   []Entry  `yaml:"items,omitempty" json:"items,omitempty"`
	Each    string   `yaml:"each,omitempty" json:"each,omitempty"`
	Limit   string   `yaml:"limit,omitempty" json:"limit,omitempty"`
	Row     *Entry   `yaml:"row,omitempty" json:"row,omitempty"`
	Columns []Column `yaml:"columns,omitempty" json:"columns,omitempty"`
	Empty   string   `yaml:"empty,omitempty" json:"empty,omitempty"`
	Layout  string   `yaml:"layout,omitempty" json:"layout,omitempty"`
	Fold    string   `yaml:"fold,omitempty" json:"fold,omitempty"` // links: groups can be folded; open or closed

	Label  string `yaml:"label,omitempty" json:"label,omitempty"`
	Value  string `yaml:"value,omitempty" json:"value,omitempty"`
	Note   string `yaml:"note,omitempty" json:"note,omitempty"`
	Icon   string `yaml:"icon,omitempty" json:"icon,omitempty"`
	Text   string `yaml:"text,omitempty" json:"text,omitempty"`
	Format string `yaml:"format,omitempty" json:"format,omitempty"`
	Src    string `yaml:"src,omitempty" json:"src,omitempty"`
	Href   string `yaml:"href,omitempty" json:"href,omitempty"`
	Fit    string `yaml:"fit,omitempty" json:"fit,omitempty"`
	Size   string `yaml:"size,omitempty" json:"size,omitempty"`     // heading: font size in pixels
	Align  string `yaml:"align,omitempty" json:"align,omitempty"`   // heading: start, center, end
	VAlign string `yaml:"valign,omitempty" json:"valign,omitempty"` // heading: start, center, end

	Kind   string `yaml:"kind,omitempty" json:"kind,omitempty"`
	Values string `yaml:"values,omitempty" json:"values,omitempty"`
	Labels string `yaml:"labels,omitempty" json:"labels,omitempty"`
	Unit   string `yaml:"unit,omitempty" json:"unit,omitempty"`

	Timezone string `yaml:"timezone,omitempty" json:"timezone,omitempty"`
	Seconds  string `yaml:"seconds,omitempty" json:"seconds,omitempty"`
	Hour12   string `yaml:"hour12,omitempty" json:"hour12,omitempty"`
	Date     string `yaml:"date,omitempty" json:"date,omitempty"`
	Events   string `yaml:"events,omitempty" json:"events,omitempty"`
}

// BlockTypes are the visual blocks the UI can draw.
var BlockTypes = []string{"stats", "list", "links", "cells", "progress", "gauge", "hero", "chart", "table", "text", "image", "iframe", "clock", "search", "calendar", "heading"}

// Size is the suggested footprint on a 12-column grid.
type Size struct {
	W int `yaml:"w" json:"w"`
	H int `yaml:"h" json:"h"`
}

// Widget is a widget definition file.
type Widget struct {
	ID           string                       `yaml:"id" json:"id"`
	Name         string                       `yaml:"name" json:"name"`
	Description  string                       `yaml:"description,omitempty" json:"description"`
	Icon         string                       `yaml:"icon,omitempty" json:"icon"`
	Category     string                       `yaml:"category,omitempty" json:"category"`
	Version      string                       `yaml:"version,omitempty" json:"version,omitempty"`
	Author       string                       `yaml:"author,omitempty" json:"author,omitempty"`
	Size         Size                         `yaml:"size,omitempty" json:"size"`
	Header       string                       `yaml:"header,omitempty" json:"header,omitempty"`       // hide = no title bar by default
	Container    bool                         `yaml:"container,omitempty" json:"container,omitempty"` // other widgets can be put inside
	Refresh      string                       `yaml:"refresh,omitempty" json:"refresh,omitempty"`
	Options      []Option                     `yaml:"options,omitempty" json:"options"`
	Data         map[string]Request           `yaml:"data,omitempty" json:"data,omitempty"`
	View         []Block                      `yaml:"view" json:"view"`
	Translations map[string]map[string]string `yaml:"translations,omitempty" json:"translations,omitempty"`

	Builtin bool   `yaml:"-" json:"builtin"`
	Source  string `yaml:"-" json:"-"` // file text
	Path    string `yaml:"-" json:"-"`
}

// Plugin kinds.
const (
	KindEffect = "effect"
	KindSource = "source"
)

// Plugin extends the board itself: kind "effect" adds an animated background,
// kind "source" adds a program whose JSON output widgets can show.
type Plugin struct {
	ID           string                       `yaml:"id" json:"id"`
	Kind         string                       `yaml:"kind" json:"kind"`
	Name         string                       `yaml:"name" json:"name"`
	Description  string                       `yaml:"description,omitempty" json:"description"`
	Version      string                       `yaml:"version,omitempty" json:"version,omitempty"`
	Author       string                       `yaml:"author,omitempty" json:"author,omitempty"`
	Script       string                       `yaml:"script,omitempty" json:"script,omitempty"`   // effect
	Command      []string                     `yaml:"command,omitempty" json:"command,omitempty"` // source
	Timeout      string                       `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Options      []Option                     `yaml:"options,omitempty" json:"options"`
	Translations map[string]map[string]string `yaml:"translations,omitempty" json:"-"`

	Builtin bool   `yaml:"-" json:"builtin"`
	Dir     string `yaml:"-" json:"-"` // disk plugins
	Rev     string `yaml:"-" json:"rev"`
}

var (
	idRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)
	keyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,47}$`)
)

// ValidID reports whether s can name a module (and its file).
func ValidID(s string) bool { return idRe.MatchString(s) }

func decode(src string, into any) error {
	err := yaml.NewDecoder(strings.NewReader(src), yaml.Strict()).Decode(into)
	if errors.Is(err, io.EOF) {
		return errors.New("the file is empty")
	}
	if err != nil {
		return errors.New(strings.TrimSpace(yaml.FormatError(err, false, true)))
	}
	return nil
}

// ParseWidget reads and checks a widget file.
func ParseWidget(src string) (*Widget, error) {
	var w Widget
	if err := decode(src, &w); err != nil {
		return nil, err
	}
	w.Source = src
	return &w, w.Check()
}

// YAML renders the definition as a file.
func (w *Widget) YAML() (string, error) {
	b, err := yaml.MarshalWithOptions(w, yaml.UseLiteralStyleIfMultiline(true), yaml.IndentSequence(true))
	return string(b), err
}

// Check validates the definition and fills defaults.
func (w *Widget) Check() error {
	var errs []error
	bad := func(f string, a ...any) { errs = append(errs, fmt.Errorf(f, a...)) }
	if !ValidID(w.ID) {
		bad("id: use lowercase letters, digits and '-' (got %q)", w.ID)
	}
	if strings.TrimSpace(w.Name) == "" {
		bad("name: required")
	}
	if w.Category == "" {
		w.Category = "custom"
	}
	if w.Size.W < 1 || w.Size.W > 24 {
		w.Size.W = 3
	}
	if w.Size.H < 1 || w.Size.H > 24 {
		w.Size.H = 2
	}
	if _, err := duration(w.Refresh, 0); err != nil {
		bad("refresh: %w", err)
	}
	errs = append(errs, checkOptions("options", w.Options)...)
	if w.Options == nil {
		w.Options = []Option{}
	}
	reserved := []string{"options", "item", "index", "now", "lang"}
	for name, r := range w.Data {
		if !keyRe.MatchString(name) || slices.Contains(reserved, name) {
			bad("data.%s: not a usable name", name)
		}
		if _, err := duration(r.Cache, 0); err != nil {
			bad("data.%s.cache: %w", name, err)
		}
		if _, err := duration(r.Timeout, 0); err != nil {
			bad("data.%s.timeout: %w", name, err)
		}
	}
	if len(w.View) == 0 {
		bad("view: add at least one block")
	}
	for i, b := range w.View {
		if !slices.Contains(BlockTypes, b.Type) {
			bad("view[%d].type: %q is not one of %s", i, b.Type, strings.Join(BlockTypes, ", "))
		}
		if b.Each != "" && b.Row == nil && b.Type != "table" {
			bad("view[%d]: 'each' needs a 'row'", i)
		}
	}
	return errors.Join(errs...)
}

func checkOptions(path string, opts []Option) (errs []error) {
	seen := map[string]bool{}
	for i := range opts {
		o := &opts[i]
		if o.Type == "" {
			o.Type = "text"
		}
		if o.Label == "" {
			o.Label = o.Key
		}
		for j := range o.Choices {
			if o.Choices[j].Label == "" {
				o.Choices[j].Label = o.Choices[j].Value
			}
		}
		if !keyRe.MatchString(o.Key) || seen[o.Key] {
			errs = append(errs, fmt.Errorf("%s[%d].key: missing, repeated or not a usable name (%q)", path, i, o.Key))
		}
		seen[o.Key] = true
		if !slices.Contains(OptionTypes, o.Type) {
			errs = append(errs, fmt.Errorf("%s.%s.type: %q is not one of %s", path, o.Key, o.Type, strings.Join(OptionTypes, ", ")))
		}
		if o.Type == "list" {
			errs = append(errs, checkOptions(path+"."+o.Key, o.Fields)...)
			for _, f := range o.Fields {
				if f.Type == "secret" || f.Type == "list" {
					errs = append(errs, fmt.Errorf("%s.%s: lists cannot contain %s fields", path, o.Key, f.Type))
				}
			}
		}
	}
	return errs
}

func duration(s string, def time.Duration) (time.Duration, error) {
	if s == "" {
		return def, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return def, fmt.Errorf("%q is not a duration like 30s, 5m or 1h", s)
	}
	return d, nil
}

// Duration parses an already validated duration.
func Duration(s string, def time.Duration) time.Duration {
	d, err := duration(s, def)
	if err != nil {
		return def
	}
	return d
}

// RefreshEvery is how often the UI asks for new data; 0 = static.
func (w *Widget) RefreshEvery() time.Duration {
	if w.Refresh == "" {
		if len(w.Data) == 0 {
			return 0
		}
		return time.Minute
	}
	if d := Duration(w.Refresh, 0); d > 0 {
		return max(d, 2*time.Second)
	}
	return 0
}

// allowSelfSigned gives every widget that calls an address from its options a
// switch for self-signed certificates, unless the file handles that itself.
func (w *Widget) allowSelfSigned() {
	const key = "insecure"
	used := false
	for name, r := range w.Data {
		if (r.Source == "" || r.Source == "http") && r.Insecure == nil && strings.Contains(r.URL, "options.") {
			r.Insecure = "{{ options." + key + " }}"
			w.Data[name] = r
			used = true
		}
	}
	if used && !slices.ContainsFunc(w.Options, func(o Option) bool { return o.Key == key }) {
		w.Options = append(w.Options, Option{Key: key, Label: "Accept a self-signed certificate", Type: "bool", Default: false})
	}
}

// IsSecret reports whether an option is declared as secret.
func (w *Widget) IsSecret(key string) bool {
	return slices.ContainsFunc(w.Options, func(o Option) bool { return o.Key == key && o.Type == "secret" })
}

// WithDefaults fills missing options.
func WithDefaults(opts []Option, in map[string]any) map[string]any {
	out := make(map[string]any, len(in)+len(opts))
	for _, o := range opts {
		switch {
		case o.Default != nil:
			out[o.Key] = plain(o.Default)
		case o.Type == "list":
			out[o.Key] = []any{}
		case o.Type == "bool":
			out[o.Key] = false
		case o.Type == "number" || o.Type == "range":
		default:
			out[o.Key] = ""
		}
	}
	for k, v := range in {
		if v != nil {
			out[k] = v
		}
	}
	return out
}

// plain converts YAML integers to float64, so values look the same whether
// they come from a file or from JSON.
func plain(v any) any {
	switch t := v.(type) {
	case uint64:
		return float64(t)
	case int64:
		return float64(t)
	case int:
		return float64(t)
	case []any:
		out := make([]any, len(t))
		for i := range t {
			out[i] = plain(t[i])
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k := range t {
			out[k] = plain(t[k])
		}
		return out
	}
	return v
}
