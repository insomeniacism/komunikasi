package httpadapter

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// Local (/@user) or remote (/@user@domain) profiles.
	profilePathRe = regexp.MustCompile(`^/@[A-Za-z0-9_.\-]{1,64}(@[A-Za-z0-9.\-]{1,253}(:[0-9]{1,5})?)?/?$`)
	notePathRe    = regexp.MustCompile(`^/@[A-Za-z0-9_]{2,32}/([A-Za-z0-9]{1,64})/?$`)
)

// staticSite serves the pre-built Astro bundle plus the client-side routes
// /@{username}, /@{username}/{postId} and /notes/{id}.
type staticSite struct {
	root     string
	notFound []byte
}

func newStaticSite(root string) *staticSite {
	info, err := os.Stat(root)
	if root == "" || err != nil || !info.IsDir() {
		return nil
	}
	notFound, _ := os.ReadFile(filepath.Join(root, "404.html"))
	return &staticSite{root: root, notFound: notFound}
}

func (s *staticSite) serveFile(w http.ResponseWriter, r *http.Request, rel string) {
	full := filepath.Join(s.root, filepath.FromSlash(rel))
	if strings.HasSuffix(rel, ".html") {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFile(w, r, full)
}

func (s *staticSite) NotFound(w http.ResponseWriter, r *http.Request) {
	if len(s.notFound) == 0 || strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "resource not found"})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write(s.notFound)
}

func (s *staticSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path

	switch {
	case profilePathRe.MatchString(p):
		s.serveFile(w, r, "profile/index.html")
		return
	case notePathRe.MatchString(p), strings.HasPrefix(p, "/notes/"):
		s.serveFile(w, r, "note/index.html")
		return
	}

	clean := path.Clean("/" + p)
	full := filepath.Join(s.root, filepath.FromSlash(clean))
	info, err := os.Stat(full)
	if err == nil && info.IsDir() {
		// Only directories with an index page are served; no listings.
		index := path.Join(clean, "index.html")
		if _, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(index))); err != nil {
			s.NotFound(w, r)
			return
		}
		if !strings.HasSuffix(p, "/") && clean != "/" {
			http.Redirect(w, r, clean+"/", http.StatusMovedPermanently)
			return
		}
		s.serveFile(w, r, index)
		return
	}
	if err != nil {
		s.NotFound(w, r)
		return
	}

	if strings.HasPrefix(clean, "/_astro/") {
		// Astro emits content-hashed file names.
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	s.serveFile(w, r, clean)
}
