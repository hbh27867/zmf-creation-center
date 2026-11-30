package server

import (
	"fmt"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/hbh27867/zmf-creation-center/client/internal/appdir"
)

// Legacy gallery stills live outside the pack; this route serves them
// read-only. Root is ZMF_STILLS_ROOT or <home>/Documents/UP主风格研究/stills.
var (
	stillsBook = regexp.MustCompile(`^BV[0-9A-Za-z]{8,14}$`)
	stillsFile = regexp.MustCompile(`^s\d{2}_(mid|strip)\.jpg$`)
)

func (s *Server) zmfStills(w http.ResponseWriter, r *http.Request) {
	book, name := r.PathValue("book"), r.PathValue("file")
	if !stillsBook.MatchString(book) || !stillsFile.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	root := strings.TrimSpace(os.Getenv("ZMF_STILLS_ROOT"))
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		root = filepath.Join(home, "Documents", "UP主风格研究", "stills")
	}
	path := filepath.Join(root, book, name)
	if rel, err := filepath.Rel(root, path); err != nil || strings.HasPrefix(rel, "..") {
		http.NotFound(w, r)
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	// ?w=<px> serves a cached thumbnail (160–960); 4K stills are ~3 MB each.
	if width, convErr := strconv.Atoi(r.URL.Query().Get("w")); convErr == nil && width >= 160 && width <= 960 {
		thumb := filepath.Join(appdir.Root(), "cache", "stills", book, fmt.Sprintf("%s.w%d.jpg", strings.TrimSuffix(name, ".jpg"), width))
		if _, statErr := os.Stat(thumb); statErr != nil {
			if err := buildStillsThumb(path, thumb, width); err != nil {
				http.Error(w, "thumbnail failed", http.StatusInternalServerError)
				return
			}
		}
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(w, r, thumb)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, path)
}

func buildStillsThumb(src, dst string, width int) error {
	file, err := os.Open(src)
	if err != nil {
		return err
	}
	img, err := jpeg.Decode(file)
	file.Close()
	if err != nil {
		return err
	}
	scaled := scaleToWidth(img, width)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	if err := writeJPEGThumb(tmp, scaled); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
