package main

import (
	"testing"

	"github.com/master2sid2/homedash/internal/module"
	"github.com/master2sid2/homedash/modules"
)

func TestDefaultPage(t *testing.T) {
	p := defaultPage()
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	reg, err := module.NewRegistry(modules.FS, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range p.Items {
		w, ok := reg.Widget(it.Widget)
		if !ok {
			t.Fatalf("no widget %q", it.Widget)
		}
		for _, o := range w.Options {
			if o.Required && o.Default == nil && it.Options[o.Key] == nil {
				t.Errorf("%s needs %q", it.Widget, o.Key)
			}
		}
	}
}
