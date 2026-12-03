package share

import (
	"bytes"
	"fmt"
	"html"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
)

// contentCSP confines a shared page. The sandbox directive gives it an
// origin of its own, different from this service's and from every other
// page's, so its scripts cannot read anything here or call the API as the
// reader. It may still load libraries, fonts and images over HTTPS.
const contentCSP = "sandbox allow-scripts allow-forms allow-popups allow-downloads allow-modals; " +
	"default-src 'self' https: data: blob: 'unsafe-inline' 'unsafe-eval'; " +
	"form-action 'none'; base-uri 'none'"

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithParserOptions(parser.WithAutoHeadingID()))

const anchorTag = `<script src="/static/anchor.js"></script>`

// entry picks the file a version opens with.
func entry(m map[string]string) string {
	for _, p := range []string{"index.html", "index.md", "README.md"} {
		if _, ok := m[p]; ok {
			return p
		}
	}
	first := ""
	for p := range m {
		ext := path.Ext(p)
		if (ext == ".html" || ext == ".md") && (first == "" || p < first) {
			first = p
		}
	}
	return first
}

// handleContent serves a published file to the frame inside the viewer.
func (s *Server) handleContent(w http.ResponseWriter, r *http.Request) error {
	a, _, err := s.load(r, roleView)
	if err != nil {
		return err
	}
	v, err := s.version(r.Context(), a, r.PathValue("version"))
	if err != nil {
		return err
	}
	m, err := manifestOf(v)
	if err != nil {
		return err
	}
	p := r.PathValue("path")
	if p == "" {
		p = entry(m)
	}
	sum, ok := m[p]
	if !ok {
		return errf(404, "not_found", "Version %d has no file %q.", v.Number, p)
	}
	data, err := s.store.blob(sum)
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Security-Policy", contentCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-cache")
	switch path.Ext(p) {
	case ".md":
		var body bytes.Buffer
		if err := markdown.Convert(data, &body); err != nil {
			return err
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, markdownPage, html.EscapeString(a.Title), body.String(), anchorTag)
	case ".html", ".htm":
		h.Set("Content-Type", "text/html; charset=utf-8")
		// The anchor script draws comment markers and reports clicks and
		// selections to the viewer around the frame.
		if i := bytes.LastIndex(bytes.ToLower(data), []byte("</body>")); i >= 0 {
			w.Write(data[:i])
			fmt.Fprint(w, anchorTag)
			w.Write(data[i:])
		} else {
			w.Write(data)
			fmt.Fprint(w, anchorTag)
		}
	default:
		ct := mime.TypeByExtension(path.Ext(p))
		if ct == "" || strings.HasPrefix(ct, "text/html") {
			ct = "application/octet-stream"
		}
		h.Set("Content-Type", ct)
		w.Write(data)
	}
	return nil
}

const markdownPage = `<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title>
<style>
body{font:16px/1.65 system-ui,-apple-system,"Segoe UI",sans-serif;color:#1d1d1f;background:#fbfaf8;margin:0}
main{max-width:760px;margin:0 auto;padding:16px 24px 120px}
h1,h2,h3{line-height:1.25;margin:1.6em 0 .5em}h1{font-size:2em;margin-top:0}
a{color:#5b5bd6}
code{font:13.5px ui-monospace,SFMono-Regular,Menlo,monospace;background:#f0eee9;padding:.15em .35em;border-radius:5px}
pre{background:#f0eee9;padding:14px 16px;border-radius:12px;overflow:auto}pre code{background:none;padding:0}
blockquote{margin:1em 0;padding:.1em 1em;border-left:3px solid #d9d6cf;color:#55534e}
table{border-collapse:collapse}th,td{border:1px solid #e3e0d9;padding:6px 12px;text-align:left}
img{max-width:100%%}hr{border:0;border-top:1px solid #e3e0d9;margin:2em 0}
@media (prefers-color-scheme:dark){body{background:#17171a;color:#e8e6e3}code,pre{background:#26262b}
th,td,hr{border-color:#34343a}blockquote{border-color:#44444b;color:#a8a6a1}a{color:#9b9bf5}}
</style></head><body><main>%s</main>%s</body></html>`
