package webrun

import (
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// fileHandler serves the files under one directory, read-only: GET and HEAD, no directory listing, nothing outside the directory (a symlink that leads out is
// refused, a path with ".." never reaches the disk).
type fileHandler struct {
	root string // absolute, symlinks resolved
}

func newFileHandler(dir string) (*fileHandler, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("webrun: web dir: %w", err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("webrun: web dir %q: %w", dir, err)
	}
	st, err := os.Stat(real)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("webrun: web dir %q is not a directory", dir)
	}
	return &fileHandler{root: real}, nil
}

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
	full := filepath.Join(h.root, filepath.FromSlash(clean))
	real, err := filepath.EvalSymlinks(full)
	if err != nil || !within(h.root, real) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(real)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, st.Name(), st.ModTime(), readSeeker{f})
}

type readSeeker struct{ *os.File }

var _ io.ReadSeeker = readSeeker{}
var _ fs.File = (*os.File)(nil)

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
