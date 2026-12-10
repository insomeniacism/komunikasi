// Package media stores uploaded files on local disk and sanitizes images.
package media

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// fileNameRe is the only shape of names we write or serve (random hex + extension).
var fileNameRe = regexp.MustCompile(`^[a-f0-9]{24}\.(jpg|png|gif|webp)$`)

// ValidName reports whether name is a media file name produced by this package.
func ValidName(name string) bool { return fileNameRe.MatchString(name) }

type LocalStore struct{ dir string }

func NewLocalStore(dir string) (*LocalStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &LocalStore{dir: dir}, nil
}

func (s *LocalStore) Dir() string { return s.dir }

func (s *LocalStore) Save(_ context.Context, name string, data []byte) error {
	if !ValidName(name) {
		return fmt.Errorf("invalid media name %q", name)
	}
	tmp, err := os.CreateTemp(s.dir, ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(s.dir, name))
}

func (s *LocalStore) Delete(_ context.Context, name string) error {
	if !ValidName(name) {
		return nil
	}
	err := os.Remove(filepath.Join(s.dir, name))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
