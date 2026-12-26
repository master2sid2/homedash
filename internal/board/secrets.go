package board

import (
	"encoding/json"
	"strings"
)

// Secret option values are kept as {"$secret": "value"}; the store encrypts the value. The marker travels
// with the value, so masking works even when the widget definition that
// declared the option as secret is gone. Clients only ever see
// {"$secret": true}, which on the way back means "keep the stored value".

const secretKey = "$secret"

// WrapSecret marks a value as secret.
func WrapSecret(v string) map[string]any { return map[string]any{secretKey: v} }

// secretOf returns the wrapped value; masked is true for the client-side
// placeholder.
func secretOf(v any) (value string, masked, ok bool) {
	m, isMap := v.(map[string]any)
	if !isMap || len(m) != 1 {
		return "", false, false
	}
	switch s := m[secretKey].(type) {
	case string:
		return s, false, true
	case bool:
		return "", true, true
	}
	return "", false, false
}

// IsMasked reports whether v is the placeholder of a secret.
func IsMasked(v any) bool {
	_, masked, ok := secretOf(v)
	return ok && masked
}

// walk rebuilds a JSON value, replacing every secret with fn's result.
func walk(v any, fn func(value string, masked bool) any) any {
	if s, masked, ok := secretOf(v); ok {
		return fn(s, masked)
	}
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = walk(e, fn)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = walk(e, fn)
		}
		return out
	}
	return v
}

// MapSecrets replaces every secret inside a JSON text with fn's result.
func MapSecrets(raw string, fn func(value string) (any, error)) (string, error) {
	if !strings.Contains(raw, `"`+secretKey+`"`) {
		return raw, nil
	}
	var v any
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return "", err
	}
	var failed error
	v = walk(v, func(s string, masked bool) any {
		if masked {
			return map[string]any{secretKey: true}
		}
		out, err := fn(s)
		if err != nil {
			failed = err
		}
		return out
	})
	if failed != nil {
		return "", failed
	}
	b, err := json.Marshal(v)
	return string(b), err
}

// ReplaceSecrets returns the options with every secret replaced by fn's result.
func ReplaceSecrets(o map[string]any, fn func(value string) any) map[string]any {
	return walk(orEmpty(o), func(s string, masked bool) any {
		if masked {
			return map[string]any{secretKey: true}
		}
		return fn(s)
	}).(map[string]any)
}

// MaskOptions hides secret values for API responses.
func MaskOptions(o map[string]any) map[string]any {
	return walk(orEmpty(o), func(string, bool) any { return map[string]any{secretKey: true} }).(map[string]any)
}

// RevealOptions replaces secrets with their plain values for rendering.
func RevealOptions(o map[string]any) map[string]any {
	return walk(orEmpty(o), func(s string, _ bool) any { return s }).(map[string]any)
}

// MergeSecrets resolves options sent by a client against the stored ones:
// placeholders take the stored value, plain strings in secretKeys get wrapped.
func MergeSecrets(in, stored map[string]any, isSecret func(key string) bool) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		if _, masked, ok := secretOf(v); ok && masked {
			if old, exists := stored[k]; exists {
				if _, m, isSec := secretOf(old); isSec && !m {
					out[k] = old
				}
			}
			continue
		}
		if s, isStr := v.(string); isStr && isSecret(k) {
			if s != "" {
				out[k] = WrapSecret(s)
			}
			continue
		}
		out[k] = v
	}
	return out
}

func orEmpty(o map[string]any) map[string]any {
	if o == nil {
		return map[string]any{}
	}
	return o
}

// Masked returns a copy of the page that is safe to send to clients.
func (pg Page) Masked() Page {
	items := make([]Item, len(pg.Items))
	for i, it := range pg.Items {
		it.Options = MaskOptions(it.Options)
		items[i] = it
	}
	pg.Items = items
	return pg
}
