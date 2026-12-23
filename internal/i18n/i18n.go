// Package i18n holds the translation catalogs shared by the UI and the server.
package i18n

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed locales
var files embed.FS

// Lang is a supported language.
type Lang struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Catalog is the merged catalog of one language.
type Catalog struct {
	Values map[string]any
	JSON   []byte
	ETag   string
}

var catalogs = map[string]*Catalog{}

func init() {
	for _, l := range Langs {
		c, err := loadCatalog(l.Code)
		if err != nil {
			panic(err)
		}
		catalogs[l.Code] = c
	}
}

func loadCatalog(lang string) (*Catalog, error) {
	c := &Catalog{Values: map[string]any{}}
	names, err := fs.Glob(files, "locales/"+lang+"/*.json")
	if err != nil || len(names) == 0 {
		return nil, fmt.Errorf("i18n: no catalog for %q", lang)
	}
	for _, n := range names {
		b, err := files.ReadFile(n)
		if err != nil {
			return nil, err
		}
		part := map[string]any{}
		if err := json.Unmarshal(b, &part); err != nil {
			return nil, fmt.Errorf("i18n: %s: %w", n, err)
		}
		for k, v := range part {
			if _, dup := c.Values[k]; dup {
				return nil, fmt.Errorf("i18n: %s: duplicate key %q", n, k)
			}
			c.Values[k] = v
		}
	}
	if c.JSON, err = json.Marshal(c.Values); err != nil {
		return nil, err
	}
	h := sha256.Sum256(c.JSON)
	c.ETag = `"` + hex.EncodeToString(h[:8]) + `"`
	return c, nil
}

// Get returns a catalog, or nil.
func Get(lang string) *Catalog { return catalogs[lang] }

// Codes lists the supported language codes.
func Codes() []string {
	out := make([]string, len(Langs))
	for i, l := range Langs {
		out[i] = l.Code
	}
	return out
}

// Match picks the best supported language for an Accept-Language header.
func Match(header string) string {
	for part := range strings.SplitSeq(header, ",") {
		code, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		code, _, _ = strings.Cut(strings.ToLower(code), "-")
		if catalogs[code] != nil {
			return code
		}
	}
	return Default
}

// T translates a key; args are name, value pairs for {name} placeholders.
func T(lang, key string, args ...string) string {
	s, ok := "", false
	for _, l := range []string{lang, Default} {
		if c := catalogs[l]; c != nil {
			if s, ok = c.Values[key].(string); ok {
				break
			}
		}
	}
	if !ok {
		return key
	}
	for i := 0; i+1 < len(args); i += 2 {
		s = strings.ReplaceAll(s, "{"+args[i]+"}", args[i+1])
	}
	return s
}
