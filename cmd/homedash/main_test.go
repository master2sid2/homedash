package main

import (
	"os"
	"path/filepath"
	"strings"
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

// The key must not reach the programs and files that can read the environment.
func TestSecretKeyLeavesTheEnvironment(t *testing.T) {
	t.Setenv(secretKeyEnv, strings.Repeat("k", 40))
	c := config{dataDir: t.TempDir()}
	st, err := openStore(t.Context(), &c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if v, ok := os.LookupEnv(secretKeyEnv); ok {
		t.Errorf("still set to %q", v)
	}
	if _, err := os.Stat(filepath.Join(c.dataDir, "secret.key")); err == nil {
		t.Error("a key file was written as well")
	}
}
