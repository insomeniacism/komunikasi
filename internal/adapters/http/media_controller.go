package httpadapter

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/media"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/social"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
)

var mediaFileRe = regexp.MustCompile(`^[a-f0-9]{24}\.(jpg|png|gif|webp)$`)

// MediaController handles uploads and serves stored files.
type MediaController struct {
	media    *media.UseCases
	social   *social.Service
	auth     *AuthController
	dir      string
	maxBytes int64
}

func NewMediaController(m *media.UseCases, s *social.Service, auth *AuthController, dir string, maxBytes int64) *MediaController {
	return &MediaController{media: m, social: s, auth: auth, dir: dir, maxBytes: maxBytes}
}

// readUpload returns the bytes of the multipart "file" field.
func (c *MediaController) readUpload(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, c.maxBytes+64<<10)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return nil, fmt.Errorf("%w: file must be at most %d MB", domerrors.ErrValidation, c.maxBytes>>20)
		}
		return nil, fmt.Errorf("%w: expected multipart form with a file", domerrors.ErrValidation)
	}
	defer r.MultipartForm.RemoveAll()
	f, _, err := r.FormFile("file")
	if err != nil {
		return nil, fmt.Errorf("%w: missing file", domerrors.ErrValidation)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, c.maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > c.maxBytes {
		return nil, fmt.Errorf("%w: file must be at most %d MB", domerrors.ErrValidation, c.maxBytes>>20)
	}
	return data, nil
}

func (c *MediaController) Upload(w http.ResponseWriter, r *http.Request) {
	u, err := c.auth.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	data, err := c.readUpload(w, r)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := c.media.Upload(r.Context(), u, data, r.FormValue("description"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"media": a})
}

func (c *MediaController) Describe(w http.ResponseWriter, r *http.Request) {
	u, err := c.auth.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body struct {
		Description string `json:"description"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body); err != nil {
		writeError(w, domerrors.ErrValidation)
		return
	}
	if err := c.media.Describe(r.Context(), u, r.PathValue("id"), body.Description); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (c *MediaController) Avatar(w http.ResponseWriter, r *http.Request) {
	u, err := c.auth.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	data, err := c.readUpload(w, r)
	if err != nil {
		writeError(w, err)
		return
	}
	updated, err := c.media.SetAvatar(r.Context(), u, data)
	if err != nil {
		writeError(w, err)
		return
	}
	c.social.PublishProfile(r.Context(), updated)
	writeJSON(w, http.StatusOK, map[string]any{"user": updated})
}

// Serve sends a stored media file; names are validated so no path tricks are possible.
func (c *MediaController) Serve(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !mediaFileRe.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	http.ServeFile(w, r, filepath.Join(c.dir, name))
}
