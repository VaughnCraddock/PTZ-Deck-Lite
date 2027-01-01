// Package frontend embeds the browser editor and its components.
package frontend

import (
	"bytes"
	"embed"
	"html/template"
	"io/fs"
	"net/http"
	"time"
)

//go:embed src components
var files embed.FS

// Editor renders the shared editor once. The desktop window supplies its own
// navigation and dashboard templates while retaining the same settings form.
func Editor(overrides string) http.HandlerFunc {
	page := template.Must(template.ParseFS(files, "src/index.html", "components/lutron.html"))
	if overrides != "" {
		template.Must(page.Parse(overrides))
	}
	var body bytes.Buffer
	if err := page.Execute(&body, struct{ Web bool }{Web: overrides == ""}); err != nil {
		panic(err)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(body.Bytes()))
	}
}

func Register(mux *http.ServeMux) {
	src, err := fs.Sub(files, "src")
	if err != nil {
		panic(err)
	}
	components, err := fs.Sub(files, "components")
	if err != nil {
		panic(err)
	}
	mux.Handle("/components/", http.StripPrefix("/components", http.FileServerFS(components)))
	mux.HandleFunc("GET /{$}", Editor(""))
	mux.Handle("/", http.FileServerFS(src))
}
