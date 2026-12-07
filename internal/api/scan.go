package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ScanEntry mirrors a single file in the recursive listing.
type ScanEntry struct {
	Path    string `json:"path"` // forward-slash relative
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"modTime"` // unix milliseconds
	Kind    string `json:"kind"`    // "image" | "video"
}

type ScanResponse struct {
	Root    string      `json:"root"`
	Entries []ScanEntry `json:"entries"`
}

// videoExts, imageExts and audioExts mirror src/lib/supported-media.ts so the
// server's idea of "media file" matches the SPA's exactly. Keep these lists
// in sync.
var videoExts = map[string]struct{}{
	".mp4": {}, ".m4v": {}, ".webm": {}, ".mov": {}, ".mkv": {}, ".avi": {},
}
var imageExts = map[string]struct{}{
	".jpg": {}, ".jpeg": {}, ".png": {}, ".webp": {},
	".svg": {}, ".avif": {}, ".gif": {}, ".heic": {},
}
var audioExts = map[string]struct{}{
	".mp3": {}, ".wav": {}, ".flac": {}, ".ogg": {},
	".opus": {}, ".aac": {}, ".m4a": {},
}

func mediaKind(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if _, ok := videoExts[ext]; ok {
		return "video"
	}
	if _, ok := imageExts[ext]; ok {
		return "image"
	}
	return ""
}

// isServableExt reports whether GET /api/file/, /api/thumb/, /api/save/, and
// /api/move are allowed to operate on a file with the given (lowercase,
// leading-dot) extension. Media files only; everything else is refused to avoid
// reading, modifying, or leaking arbitrary non-media files under root.
func isServableExt(ext string) bool {
	if _, ok := videoExts[ext]; ok {
		return true
	}
	if _, ok := imageExts[ext]; ok {
		return true
	}
	if _, ok := audioExts[ext]; ok {
		return true
	}
	return false
}

// isReservedFilename reports whether a (lowercased) basename refers to one of
// degu's working files (SQLite DB and siblings, index.json and siblings) or a
// Windows reserved DOS device name (CON, PRN, AUX, NUL, COM1-9, LPT1-9 with
// any extension). The HTTP API refuses to read, write, move, or delete these.
func isReservedFilename(base string) bool {
	if strings.HasPrefix(base, "degu.db") {
		return true
	}
	switch base {
	case "index.json", "index.json.tmp", "index.json.bak":
		return true
	}
	return isWindowsDOSDeviceName(base)
}

func isWindowsDOSDeviceName(base string) bool {
	trimmed := strings.TrimRight(base, " .")
	if trimmed == "" {
		return false
	}
	stem, _, _ := strings.Cut(trimmed, ".")
	switch strings.ToLower(stem) {
	case "con", "prn", "aux", "nul",
		"com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9",
		"lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9":
		return true
	}
	return false
}

// isSkippedDirName reports whether a non-root directory should be skipped
// during media scans and storage stats (Unix dotfiles plus Windows recycle and
// volume system folders, which also appear on Windows-formatted USB drives).
func isSkippedDirName(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case "$recycle.bin", "recycler", "system volume information":
		return true
	}
	return false
}

// ScanHandler walks root recursively and returns every supported media file
// as a flat list with size + mtime.
//
// Hidden directories (leading dot) and the degu working files (degu.db) are
// skipped so the listing stays media-only.
func ScanHandler(root string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entries := make([]ScanEntry, 0, 256)
		err := filepath.WalkDir(root, func(absPath string, d os.DirEntry, walkErr error) error {
			if err := r.Context().Err(); err != nil {
				return err
			}
			if walkErr != nil {
				// Permission failures on individual subtrees shouldn't fail
				// the whole scan — log via response would be noisy, just skip.
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if absPath == root {
					return nil
				}
				if isSkippedDirName(name) || isHiddenOrSystem(d) {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(name, ".") || isHiddenOrSystem(d) {
				return nil
			}
			kind := mediaKind(name)
			if kind == "" {
				return nil
			}
			rel, err := RelFromAbs(root, absPath)
			if err != nil {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			entries = append(entries, ScanEntry{
				Path:    rel,
				Name:    name,
				Size:    info.Size(),
				ModTime: info.ModTime().UnixMilli(),
				Kind:    kind,
			})
			return nil
		})
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				// Client disconnected mid-walk; nothing to write.
				return
			}
			writeJSONError(w, http.StatusInternalServerError, "scan: "+err.Error())
			return
		}

		sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(ScanResponse{Root: root, Entries: entries})
	})
}
