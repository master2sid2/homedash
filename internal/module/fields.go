package module

import (
	"slices"
	"strings"
)

// Field is a named value of a widget that can be hidden or moved.
type Field struct {
	ID    string `json:"id"` // the English label
	Label string `json:"label"`
}

// fieldOf returns the name of an entry; one whose label is computed has none.
func fieldOf(e Entry) string {
	if strings.Contains(e.Label, "{{") {
		return ""
	}
	return e.Label
}

func hasFields(b Block) bool {
	return slices.Contains([]string{"stats", "list", "cells", "progress", "gauge"}, b.Type)
}

// Fields lists the named values, grouped by the part of the widget they are
// drawn in. Parts with a value in common, such as two variants of one row of
// numbers, form one group.
func (w *Widget) Fields() [][]string {
	groups := [][]string{}
	for _, b := range w.View {
		if !hasFields(b) {
			continue
		}
		var ids []string
		for _, e := range b.Items {
			if id := fieldOf(e); id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			continue
		}
		at := slices.IndexFunc(groups, func(g []string) bool {
			return slices.ContainsFunc(g, func(id string) bool { return slices.Contains(ids, id) })
		})
		if at < 0 {
			groups = append(groups, ids)
			continue
		}
		for _, id := range ids {
			if !slices.Contains(groups[at], id) {
				groups[at] = append(groups[at], id)
			}
		}
	}
	return groups
}

// WithFields returns a copy that shows only the given fields, in their order.
// Entries without a name stay, after the chosen ones. No fields, or none that
// the widget has, means all of them. Call it before Localize.
func (w *Widget) WithFields(ids []string) *Widget {
	known := func(g []string) bool {
		return slices.ContainsFunc(g, func(id string) bool { return slices.Contains(ids, id) })
	}
	if !slices.ContainsFunc(w.Fields(), known) {
		return w
	}
	c := *w
	c.View = nil
	for _, b := range w.View {
		if hasFields(b) && len(b.Items) > 0 {
			var items, unnamed []Entry
			for _, id := range ids {
				for _, e := range b.Items {
					if fieldOf(e) == id {
						items = append(items, e)
					}
				}
			}
			for _, e := range b.Items {
				if fieldOf(e) == "" {
					unnamed = append(unnamed, e)
				}
			}
			b.Items = append(items, unnamed...)
			if len(b.Items) == 0 && b.Row == nil {
				continue
			}
		}
		c.View = append(c.View, b)
	}
	return &c
}

// LocalFields is Fields with translated labels.
func (w *Widget) LocalFields(lang string, shared map[string]string) [][]Field {
	tr := translator(w.Translations[lang], shared)
	out := [][]Field{}
	for _, g := range w.Fields() {
		var fields []Field
		for _, id := range g {
			f := Field{ID: id, Label: id}
			tr(&f.Label)
			fields = append(fields, f)
		}
		out = append(out, fields)
	}
	return out
}
