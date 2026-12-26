// Package web serves the built React app with a single-page-app fallback.
package web

import (
	"bytes"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// sessionSlot is where index.html has room for the session.
const sessionSlot = `<script type="application/json" id="session">`

// Session returns the JSON to put in index.html for a request, which must be
// safe inside a script element, and the theme to show it in: light, dark, or
// empty for the device's. It returns false when it answered the request itself.
type Session func(w http.ResponseWriter, r *http.Request) (json []byte, theme string, ok bool)

// Handler serves files from dir. Unknown paths get index.html so client-side
// routes like /admin/users survive a page reload.
func Handler(dir string, session Session) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean("/" + r.URL.Path)
		file := filepath.Join(dir, filepath.FromSlash(clean))
		// Vite puts a content hash in every asset name.
		asset := strings.HasPrefix(clean, "/assets/")
		if !isFile(file) || clean == "/index.html" {
			if asset {
				// A page from before a deploy asked for code that is gone. It
				// can tell from this, but not from being sent a page.
				http.NotFound(w, r)
				return
			}
			serveIndex(w, r, dir, session)
			return
		}
		if asset {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if serveCompressed(w, r, file) {
			return
		}
		files.ServeHTTP(w, r)
	})
}

func isFile(name string) bool {
	info, err := os.Stat(name) //nolint:gosec // cleaning a rooted path drops every ..
	return err == nil && !info.IsDir()
}

// serveCompressed sends the smallest copy the web build left next to file that
// the browser can read, and reports whether there was one.
func serveCompressed(w http.ResponseWriter, r *http.Request, file string) bool {
	w.Header().Set("Vary", "Accept-Encoding")
	for _, c := range []struct{ encoding, ext string }{{"br", ".br"}, {"gzip", ".gz"}} {
		if !accepts(r.Header.Get("Accept-Encoding"), c.encoding) || !isFile(file+c.ext) {
			continue
		}
		w.Header().Set("Content-Encoding", c.encoding)
		// Otherwise it's guessed from the compressed bytes.
		w.Header().Set("Content-Type", mime.TypeByExtension(filepath.Ext(file)))
		http.ServeFile(w, r, file+c.ext) //nolint:gosec // cleaning a rooted path drops every ..
		return true
	}
	return false
}

func accepts(header, encoding string) bool {
	for part := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(name), encoding) {
			continue
		}
		q, found := strings.CutPrefix(strings.TrimSpace(params), "q=")
		weight, err := strconv.ParseFloat(q, 64)
		return !found || (err == nil && weight > 0)
	}
	return false
}

func serveIndex(w http.ResponseWriter, r *http.Request, dir string, session Session) {
	page, err := os.ReadFile(filepath.Join(dir, "index.html")) //nolint:gosec // dir is operator config
	if err != nil {
		http.Error(w, "web app not built", http.StatusNotFound)
		return
	}
	// It has someone's account in it, so nothing may keep a copy.
	w.Header().Set("Cache-Control", "no-store")
	data, theme, ok := session(w, r)
	if !ok {
		return
	}
	if before, after, found := bytes.Cut(page, []byte(sessionSlot)); found {
		page = bytes.Join([][]byte{before, []byte(sessionSlot), data, after}, nil)
	}
	// Set here, since it would flash if the web app did it.
	if theme == "light" || theme == "dark" {
		page = bytes.Replace(page, []byte("<html"), []byte(`<html data-theme="`+theme+`"`), 1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(page)))
	_, _ = w.Write(page)
}
