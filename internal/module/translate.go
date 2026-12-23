package module

import "slices"

// Localize returns a copy whose human-readable texts are translated with the
// module's own dictionary and the shared one. Texts are looked up by their
// English original, templates included.
func (w *Widget) Localize(lang string, shared map[string]string) *Widget {
	own := w.Translations[lang]
	if len(own) == 0 && len(shared) == 0 {
		return w
	}
	tr := translator(own, shared)
	c := *w
	tr(&c.Name)
	tr(&c.Description)
	c.Options = localizeOptions(w.Options, tr)
	c.View = slices.Clone(w.View)
	for i := range c.View {
		b := &c.View[i]
		for _, s := range []*string{&b.Label, &b.Value, &b.Note, &b.Text, &b.Empty, &b.Unit} {
			tr(s)
		}
		b.Items = slices.Clone(b.Items)
		for j := range b.Items {
			localizeEntry(&b.Items[j], tr)
		}
		if b.Row != nil {
			r := *b.Row
			localizeEntry(&r, tr)
			b.Row = &r
		}
		b.Columns = slices.Clone(b.Columns)
		for j := range b.Columns {
			tr(&b.Columns[j].Label)
			tr(&b.Columns[j].Value)
		}
	}
	return &c
}

// Localize translates a plugin.
func (p *Plugin) Localize(lang string, shared map[string]string) *Plugin {
	tr := translator(p.Translations[lang], shared)
	c := *p
	tr(&c.Name)
	tr(&c.Description)
	c.Options = localizeOptions(p.Options, tr)
	return &c
}

func translator(own, shared map[string]string) func(*string) {
	return func(s *string) {
		if *s == "" {
			return
		}
		if v, ok := own[*s]; ok {
			*s = v
		} else if v, ok := shared[*s]; ok {
			*s = v
		}
	}
}

func localizeEntry(e *Entry, tr func(*string)) {
	tr(&e.Label)
	tr(&e.Value)
	tr(&e.Note)
}

func localizeOptions(in []Option, tr func(*string)) []Option {
	out := slices.Clone(in)
	for i := range out {
		o := &out[i]
		tr(&o.Label)
		tr(&o.Help)
		tr(&o.Placeholder)
		o.Choices = slices.Clone(o.Choices)
		for j := range o.Choices {
			tr(&o.Choices[j].Label)
		}
		o.Fields = localizeOptions(o.Fields, tr)
	}
	if out == nil {
		out = []Option{}
	}
	return out
}
