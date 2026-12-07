package api

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io/fs"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

var errThumbUnsupported = errors.New("thumbnail generation unavailable for this file format")

// ThumbHandler returns a 256-px (or ?w=N, up to 1024-px) PNG thumbnail for the
// media file at /api/thumb/{path}.
//
// Only servable, non-reserved media files are allowed. On macOS, qlmanage(1) is
// used when available; on all platforms (and as a fallback), common images are
// decoded and resized in pure Go, and ffmpeg is used if present on PATH for
// video or additional image formats. Results are cached on disk under
// os.UserCacheDir keyed by path + size + mtime + width, and served with ETag +
// Cache-Control: no-cache so edits or scrubs invalidate immediately.
func ThumbHandler(root string) http.Handler {
	const prefix = "/api/thumb/"
	cache := newThumbCache()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := trimAPIPrefix(r, prefix)
		if rel == "" {
			writeJSONError(w, http.StatusBadRequest, "thumb: missing path")
			return
		}
		abs, err := SafeJoin(root, rel)
		if err != nil {
			writeJSONError(w, http.StatusForbidden, err.Error())
			return
		}
		base := strings.ToLower(filepath.Base(abs))
		if isReservedFilename(base) || !isServableExt(strings.ToLower(filepath.Ext(abs))) {
			writeJSONError(w, http.StatusNotFound, "thumb: "+rel)
			return
		}
		info, err := os.Stat(abs)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				writeJSONError(w, http.StatusNotFound, "thumb: "+rel)
				return
			}
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if info.IsDir() {
			writeJSONError(w, http.StatusBadRequest, "thumb: is a directory")
			return
		}
		if !info.Mode().IsRegular() {
			writeJSONError(w, http.StatusNotFound, "thumb: "+rel)
			return
		}

		size := 256
		if v := r.URL.Query().Get("w"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 1024 {
				size = n
			}
		}

		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()

		key := cache.key(abs, info, size)
		thumbPath, err := cache.get(ctx, abs, info, size)
		if err != nil {
			if errors.Is(err, errThumbUnsupported) {
				writeJSONError(w, http.StatusNotImplemented, "thumb: "+err.Error())
				return
			}
			writeJSONError(w, http.StatusInternalServerError, "thumb: "+err.Error())
			return
		}

		f, err := os.Open(thumbPath)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("ETag", `"`+key+`"`)
		// Allow caching while requiring ETag/Last-Modified revalidation so
		// edited or metadata-scrubbed files at the same path refresh cleanly.
		w.Header().Set("Cache-Control", "no-cache")
		// See file.go: relax the SPA-shell CORP for media-style bytes.
		w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
		http.ServeContent(w, r, "thumb.png", info.ModTime(), f)
	})
}

// thumbCache serialises concurrent generation for the same file via per-key
// singleflight, bounds total concurrent generation workers with a semaphore,
// and stores results under os.UserCacheDir.
type thumbCache struct {
	dir      string
	sem      chan struct{}
	generate func(ctx context.Context, src, out string, size int) error
	mu       sync.Mutex
	inFly    map[string]*thumbCall
}

type thumbCall struct {
	done chan struct{}
	path string
	err  error
}

func newThumbCache() *thumbCache {
	var dir string
	if base, err := os.UserCacheDir(); err == nil {
		dir = filepath.Join(base, "com.georgebuilds.degu", "thumbs")
		_ = os.MkdirAll(dir, 0o700)
		_ = os.Chmod(dir, 0o700)
	} else if tmpDir, mkErr := os.MkdirTemp("", "degu-thumbs-*"); mkErr == nil {
		dir = tmpDir
	} else {
		dir = filepath.Join(os.TempDir(), "com.georgebuilds.degu", "thumbs")
		_ = os.MkdirAll(dir, 0o700)
	}
	return newThumbCacheWith(dir, runtime.NumCPU(), generateThumbnail)
}

func newThumbCacheWith(dir string, maxConcurrent int, gen func(ctx context.Context, src, out string, size int) error) *thumbCache {
	if maxConcurrent < 1 {
		maxConcurrent = 1
	}
	if gen == nil {
		gen = generateThumbnail
	}
	return &thumbCache{
		dir:      dir,
		sem:      make(chan struct{}, maxConcurrent),
		generate: gen,
		inFly:    map[string]*thumbCall{},
	}
}

func (c *thumbCache) key(absPath string, info os.FileInfo, size int) string {
	h := sha1.New()
	fmt.Fprintf(h, "%s\x00%d\x00%d\x00%d", absPath, info.Size(), info.ModTime().UnixNano(), size)
	return hex.EncodeToString(h.Sum(nil))
}

func (c *thumbCache) get(ctx context.Context, absPath string, info os.FileInfo, size int) (string, error) {
	key := c.key(absPath, info, size)
	out := filepath.Join(c.dir, key+".png")

	if fi, err := os.Lstat(out); err == nil {
		if fi.Mode().IsRegular() {
			return out, nil
		}
		return "", fmt.Errorf("cache entry is not a regular file")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}

	c.mu.Lock()
	if call, ok := c.inFly[key]; ok {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.path, call.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	call := &thumbCall{done: make(chan struct{})}
	c.inFly[key] = call
	c.mu.Unlock()

	go func() {
		defer close(call.done)
		// note: don't tie generation to the first caller's request ctx —
		// if they cancel, all waiters fail. Use a fresh context with our
		// own timeout so other waiters still get the result.
		genCtx, genCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer genCancel()

		var err error
		select {
		case c.sem <- struct{}{}:
			err = c.generate(genCtx, absPath, out, size)
			<-c.sem
		case <-genCtx.Done():
			err = genCtx.Err()
		}

		c.mu.Lock()
		if err != nil {
			call.err = err
		} else {
			call.path = out
		}
		delete(c.inFly, key)
		c.mu.Unlock()
	}()

	select {
	case <-call.done:
		return call.path, call.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// generateThumbnail produces a PNG thumbnail at out (fitting within size x size)
// using the best backend available on the current platform:
//  1. macOS QuickLook (`qlmanage`) when running on darwin and present on PATH.
//  2. Pure-Go image decoding/resizing (JPEG, PNG, GIF).
//  3. External `ffmpeg` CLI when available on PATH (videos and additional formats).
//
// Returns errThumbUnsupported when no backend can decode src.
func generateThumbnail(ctx context.Context, src, out string, size int) error {
	if runtime.GOOS == "darwin" {
		if _, err := exec.LookPath("qlmanage"); err == nil {
			if qlErr := generateThumbnailQLManage(ctx, src, out, size); qlErr == nil {
				return nil
			}
		}
	}

	ffmpegPath, ffLookupErr := findFFmpeg()

	if err := generateThumbnailGoImage(src, out, size); err == nil {
		return nil
	} else if !errors.Is(err, image.ErrFormat) {
		// Fall through to ffmpeg if a corrupted/unusual file cannot be decoded
		// by stdlib, otherwise report unsupported when ffmpeg is unavailable.
		if ffLookupErr != nil {
			return err
		}
	}

	if ffLookupErr == nil {
		if ffErr := generateThumbnailFFmpegWithBinary(ctx, ffmpegPath, src, out, size); ffErr == nil {
			return nil
		}
	}

	return errThumbUnsupported
}

// findFFmpeg locates the ffmpeg executable on PATH and, on macOS (where Finder
// launches inherit a minimal PATH excluding Homebrew), checks standard Homebrew
// bin directories.
func findFFmpeg() (string, error) {
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p, nil
	}
	if runtime.GOOS == "darwin" {
		for _, candidate := range []string{"/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg"} {
			if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() && fi.Mode().Perm()&0o111 != 0 {
				return candidate, nil
			}
		}
	}
	return "", exec.ErrNotFound
}

// generateThumbnailQLManage invokes qlmanage(1) and renames its output into
// place. Passes "--" before src to prevent flag injection on filenames starting
// with "-".
func generateThumbnailQLManage(ctx context.Context, src, out string, size int) error {
	tmpDir, err := os.MkdirTemp(filepath.Dir(out), "ql-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	cmd := exec.CommandContext(ctx, "qlmanage",
		"-t",
		"-s", strconv.Itoa(size),
		"-o", tmpDir,
		"--",
		src,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("qlmanage failed: %w (%s)", err, string(output))
	}

	// qlmanage names the output "<basename>.png".
	base := filepath.Base(src) + ".png"
	produced := filepath.Join(tmpDir, base)
	fi, err := os.Stat(produced)
	if err != nil || fi.Size() == 0 {
		// Do not cache a blank placeholder; return an error so generateThumbnail
		// falls through to Go image decoding and ffmpeg (or returns 501).
		return fmt.Errorf("qlmanage produced no output for %s", filepath.Base(src))
	}
	_ = os.Chmod(produced, 0o600)
	return os.Rename(produced, out)
}

// generateThumbnailGoImage decodes common raster image formats (JPEG, PNG, GIF)
// in pure Go, scales down preserving aspect ratio to fit within size x size,
// and atomically writes a PNG to out.
func generateThumbnailGoImage(src, out string, size int) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return err
	}

	resized := resizeToFit(img, size)

	tmp, err := os.CreateTemp(filepath.Dir(out), "thumb-*.png")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }

	if err := png.Encode(tmp, resized); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpPath, out); err != nil {
		cleanup()
		return err
	}
	return nil
}

// resizeToFit scales img down to fit inside a maxDim x maxDim square while
// preserving aspect ratio. Images already within maxDim are returned as-is.
func resizeToFit(img image.Image, maxDim int) image.Image {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || maxDim <= 0 || (sw <= maxDim && sh <= maxDim) {
		return img
	}
	var tw, th int
	if sw >= sh {
		tw = maxDim
		th = int(math.Round(float64(sh) * float64(maxDim) / float64(sw)))
	} else {
		th = maxDim
		tw = int(math.Round(float64(sw) * float64(maxDim) / float64(sh)))
	}
	if tw < 1 {
		tw = 1
	}
	if th < 1 {
		th = 1
	}

	dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
	xRatio := float64(sw) / float64(tw)
	yRatio := float64(sh) / float64(th)

	for y := 0; y < th; y++ {
		sy := (float64(y)+0.5)*yRatio - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(math.Floor(sy))
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		fy := sy - float64(y0)
		for x := 0; x < tw; x++ {
			sx := (float64(x)+0.5)*xRatio - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(math.Floor(sx))
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			fx := sx - float64(x0)

			c00 := color.NRGBAModel.Convert(img.At(b.Min.X+x0, b.Min.Y+y0)).(color.NRGBA)
			c10 := color.NRGBAModel.Convert(img.At(b.Min.X+x1, b.Min.Y+y0)).(color.NRGBA)
			c01 := color.NRGBAModel.Convert(img.At(b.Min.X+x0, b.Min.Y+y1)).(color.NRGBA)
			c11 := color.NRGBAModel.Convert(img.At(b.Min.X+x1, b.Min.Y+y1)).(color.NRGBA)

			dst.SetNRGBA(x, y, color.NRGBA{
				R: bilerp(c00.R, c10.R, c01.R, c11.R, fx, fy),
				G: bilerp(c00.G, c10.G, c01.G, c11.G, fx, fy),
				B: bilerp(c00.B, c10.B, c01.B, c11.B, fx, fy),
				A: bilerp(c00.A, c10.A, c01.A, c11.A, fx, fy),
			})
		}
	}
	return dst
}

func bilerp(c00, c10, c01, c11 uint8, fx, fy float64) uint8 {
	top := float64(c00)*(1-fx) + float64(c10)*fx
	bot := float64(c01)*(1-fx) + float64(c11)*fx
	v := math.Round(top*(1-fy) + bot*fy)
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

// generateThumbnailFFmpeg extracts a single scaled PNG frame via ffmpeg.
func generateThumbnailFFmpeg(ctx context.Context, src, out string, size int) error {
	ffmpegPath, err := findFFmpeg()
	if err != nil {
		return err
	}
	return generateThumbnailFFmpegWithBinary(ctx, ffmpegPath, src, out, size)
}

func generateThumbnailFFmpegWithBinary(ctx context.Context, ffmpegPath, src, out string, size int) error {
	tmpDir, err := os.MkdirTemp(filepath.Dir(out), "ff-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	produced := filepath.Join(tmpDir, "frame.png")
	scaleFilter := fmt.Sprintf("scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease", size, size)

	run := func(seek bool) error {
		args := []string{"-v", "error", "-y"}
		if seek {
			args = append(args, "-ss", "00:00:01")
		}
		args = append(args, "-i", src, "-frames:v", "1", "-vf", scaleFilter, "-f", "image2", produced)
		cmd := exec.CommandContext(ctx, ffmpegPath, args...)
		configureSubprocess(cmd)
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("ffmpeg failed: %w (%s)", err, string(output))
		}
		fi, err := os.Stat(produced)
		if err != nil || fi.Size() == 0 {
			return errors.New("ffmpeg produced no output")
		}
		if runtime.GOOS != "windows" {
			_ = os.Chmod(produced, 0o600)
		}
		return nil
	}

	isVideo := mediaKind(src) == "video"
	if isVideo {
		if err := run(true); err == nil {
			return os.Rename(produced, out)
		}
	}
	if err := run(false); err != nil {
		return err
	}
	return os.Rename(produced, out)
}
