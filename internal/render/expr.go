// Package render turns a widget definition plus its options into plain data
// blocks the UI draws. Everything is evaluated on the server, so secrets never
// reach the browser.
package render

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
	"github.com/expr-lang/expr/vm"

	"github.com/master2sid2/homedash/internal/i18n"
)

type part struct {
	lit  string
	expr string
}

// split cuts "text {{ expr }} text" into parts.
func split(s string) ([]part, error) {
	var out []part
	for {
		before, rest, found := strings.Cut(s, "{{")
		if before != "" {
			out = append(out, part{lit: before})
		}
		if !found {
			return out, nil
		}
		// "}}" may also close two nested maps; prefer the last brace pair.
		end := strings.Index(rest, "}}")
		if end < 0 {
			return nil, errors.New("'{{' without '}}'")
		}
		for end+2 < len(rest) && rest[end+2] == '}' {
			end++
		}
		code := strings.TrimSpace(rest[:end])
		if code == "" {
			return nil, errors.New("empty '{{ }}'")
		}
		out = append(out, part{expr: code})
		s = rest[end+2:]
	}
}

type programKey struct{ lang, code string }

var (
	programs     sync.Map // programKey -> *vm.Program
	programCount int
	programMu    sync.Mutex
)

func compile(lang, code string) (*vm.Program, error) {
	k := programKey{lang, code}
	if p, ok := programs.Load(k); ok {
		return p.(*vm.Program), nil
	}
	p, err := expr.Compile(code, append(functions(lang), expr.AllowUndefinedVariables())...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", code, err)
	}
	programMu.Lock()
	if programCount++; programCount > 5000 { // live previews compile many drafts
		programs.Clear()
		programCount = 1
	}
	programMu.Unlock()
	programs.Store(k, p)
	return p, nil
}

type scope struct {
	lang string
	vars map[string]any
}

func (s scope) with(kv map[string]any) scope {
	vars := make(map[string]any, len(s.vars)+len(kv))
	for k, v := range s.vars {
		vars[k] = v
	}
	for k, v := range kv {
		vars[k] = v
	}
	return scope{s.lang, vars}
}

func (s scope) eval(code string) (any, error) {
	p, err := compile(s.lang, code)
	if err != nil {
		return nil, err
	}
	v, err := expr.Run(p, s.vars)
	if err != nil {
		msg, _, _ := strings.Cut(err.Error(), "\n")
		return nil, fmt.Errorf("%s: %s", code, msg)
	}
	return v, nil
}

// value evaluates a field that may be a template. A field that is one single
// expression keeps its type.
func (s scope) value(tpl string) (any, error) {
	if !strings.Contains(tpl, "{{") {
		return tpl, nil
	}
	parts, err := split(tpl)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", tpl, err)
	}
	if len(parts) == 1 && parts[0].expr != "" {
		return s.eval(parts[0].expr)
	}
	var b strings.Builder
	for _, p := range parts {
		if p.expr == "" {
			b.WriteString(p.lit)
			continue
		}
		v, err := s.eval(p.expr)
		if err != nil {
			return nil, err
		}
		b.WriteString(Text(v))
	}
	return b.String(), nil
}

// expression evaluates a field that is code with or without braces.
func (s scope) expression(code string) (any, error) {
	if strings.Contains(code, "{{") {
		return s.value(code)
	}
	return s.eval(code)
}

func (s scope) truthy(code string) (bool, error) {
	if code == "" {
		return true, nil
	}
	v, err := s.expression(code)
	return Truthy(v), err
}

// Truthy is the loose test used by "when".
func Truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != "" && t != "false"
	}
	if f, ok := toFloat(v); ok {
		return f != 0
	}
	rv := reflect.ValueOf(v)
	if k := rv.Kind(); k == reflect.Slice || k == reflect.Map {
		return rv.Len() > 0
	}
	return true
}

// Text formats a value for display; nil is an empty string.
func Text(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case time.Time:
		return t.Format(time.RFC3339)
	}
	return fmt.Sprint(v)
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, !math.IsNaN(t) && !math.IsInf(t, 0)
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case uint64:
		return float64(t), true
	case bool:
		if t {
			return 1, true
		}
		return 0, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	}
	return 0, false
}

// identifiers lists the top-level names an expression or template uses.
func identifiers(s string, bare bool, into map[string]bool) {
	var codes []string
	if strings.Contains(s, "{{") {
		parts, err := split(s)
		if err != nil {
			return
		}
		for _, p := range parts {
			if p.expr != "" {
				codes = append(codes, p.expr)
			}
		}
	} else if bare && s != "" {
		codes = []string{s}
	}
	for _, c := range codes {
		tree, err := parser.Parse(c)
		if err != nil {
			continue
		}
		ast.Walk(&tree.Node, visitor(into))
	}
}

type visitor map[string]bool

func (v visitor) Visit(n *ast.Node) {
	if id, ok := (*n).(*ast.IdentifierNode); ok {
		v[id.Value] = true
	}
}

// functions are the helpers available besides the expr built-ins.
func functions(lang string) []expr.Option {
	num := func(name string, f func(x float64, args []any) any) expr.Option {
		return expr.Function(name, func(a ...any) (any, error) {
			if len(a) == 0 || a[0] == nil {
				return nil, nil
			}
			x, ok := toFloat(a[0])
			if !ok {
				return nil, fmt.Errorf("%s: %v is not a number", name, a[0])
			}
			return f(x, a[1:]), nil
		})
	}
	prec := func(a []any, def int) int {
		if len(a) > 0 {
			if f, ok := toFloat(a[0]); ok {
				return min(max(int(f), 0), 10)
			}
		}
		return def
	}
	when := func(name string, f func(t time.Time, args []any) any) expr.Option {
		return expr.Function(name, func(a ...any) (any, error) {
			if len(a) == 0 || a[0] == nil || a[0] == "" {
				return nil, nil
			}
			t, ok := parseTime(a[0])
			if !ok {
				return nil, fmt.Errorf("%s: %v is not a time", name, a[0])
			}
			return f(t, a[1:]), nil
		})
	}
	return []expr.Option{
		num("number", func(x float64, a []any) any { return formatNumber(lang, x, prec(a, -1)) }),
		num("percent", func(x float64, a []any) any { return formatNumber(lang, x, prec(a, 0)) + "%" }),
		num("bytes", func(x float64, a []any) any { return formatUnits(lang, x, 1024, "B", prec(a, 1)) }),
		num("bits", func(x float64, a []any) any { return formatUnits(lang, x, 1000, "bit", prec(a, 1)) }),
		num("compact", func(x float64, a []any) any { return strings.TrimSpace(formatUnits(lang, x, 1000, "", prec(a, 1))) }),
		num("elapsed", func(x float64, _ []any) any { return formatElapsed(lang, time.Duration(x*float64(time.Second))) }),
		when("ago", func(t time.Time, _ []any) any { return formatElapsed(lang, time.Since(t)) }),
		when("datetime", func(t time.Time, a []any) any {
			layout := "DD.MM.YYYY HH:mm"
			if len(a) > 0 {
				layout = Text(a[0])
			}
			return formatDate(lang, t, layout)
		}),
		when("unix", func(t time.Time, _ []any) any { return float64(t.Unix()) }),
		expr.Function("share", func(a ...any) (any, error) { // share(part, total) -> 0..100
			if len(a) != 2 {
				return nil, errors.New("share(part, total) takes two values")
			}
			x, ok1 := toFloat(a[0])
			y, ok2 := toFloat(a[1])
			if !ok1 || !ok2 || y == 0 {
				return nil, nil
			}
			return x / y * 100, nil
		}),
		expr.Function("urlencode", func(a ...any) (any, error) {
			if len(a) != 1 {
				return nil, errors.New("urlencode takes one value")
			}
			return url.QueryEscape(Text(a[0])), nil
		}),
		expr.Function("basic", func(a ...any) (any, error) { // basic(user, password) -> header value
			if len(a) != 2 {
				return nil, errors.New("basic(user, password) takes two values")
			}
			return "Basic " + base64.StdEncoding.EncodeToString([]byte(Text(a[0])+":"+Text(a[1]))), nil
		}),
		expr.Function("parseLinks", func(a ...any) (any, error) { // links written as text, one per line
			if len(a) != 1 {
				return nil, errors.New("parseLinks takes one value")
			}
			return parseLinks(Text(a[0])), nil
		}),
		expr.Function("host", func(a ...any) (any, error) {
			if len(a) != 1 {
				return nil, errors.New("host takes one value")
			}
			u, err := url.Parse(Text(a[0]))
			if err != nil {
				return "", nil //nolint:nilerr // not a URL has no host
			}
			return u.Host, nil
		}),
	}
}

func parseTime(v any) (time.Time, bool) {
	if t, ok := v.(time.Time); ok {
		return t, true
	}
	if f, ok := toFloat(v); ok {
		if f > 1e11 { // milliseconds
			f /= 1000
		}
		return time.Unix(int64(f), 0), true
	}
	s, _ := v.(string)
	for _, l := range []string{time.RFC3339Nano, time.RFC1123Z, time.RFC1123, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func formatNumber(lang string, x float64, prec int) string {
	if prec < 0 {
		prec = 0
		if a := math.Abs(x); a != math.Trunc(a) {
			prec = 2
			if a >= 100 {
				prec = 1
			}
		}
	}
	s := strconv.FormatFloat(x, 'f', prec, 64)
	neg := strings.HasPrefix(s, "-") && strings.Trim(s, "-0.") != "" // no "-0"
	whole, frac, _ := strings.Cut(strings.TrimPrefix(s, "-"), ".")
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 && len(whole) > 4 {
			b.WriteString(i18n.T(lang, "format.thousands"))
		}
		b.WriteRune(c)
	}
	if frac != "" {
		b.WriteString(i18n.T(lang, "format.decimal") + frac)
	}
	return b.String()
}

func formatUnits(lang string, x, base float64, unit string, prec int) string {
	i := 0
	for math.Abs(x) >= base && i < 5 {
		x /= base
		i++
	}
	if i == 0 || math.Abs(x) >= 100 {
		prec = 0
	}
	prefix := ""
	if i > 0 {
		prefix = string("kMGTP"[i-1])
		if base == 1024 {
			prefix = strings.ToUpper(prefix)
		}
	}
	return formatNumber(lang, x, prec) + "\u00a0" + prefix + unit
}

func formatElapsed(lang string, d time.Duration) string {
	d = d.Abs()
	u := func(n int, key string) string { return strconv.Itoa(n) + i18n.T(lang, "format."+key) }
	days, h, m := int(d.Hours())/24, int(d.Hours())%24, int(d.Minutes())%60
	switch {
	case days >= 10:
		return u(days, "day")
	case days > 0:
		return u(days, "day") + " " + u(h, "hour")
	case h > 0:
		return u(h, "hour") + " " + u(m, "minute")
	case m > 0:
		return u(m, "minute")
	}
	return u(int(d.Seconds()), "second")
}

func formatDate(lang string, t time.Time, layout string) string {
	months := strings.Split(i18n.T(lang, "format.months"), ",")
	days := strings.Split(i18n.T(lang, "format.weekdays"), ",")
	t = t.Local()
	return strings.NewReplacer(
		"YYYY", t.Format("2006"), "YY", t.Format("06"), "MMM", months[t.Month()-1], "MM", t.Format("01"),
		"ddd", days[t.Weekday()], "DD", t.Format("02"), "D", t.Format("2"),
		"HH", t.Format("15"), "hh", t.Format("03"), "mm", t.Format("04"), "ss", t.Format("05"), "A", t.Format("PM"),
	).Replace(layout)
}
