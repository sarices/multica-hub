package httpapi

import (
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
)

type staticHandler struct {
	files fs.FS
}

func newStaticHandler(dir string) (http.Handler, error) {
	if dir == "" {
		return nil, nil
	}

	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("static directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("static path %q is not a directory", dir)
	}

	files := os.DirFS(dir)
	indexInfo, err := fs.Stat(files, "index.html")
	if err != nil {
		return nil, fmt.Errorf("static directory %q must contain index.html: %w", dir, err)
	}
	if indexInfo.IsDir() {
		return nil, fmt.Errorf("static path %q/index.html is a directory", dir)
	}

	return &staticHandler{files: files}, nil
}

func (h *staticHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	}

	if isStaticAsset(name) {
		if h.serveFile(w, r, name) {
			return
		}
		http.NotFound(w, r)
		return
	}

	if h.serveFile(w, r, name) {
		return
	}
	if h.serveFile(w, r, "index.html") {
		return
	}
	http.NotFound(w, r)
}

func (h *staticHandler) serveFile(w http.ResponseWriter, r *http.Request, name string) bool {
	if !fs.ValidPath(name) || strings.HasPrefix(name, ".") {
		return false
	}

	info, err := fs.Stat(h.files, name)
	if err != nil || info.IsDir() {
		return false
	}

	file, err := h.files.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()

	readSeeker, ok := file.(io.ReadSeeker)
	if !ok {
		return false
	}

	switch {
	case strings.HasPrefix(name, "assets/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case name == "index.html":
		w.Header().Set("Cache-Control", "no-cache")
	default:
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, info.ModTime(), readSeeker)
	return true
}

func isStaticAsset(name string) bool {
	if strings.HasPrefix(name, "assets/") {
		return true
	}
	return path.Dir(name) == "." && path.Ext(name) != ""
}
