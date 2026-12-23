package render

import (
	"strings"
	"testing"

	"github.com/master2sid2/homedash/internal/module"
	"github.com/master2sid2/homedash/modules"
)

// Every expression of every built-in widget must compile.
func TestBuiltinsCompile(t *testing.T) {
	reg, err := module.NewRegistry(modules.FS, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range reg.Problems() {
		t.Errorf("%s: %s", p.File, p.Error)
	}
	if n := len(reg.Widgets()); n < 20 {
		t.Errorf("only %d widgets loaded", n)
	}
	for _, w := range reg.Widgets() {
		try := func(s string, bare bool) {
			if s == "" || (!bare && !strings.Contains(s, "{{")) {
				return
			}
			parts, err := split(s)
			if err != nil {
				t.Errorf("%s: %q: %v", w.ID, s, err)
				return
			}
			for _, p := range parts {
				code := p.expr
				if code == "" && bare {
					code = p.lit
				}
				if code == "" {
					continue
				}
				if _, err := compile("en", code); err != nil {
					t.Errorf("%s: %v", w.ID, err)
				}
			}
		}
		for _, r := range w.Data {
			requestTemplates(r, try)
		}
		entry := func(e module.Entry) {
			for _, s := range []string{e.Label, e.Value, e.Note, e.Icon, e.Image, e.Href, e.Status, e.Color, e.Group} {
				try(s, false)
			}
			try(e.When, true)
			try(e.Percent, true)
		}
		for _, b := range w.View {
			for _, s := range []string{b.When, b.Each, b.Values, b.Labels, b.Events} {
				try(s, true)
			}
			for _, s := range []string{b.Label, b.Value, b.Note, b.Icon, b.Text, b.Src, b.Href, b.Kind, b.Unit, b.Layout, b.Fold, b.Limit, b.Seconds, b.Hour12, b.Date, b.Timezone, b.Empty} {
				try(s, false)
			}
			for _, c := range b.Columns {
				try(c.Value, false)
			}
			for _, e := range b.Items {
				entry(e)
			}
			if b.Row != nil {
				entry(*b.Row)
			}
		}
	}
}
