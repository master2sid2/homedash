package render

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/master2sid2/homedash/internal/board"
	"github.com/master2sid2/homedash/internal/module"
	"github.com/master2sid2/homedash/internal/source"
)

// Entry is an evaluated line of a block.
type Entry struct {
	Label   string   `json:"label,omitempty"`
	Value   string   `json:"value,omitempty"`
	Note    string   `json:"note,omitempty"`
	Icon    string   `json:"icon,omitempty"`
	Image   string   `json:"image,omitempty"`
	Href    string   `json:"href,omitempty"`
	Status  string   `json:"status,omitempty"`
	Color   string   `json:"color,omitempty"`
	Percent *float64 `json:"percent,omitempty"`
	Group   string   `json:"group,omitempty"`
}

// Block is an evaluated view block: plain text and numbers, never HTML.
type Block struct {
	Type     string          `json:"type"`
	Layout   string          `json:"layout,omitempty"`
	Fold     string          `json:"fold,omitempty"`
	Items    []Entry         `json:"items,omitempty"`
	Empty    string          `json:"empty,omitempty"`
	Label    string          `json:"label,omitempty"`
	Value    string          `json:"value,omitempty"`
	Note     string          `json:"note,omitempty"`
	Icon     string          `json:"icon,omitempty"`
	Text     string          `json:"text,omitempty"`
	Format   string          `json:"format,omitempty"`
	Src      string          `json:"src,omitempty"`
	Href     string          `json:"href,omitempty"`
	Fit      string          `json:"fit,omitempty"`
	Size     *float64        `json:"size,omitempty"`
	Align    string          `json:"align,omitempty"`
	VAlign   string          `json:"valign,omitempty"`
	Kind     string          `json:"kind,omitempty"`
	Values   []*float64      `json:"values,omitempty"`
	Labels   []string        `json:"labels,omitempty"`
	Unit     string          `json:"unit,omitempty"`
	Columns  []module.Column `json:"columns,omitempty"`
	Rows     [][]string      `json:"rows,omitempty"`
	Timezone string          `json:"timezone,omitempty"`
	Seconds  bool            `json:"seconds,omitempty"`
	Hour12   bool            `json:"hour12,omitempty"`
	Date     string          `json:"date,omitempty"`
	Events   []Event         `json:"events,omitempty"`
}

// Event is a calendar mark.
type Event struct {
	Date  string `json:"date"` // YYYY-MM-DD
	Title string `json:"title"`
	Color string `json:"color,omitempty"`
}

// Problem says what went wrong and where.
type Problem struct {
	Where   string `json:"where"`
	Message string `json:"message"`
}

// Result is a rendered widget.
type Result struct {
	Blocks   []Block        `json:"blocks"`
	Problems []Problem      `json:"problems"`
	Refresh  int64          `json:"refresh"` // ms, 0 = static
	Header   string         `json:"header,omitempty"`
	Missing  []string       `json:"missing,omitempty"` // required options without a value
	Data     map[string]any `json:"data,omitempty"`
}

// Engine renders widgets.
type Engine struct {
	reg *module.Registry
	src *source.Client

	// SiteIcon, when set, returns the address of a site's own icon. Links
	// without an icon use it.
	SiteIcon func(href string) string
}

// New creates an engine.
func New(reg *module.Registry, src *source.Client) *Engine { return &Engine{reg: reg, src: src} }

const maxRows = 200

// Render evaluates a widget. options must already be revealed. withData adds the
// raw responses (for the widget editor).
func (e *Engine) Render(ctx context.Context, w *module.Widget, options map[string]any, lang string, withData bool) Result {
	w = w.Localize(lang, e.reg.Dict(lang))
	opts := module.WithDefaults(w.Options, options)
	res := Result{Blocks: []Block{}, Problems: []Problem{}, Refresh: w.RefreshEvery().Milliseconds(), Header: w.Header}
	for _, o := range w.Options {
		if v := opts[o.Key]; o.Required && (v == nil || v == "") {
			res.Missing = append(res.Missing, o.Label)
		}
		// Addresses are joined with paths in definitions: "{{ options.url }}/api".
		if s, ok := opts[o.Key].(string); ok && o.Type == "url" {
			opts[o.Key] = strings.TrimRight(strings.TrimSpace(s), "/")
		}
	}
	if len(res.Missing) > 0 && !withData {
		return res
	}
	base := scope{lang, map[string]any{"options": opts, "now": time.Now(), "lang": lang}}
	if !withData {
		w = onlyUsed(w)
	}
	data, failed := e.fetchAll(ctx, w, base, &res)
	sc := base.with(data)
	for i, b := range w.View {
		r := blockRenderer{sc: sc, failed: failed, res: &res, where: fmt.Sprintf("view[%d] %s", i, b.Type)}
		if out, ok := r.block(b); ok {
			if b.Type == "links" && e.SiteIcon != nil {
				for j := range out.Items {
					if it := &out.Items[j]; it.Icon == "" {
						it.Icon = e.SiteIcon(it.Href)
					}
				}
			}
			res.Blocks = append(res.Blocks, out)
		}
	}
	if withData {
		res.Data = data
	}
	return res
}

type fetched struct {
	done  chan struct{}
	value any
	err   error
	req   source.Request
}

// fetchAll runs the data requests; one that mentions another waits for it.
func (e *Engine) fetchAll(ctx context.Context, w *module.Widget, base scope, res *Result) (data map[string]any, failed map[string]bool) {
	data, failed = map[string]any{}, map[string]bool{}
	deps := map[string][]string{}
	for name, r := range w.Data {
		deps[name] = dependencies(r, w.Data)
	}
	if c := cycle(deps); c != "" {
		res.Problems = append(res.Problems, Problem{"data." + c, "the requests depend on each other in a circle"})
		for name := range w.Data {
			failed[name] = true
		}
		return data, failed
	}
	state := map[string]*fetched{}
	for name := range w.Data {
		state[name] = &fetched{done: make(chan struct{})}
	}
	ttl := max(w.RefreshEvery()*9/10, time.Second)
	var wg sync.WaitGroup
	for name, r := range w.Data {
		wg.Go(func() {
			st := state[name]
			defer close(st.done)
			vars := map[string]any{}
			for _, d := range deps[name] {
				<-state[d].done
				if state[d].err != nil {
					st.err = fmt.Errorf("waits for %q, which failed", d)
					return
				}
				vars[d] = state[d].value
			}
			sc := base.with(vars)
			ok, err := sc.truthy(r.When)
			if err != nil || !ok {
				st.err = err
				return
			}
			if st.req, st.err = resolve(sc, r); st.err != nil {
				return
			}
			st.value, st.err = e.src.Fetch(ctx, st.req, module.Duration(r.Cache, ttl))
			if st.err != nil {
				for _, d := range deps[name] { // a cached login may have expired
					e.src.Forget(state[d].req)
				}
			}
		})
	}
	wg.Wait()
	for _, name := range slices.Sorted(maps.Keys(state)) {
		if err := state[name].err; err != nil {
			failed[name] = true
			res.Problems = append(res.Problems, Problem{"data." + name, err.Error()})
			continue
		}
		data[name] = state[name].value
	}
	return data, failed
}

func requestTemplates(r module.Request, visit func(s string, bare bool)) {
	visit(r.When, true)
	for _, s := range []string{r.URL, r.Method, r.Body, r.Plugin} {
		visit(s, false)
	}
	for _, m := range []map[string]string{r.Headers, r.Query, r.Form} {
		for _, v := range m {
			visit(v, false)
		}
	}
	for _, v := range []any{r.JSON, r.Args, r.Insecure} {
		walkStrings(v, func(s string) { visit(s, false) })
	}
}

func walkStrings(v any, visit func(string)) {
	switch t := v.(type) {
	case string:
		visit(t)
	case []any:
		for _, e := range t {
			walkStrings(e, visit)
		}
	case map[string]any:
		for _, e := range t {
			walkStrings(e, visit)
		}
	}
}

// onlyUsed leaves out the requests that nothing in the view needs, such as
// those of blocks and values that are switched off.
func onlyUsed(w *module.Widget) *module.Widget {
	if len(w.Data) == 0 {
		return w
	}
	b, err := json.Marshal(w.View)
	var view any
	if err != nil || json.Unmarshal(b, &view) != nil {
		return w
	}
	names, data := map[string]bool{}, map[string]module.Request{}
	walkStrings(view, func(s string) { identifiers(s, true, names) })
	var need func(name string)
	need = func(name string) {
		r, ok := w.Data[name]
		if _, done := data[name]; !ok || done {
			return
		}
		data[name] = r
		for _, d := range dependencies(r, w.Data) {
			need(d)
		}
	}
	for name := range names {
		need(name)
	}
	c := *w
	c.Data = data
	return &c
}

func dependencies(r module.Request, all map[string]module.Request) []string {
	ids := map[string]bool{}
	requestTemplates(r, func(s string, bare bool) { identifiers(s, bare, ids) })
	var out []string
	for id := range ids {
		if _, ok := all[id]; ok {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// cycle returns a member of a dependency cycle, or "".
func cycle(deps map[string][]string) string {
	state := map[string]int{}
	var visit func(string) string
	visit = func(n string) string {
		switch state[n] {
		case 1:
			return n
		case 2:
			return ""
		}
		state[n] = 1
		for _, d := range deps[n] {
			if c := visit(d); c != "" {
				return c
			}
		}
		state[n] = 2
		return ""
	}
	for _, n := range slices.Sorted(maps.Keys(deps)) {
		if c := visit(n); c != "" {
			return c
		}
	}
	return ""
}

func resolve(sc scope, r module.Request) (source.Request, error) {
	out := source.Request{Source: r.Source, Format: r.Format, Full: r.Full, Timeout: module.Duration(r.Timeout, 0)}
	var firstErr error
	str := func(s string) string {
		v, err := sc.value(s)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		return Text(v)
	}
	strMap := func(m map[string]string) map[string]string {
		o := make(map[string]string, len(m))
		for k, v := range m {
			if s := str(v); s != "" {
				o[k] = s
			}
		}
		return o
	}
	var deep func(v any) any
	deep = func(v any) any {
		switch t := v.(type) {
		case string:
			x, err := sc.value(t)
			if err != nil && firstErr == nil {
				firstErr = err
			}
			return x
		case []any:
			o := make([]any, len(t))
			for i := range t {
				o[i] = deep(t[i])
			}
			return o
		case map[string]any:
			o := make(map[string]any, len(t))
			for k := range t {
				o[k] = deep(t[k])
			}
			return o
		}
		return v
	}
	out.URL, out.Method, out.Body, out.Plugin = str(r.URL), str(r.Method), str(r.Body), str(r.Plugin)
	out.Headers, out.Query, out.Form = strMap(r.Headers), strMap(r.Query), strMap(r.Form)
	out.JSON, out.Insecure = deep(r.JSON), Truthy(deep(r.Insecure))
	if r.Args != nil {
		out.Args = deep(r.Args).(map[string]any)
	}
	return out, firstErr
}

type blockRenderer struct {
	sc     scope
	failed map[string]bool
	res    *Result
	where  string
}

// report notes an evaluation error unless it only follows from a failed
// request, which is already reported.
func (r *blockRenderer) report(field, code string, err error) {
	ids := map[string]bool{}
	identifiers(code, true, ids)
	for id := range ids {
		if r.failed[id] {
			return
		}
	}
	p := Problem{r.where + "." + field, err.Error()}
	if !slices.Contains(r.res.Problems, p) && len(r.res.Problems) < 30 {
		r.res.Problems = append(r.res.Problems, p)
	}
}

func (r *blockRenderer) str(sc scope, field, tpl string) string {
	v, err := sc.value(tpl)
	if err != nil {
		r.report(field, tpl, err)
		return ""
	}
	return Text(v)
}

func (r *blockRenderer) flag(sc scope, field, tpl string) bool {
	v, err := sc.value(tpl)
	if err != nil {
		r.report(field, tpl, err)
	}
	return Truthy(v)
}

func (r *blockRenderer) list(field, code string) []any {
	if code == "" {
		return nil
	}
	v, err := r.sc.expression(code)
	if err != nil {
		r.report(field, code, err)
		return nil
	}
	return toList(v)
}

func toList(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return nil
	}
	switch rv.Kind() {
	case reflect.Slice:
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = rv.Index(i).Interface()
		}
		return out
	case reflect.Map: // objects iterate as {key, value}, sorted
		out := make([]any, 0, rv.Len())
		for _, k := range rv.MapKeys() {
			out = append(out, map[string]any{"key": fmt.Sprint(k.Interface()), "value": rv.MapIndex(k).Interface()})
		}
		slices.SortFunc(out, func(a, b any) int {
			return cmp.Compare(a.(map[string]any)["key"].(string), b.(map[string]any)["key"].(string))
		})
		return out
	}
	return nil
}

func (r *blockRenderer) when(sc scope, code string) bool {
	ok, err := sc.truthy(code)
	if err != nil {
		r.report("when", code, err)
	}
	return ok
}

// each calls fn for the elements of the block's list.
func (r *blockRenderer) each(b module.Block, fn func(sc scope)) {
	limit := maxRows
	if b.Limit != "" {
		if f, ok := toFloat(r.str(r.sc, "limit", b.Limit)); ok && f >= 1 {
			limit = min(int(f), maxRows)
		}
	}
	for i, it := range r.list("each", b.Each) {
		if limit == 0 {
			return
		}
		sc := r.sc.with(map[string]any{"item": it, "index": float64(i)})
		if b.Row != nil && !r.when(sc, b.Row.When) {
			continue
		}
		limit--
		fn(sc)
	}
}

func (r *blockRenderer) block(b module.Block) (Block, bool) {
	if !r.when(r.sc, b.When) {
		return Block{}, false
	}
	s := func(field, tpl string) string { return r.str(r.sc, field, tpl) }
	out := Block{
		Type: b.Type, Layout: s("layout", b.Layout), Fold: s("fold", b.Fold), Label: s("label", b.Label), Value: s("value", b.Value), Note: s("note", b.Note),
		Icon: s("icon", b.Icon), Text: s("text", b.Text), Format: b.Format, Src: s("src", b.Src), Href: safeHref(s("href", b.Href)),
		Fit: s("fit", b.Fit), Align: s("align", b.Align), VAlign: s("valign", b.VAlign), Kind: s("kind", b.Kind), Unit: s("unit", b.Unit), Empty: s("empty", b.Empty), Timezone: s("timezone", b.Timezone),
		Seconds: r.flag(r.sc, "seconds", b.Seconds), Hour12: r.flag(r.sc, "hour12", b.Hour12), Date: s("date", b.Date),
	}
	if b.Size != "" {
		if f, ok := toFloat(s("size", b.Size)); ok && f > 0 {
			out.Size = &f
		}
	}
	if out.Src != "" && !webSrc(out.Src) {
		out.Src = ""
	}
	for _, it := range b.Items {
		if r.when(r.sc, it.When) {
			out.Items = append(out.Items, r.entry(r.sc, it))
		}
	}
	if b.Type == "table" {
		for _, c := range b.Columns {
			out.Columns = append(out.Columns, module.Column{Label: c.Label, Align: c.Align})
		}
		r.each(b, func(sc scope) {
			row := make([]string, len(b.Columns))
			for i, c := range b.Columns {
				row[i] = r.str(sc, "columns", c.Value)
			}
			out.Rows = append(out.Rows, row)
		})
	} else if b.Row != nil {
		r.each(b, func(sc scope) { out.Items = append(out.Items, r.entry(sc, *b.Row)) })
	}
	for _, v := range r.list("values", b.Values) {
		if f, ok := toFloat(v); ok {
			out.Values = append(out.Values, &f)
		} else {
			out.Values = append(out.Values, nil)
		}
	}
	for _, v := range r.list("labels", b.Labels) {
		out.Labels = append(out.Labels, Text(v))
	}
	for _, v := range r.list("events", b.Events) {
		if m, ok := v.(map[string]any); ok {
			if t, ok := parseTime(m["date"]); ok {
				out.Events = append(out.Events, Event{Date: t.Format(time.DateOnly), Title: Text(m["title"]), Color: safeColor(Text(m["color"]))})
			}
		}
	}
	return out, true
}

func (r *blockRenderer) entry(sc scope, e module.Entry) Entry {
	s := func(field, tpl string) string { return r.str(sc, field, tpl) }
	out := Entry{
		Label: s("label", e.Label), Value: s("value", e.Value), Note: s("note", e.Note), Icon: s("icon", e.Icon),
		Href: safeHref(s("href", e.Href)), Status: s("status", e.Status), Color: safeColor(s("color", e.Color)), Group: s("group", e.Group),
	}
	if img := s("image", e.Image); webSrc(img) {
		out.Image = img
	}
	if e.Percent != "" {
		v, err := sc.expression(e.Percent)
		if err != nil {
			r.report("percent", e.Percent, err)
		} else if f, ok := toFloat(v); ok {
			out.Percent = new(min(max(f, 0), 100))
		}
	}
	return out
}

func safeHref(s string) string {
	if board.SafeURL(s) {
		return s
	}
	return ""
}

func webSrc(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || (strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//"))
}

// safeColor allows hex colours and the named states of the UI.
func safeColor(s string) string {
	if board.ValidColor(s) || slices.Contains([]string{"good", "warn", "bad", "muted", "accent"}, s) {
		return s
	}
	return ""
}

// Source returns the client that runs the data requests.
func (e *Engine) Source() *source.Client { return e.src }
