package server

import (
	"bytes"
	"html/template"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"

	"github.com/master2sid2/homedash/docs"
	"github.com/master2sid2/homedash/internal/i18n"
)

type docHeading struct {
	Level    int
	ID, Text string
}

type docPage struct {
	Title    string
	Headings []docHeading
	Body     template.HTML
}

// renderDocs turns the embedded guide into HTML once. Raw HTML in the source
// is dropped, as goldmark does by default.
var renderDocs = sync.OnceValues(func() (docPage, error) {
	src := []byte(docs.Widgets)
	md := goldmark.New(goldmark.WithExtensions(extension.Table), goldmark.WithParserOptions(parser.WithAutoHeadingID()))
	root := md.Parser().Parse(text.NewReader(src))
	var p docPage
	var title ast.Node
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		h, ok := n.(*ast.Heading)
		if !ok {
			continue
		}
		if h.Level == 1 {
			p.Title, title = plainText(h, src), h
			continue
		}
		id, _ := h.AttributeString("id")
		b, _ := id.([]byte)
		p.Headings = append(p.Headings, docHeading{Level: h.Level, ID: string(b), Text: plainText(h, src)})
	}
	if title != nil {
		root.RemoveChild(root, title) // the page draws it itself
	}
	var buf bytes.Buffer
	if err := md.Renderer().Render(&buf, src, root); err != nil {
		return p, err
	}
	p.Body = template.HTML(buf.String()) //nolint:gosec // our own embedded file
	return p, nil
})

func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := n.(*ast.Text); ok && entering {
			b.Write(t.Value(src))
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// moduleDocs shows the guide as a page to browsers and as Markdown to
// everybody else (scripts, assistants) and with ?raw=1.
func (s *Server) moduleDocs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Vary", "Accept, Accept-Language")
	if r.URL.Query().Has("raw") || !strings.Contains(r.Header.Get("Accept"), "text/html") {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, docs.Widgets)
		return
	}
	page, err := renderDocs()
	if err == nil {
		var tpl *template.Template
		if tpl, err = template.ParseFS(s.Static, "docs.html"); err == nil {
			lang := i18n.Match(r.Header.Get("Accept-Language"))
			var buf bytes.Buffer
			if err = tpl.Execute(&buf, map[string]any{"Page": page, "T": func(key string) string { return i18n.T(lang, key) }}); err == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = buf.WriteTo(w)
				return
			}
		}
	}
	s.fail(w, r, err)
}
