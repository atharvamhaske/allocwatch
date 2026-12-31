package api

import (
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
)

// static serves the built frontend. The app routes with the URL hash, so an
// unknown path is a 404 and never falls back to index.html.
func static(web fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		f, info, body := openPage(web, name)
		if f == nil {
			notFound(w, r, web)
			return
		}
		defer f.Close()
		// Vite puts a content hash in every name under assets.
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		http.ServeContent(w, r, path.Base(name), info.ModTime(), body)
	})
}

// openPage opens a regular file of the web app. The file is nil when there is
// none to serve under that name.
func openPage(web fs.FS, name string) (fs.File, fs.FileInfo, io.ReadSeeker) {
	if web == nil || !servable(name) {
		return nil, nil, nil
	}
	f, err := web.Open(name)
	if err != nil {
		return nil, nil, nil
	}
	info, err := f.Stat()
	body, seekable := f.(io.ReadSeeker)
	if err != nil || !info.Mode().IsRegular() || !seekable {
		f.Close()
		return nil, nil, nil
	}
	return f, info, body
}

// notFound answers with the 404 page of the web app, or plain text without one.
func notFound(w http.ResponseWriter, r *http.Request, web fs.FS) {
	f, info, body := openPage(web, "404.html")
	if f == nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusNotFound)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, body)
	}
}

// servable refuses anything that is not a clean relative path, and dotfiles.
func servable(name string) bool {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}
