package module

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Field is a named value of a widget that can be hidden or moved.
type Field struct {
	ID    string `json:"id"` // the English label
	Label string `json:"label"`

	Hidden bool `json:"hidden,omitempty"` // off until chosen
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

// Part is a block that can be hidden or moved as a whole, or several blocks
// that are variants of one.
type Part struct {
	ID     string  `json:"id"`
	Type   string  `json:"type"`
	Label  string  `json:"label,omitempty"`  // empty = named after the type
	Hidden bool    `json:"hidden,omitempty"` // off until chosen
	Option string  `json:"option,omitempty"` // key of the option that switches it on
	Fields []Field `json:"fields,omitempty"`

	blocks []Block
	at     []int // places of the blocks in the view
}

var switchRe = regexp.MustCompile(`^\s*options\.([A-Za-z0-9_]+)(?: != ""| > 0)?\s*(?:&&|$)`)

// switchOf returns the option without which the block is never shown, or "".
func (w *Widget) switchOf(b Block) string {
	m := switchRe.FindStringSubmatch(b.When)
	if m == nil || strings.Contains(b.When, "||") || !slices.ContainsFunc(w.Options, func(o Option) bool { return o.Key == m[1] }) {
		return ""
	}
	return m[1]
}

// Parts lists the blocks in the order of the definition. Blocks with one name
// are variants, and so are conditional blocks of one type with a value in
// common. A value that stands in several parts is listed in the first.
func (w *Widget) Parts() []Part {
	parts := []Part{}
	count, listed := map[string]int{}, map[string]bool{}
	for i, b := range w.View {
		var ids []string
		var fields []Field
		if hasFields(b) {
			for _, e := range b.Items {
				if id := fieldOf(e); id != "" {
					ids, fields = append(ids, id), append(fields, Field{ID: id, Label: id, Hidden: e.Hidden})
				}
			}
		}
		at := slices.IndexFunc(parts, func(p Part) bool {
			if b.Name != "" || p.Label != "" {
				return p.Label == b.Name
			}
			return b.When != "" && p.blocks[0].When != "" && p.Type == b.Type &&
				slices.ContainsFunc(p.Fields, func(f Field) bool { return slices.Contains(ids, f.ID) })
		})
		if at < 0 {
			id := b.Name
			if id == "" {
				id = b.Type
				if count[id]++; count[id] > 1 {
					id = fmt.Sprintf("%s-%d", id, count[id])
				}
			}
			at = len(parts)
			parts = append(parts, Part{ID: id, Type: b.Type, Label: b.Name, Hidden: b.Hidden, Option: w.switchOf(b)})
		}
		p := &parts[at]
		p.blocks, p.at = append(p.blocks, b), append(p.at, i)
		if p.Option != w.switchOf(b) {
			p.Option = ""
		}
		for _, f := range fields {
			if !listed[f.ID] {
				listed[f.ID] = true
				p.Fields = append(p.Fields, f)
			}
		}
	}
	return parts
}

// LocalParts is Parts with translated names.
func (w *Widget) LocalParts(lang string, shared map[string]string) []Part {
	tr := translator(w.Translations[lang], shared)
	parts := w.Parts()
	for i := range parts {
		tr(&parts[i].Label)
		for j := range parts[i].Fields {
			tr(&parts[i].Fields[j].Label)
		}
	}
	return parts
}

// Arrange returns a copy that shows only the given parts and values, each in
// the given order. An empty list, or one with nothing the widget has, means all
// that are not hidden by the definition. Call it before Localize.
func (w *Widget) Arrange(parts, fields []string) *Widget {
	return w.withParts(parts).withFields(fields)
}

func (w *Widget) withParts(ids []string) *Widget {
	var view []Block
	all := w.Parts()
	for i, id := range ids {
		at := slices.IndexFunc(all, func(p Part) bool { return p.ID == id })
		if at >= 0 && !slices.Contains(ids[:i], id) {
			view = append(view, all[at].blocks...)
		}
	}
	if len(view) == 0 {
		view = slices.DeleteFunc(slices.Clone(w.View), func(b Block) bool { return b.Hidden })
	}
	if len(view) == 0 {
		return w
	}
	c := *w
	c.View = view
	return &c
}

// withFields chooses inside every part on its own: one without any of the
// values shows all that are not hidden. A variant that has none of the values
// chosen in another variant is left out, it must not show others instead.
// Entries without a name come after the chosen ones.
func (w *Widget) withFields(ids []string) *Widget {
	c := *w
	c.View = slices.Clone(w.View)
	chosen := func(e Entry) bool { return fieldOf(e) != "" && slices.Contains(ids, fieldOf(e)) }
	var drop []int
	for _, p := range w.Parts() {
		some := slices.ContainsFunc(p.blocks, func(b Block) bool { return hasFields(b) && slices.ContainsFunc(b.Items, chosen) })
		for _, i := range p.at {
			b := &c.View[i]
			if !some || !hasFields(*b) {
				b.Items = slices.DeleteFunc(slices.Clone(b.Items), func(e Entry) bool { return e.Hidden })
				continue
			}
			var items []Entry
			for _, id := range ids {
				for _, e := range b.Items {
					if fieldOf(e) == id {
						items = append(items, e)
					}
				}
			}
			for _, e := range b.Items {
				if fieldOf(e) == "" {
					items = append(items, e)
				}
			}
			if len(items) == 0 && len(b.Items) > 0 {
				drop = append(drop, i)
			}
			b.Items = items
		}
	}
	slices.Sort(drop)
	for _, i := range slices.Backward(drop) {
		c.View = slices.Delete(c.View, i, i+1)
	}
	return &c
}
