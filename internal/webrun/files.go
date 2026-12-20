package webrun

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"strings"
)

// fileHandler serves the files under one directory, read-only: GET and HEAD, no directory listing, nothing outside the directory (a symlink that leads out is
// refused, a path with ".." never reaches the disk).
type fileHandler struct {
	root *os.Root // opens only inside the directory: a path that leaves it, by ".." or by a symlink, is an error
}

func newFileHandler(dir string) (*fileHandler, error) {
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("webrun: web dir %q is not a directory", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("webrun: web dir %q: %w", dir, err)
	}
	return &fileHandler{root: root}, nil
}

func (h *fileHandler) close() error { return h.root.Close() }

func (h *fileHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := r.URL.Path
	if p == "" || p[0] != '/' || strings.ContainsRune(p, 0) || strings.Contains(p, "\\") {
		http.NotFound(w, r)
		return
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			http.NotFound(w, r)
			return
		}
	}
	clean := path.Clean(p)
	if clean == "/" {
		clean = "/index.html"
	}
	f, err := h.root.Open(strings.TrimPrefix(clean, "/"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}
