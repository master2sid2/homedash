package i18n

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var placeholder = regexp.MustCompile(`\{\w+\}`)

func texts(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	m, _ := v.(map[string]any)
	s, _ := m["other"].(string)
	return s
}

func TestCatalogsMatch(t *testing.T) {
	en := Get(Default).Values
	for _, l := range Langs {
		c := Get(l.Code).Values
		for k, v := range en {
			o, ok := c[k]
			if !ok {
				t.Errorf("%s: missing %s", l.Code, k)
				continue
			}
			a, b := placeholder.FindAllString(texts(v), -1), placeholder.FindAllString(texts(o), -1)
			slices.Sort(a)
			slices.Sort(b)
			if !slices.Equal(a, b) {
				t.Errorf("%s: %s has placeholders %v, want %v", l.Code, k, b, a)
			}
		}
		for k := range c {
			if _, ok := en[k]; !ok {
				t.Errorf("%s: extra key %s", l.Code, k)
			}
		}
	}
}

var (
	used     = regexp.MustCompile("\\bt[n]?\\((?:\\w+ \\? )?'([a-z0-9_.]+)'")
	cyrillic = regexp.MustCompile(`\p{Cyrillic}`)
)

func TestSources(t *testing.T) {
	en := Get(Default).Values
	err := filepath.WalkDir("../..", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if slices.Contains([]string{".git", "locales", "data", "bin"}, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !slices.Contains([]string{".go", ".js", ".html", ".css", ".md", ".yaml"}, filepath.Ext(p)) || d.Name() == "langs.go" {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			if cyrillic.MatchString(line) && !strings.Contains(line, "i18n-ok") && filepath.Base(p) != "modules.md" {
				t.Errorf("%s:%d: non-English text", p, i+1)
			}
			if filepath.Ext(p) == ".js" {
				for _, m := range used.FindAllStringSubmatch(line, -1) {
					if _, ok := en[m[1]]; !ok {
						t.Errorf("%s:%d: unknown key %s", p, i+1, m[1])
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
