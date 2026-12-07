package api

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// thumbQLManageWorks reports whether qlmanage(1) is available AND actually
// runnable in this environment. Thumbnail generation shells out to it and is
// macOS-only; some sandboxes have the binary but kill it on exec, so we probe
// a real invocation before relying on it.
func thumbQLManageWorks(t *testing.T) bool {
	t.Helper()
	if _, err := exec.LookPath("qlmanage"); err != nil {
		return false
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "probe.png")
	if err := os.WriteFile(src, transparentPNG, 0o644); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "qlmanage", "-t", "-s", "32", "-o", dir, src)
	// If the process can't even run (sandbox kill, missing perms), skip.
	return cmd.Run() == nil
}

func TestThumbMissingPathIsBadRequest(t *testing.T) {
	root := t.TempDir()
	srv := httptest.NewServer(ThumbHandler(root))
	defer srv.Close()

	res, err := srv.Client().Get(srv.URL + "/api/thumb/")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", res.StatusCode)
	}
}

func TestThumbTraversalIsForbidden(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "thumb-secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(outside)

	srv := httptest.NewServer(ThumbHandler(root))
	defer srv.Close()

	res, err := srv.Client().Get(srv.URL + "/api/thumb/../" + filepath.Base(outside))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK {
		t.Errorf("traversal succeeded — status %d", res.StatusCode)
	}
}

func TestThumbNotFound(t *testing.T) {
	root := t.TempDir()
	srv := httptest.NewServer(ThumbHandler(root))
	defer srv.Close()

	res, err := srv.Client().Get(srv.URL + "/api/thumb/nope.jpg")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", res.StatusCode)
	}
}

func TestThumbCacheKeyVariesWithSizeAndContent(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "a.jpg")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	c := newThumbCache()
	k256 := c.key(p, info, 256)
	k512 := c.key(p, info, 512)
	if k256 == k512 {
		t.Errorf("key should vary with size")
	}
	if k256 == c.key(filepath.Join(root, "b.jpg"), info, 256) {
		t.Errorf("key should vary with path")
	}
}

func TestThumbCacheReturnsCachedFileWithoutGenerating(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "a.jpg")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	c := newThumbCache()
	// Pre-seed the cache slot so get() returns it directly without invoking
	// any external tool.
	key := c.key(p, info, 256)
	cached := filepath.Join(c.dir, key+".png")
	if err := os.WriteFile(cached, transparentPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(cached)

	got, err := c.get(context.Background(), p, info, 256)
	if err != nil {
		t.Fatal(err)
	}
	if got != cached {
		t.Errorf("get: got %q, want cached %q", got, cached)
	}
}

func TestThumbCacheGetRespectsCancelledContext(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "a.jpg")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	c := newThumbCache()
	// Occupy the in-flight slot with a call that never completes, so get()
	// for the same key has to wait — then cancel and assert it returns the
	// context error rather than blocking.
	key := c.key(p, info, 256)
	c.mu.Lock()
	c.inFly[key] = &thumbCall{done: make(chan struct{})}
	c.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.get(ctx, p, info, 256); err == nil {
		t.Errorf("expected context error from cancelled get")
	}
}

func TestThumbCacheGetWaitsForInFlightResult(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "a.jpg")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	c := newThumbCache()
	key := c.key(p, info, 256)
	out := filepath.Join(c.dir, key+".png")
	t.Cleanup(func() { os.Remove(out) })

	// Simulate an in-flight generation that completes with a result.
	call := &thumbCall{done: make(chan struct{})}
	c.mu.Lock()
	c.inFly[key] = call
	c.mu.Unlock()
	go func() {
		call.path = out
		close(call.done)
	}()

	got, err := c.get(context.Background(), p, info, 256)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got != out {
		t.Errorf("get returned %q, want in-flight result %q", got, out)
	}
}

func TestThumbServesCachedFileOverHTTP(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "a.jpg")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	// Pre-seed cache so the handler serves bytes without generating.
	c := newThumbCache()
	key := c.key(p, info, 256)
	cached := filepath.Join(c.dir, key+".png")
	if err := os.WriteFile(cached, transparentPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(cached)

	srv := httptest.NewServer(ThumbHandler(root))
	defer srv.Close()

	res, err := srv.Client().Get(srv.URL + "/api/thumb/a.jpg")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type: got %q, want image/png", ct)
	}
	if corp := res.Header.Get("Cross-Origin-Resource-Policy"); corp != "cross-origin" {
		t.Errorf("CORP: got %q, want cross-origin", corp)
	}
	body := new(bytes.Buffer)
	_, _ = body.ReadFrom(res.Body)
	if !bytes.Equal(body.Bytes(), transparentPNG) {
		t.Errorf("body did not match cached PNG")
	}
}

func TestThumbGeneratesViaHandlerWhenQLManageWorks(t *testing.T) {
	if !thumbQLManageWorks(t) {
		t.Skip("qlmanage not available or not runnable in this environment")
	}
	root := t.TempDir()
	src := filepath.Join(root, "pixel.png")
	if err := os.WriteFile(src, transparentPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(ThumbHandler(root))
	defer srv.Close()

	// First request triggers generation (exercises get()'s goroutine path);
	// second hits the on-disk cache.
	for i := 0; i < 2; i++ {
		res, err := srv.Client().Get(srv.URL + "/api/thumb/pixel.png?w=64")
		if err != nil {
			t.Fatal(err)
		}
		body := new(bytes.Buffer)
		_, _ = body.ReadFrom(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("request %d: status %d", i, res.StatusCode)
		}
		if body.Len() == 0 {
			t.Errorf("request %d: empty thumbnail body", i)
		}
	}
}

func TestThumbWidthParamSelectsDistinctCacheSlot(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "a.jpg")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	c := newThumbCache()
	// Seed the w=512 slot only.
	key512 := c.key(p, info, 512)
	cached := filepath.Join(c.dir, key512+".png")
	if err := os.WriteFile(cached, transparentPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(cached)

	srv := httptest.NewServer(ThumbHandler(root))
	defer srv.Close()

	res, err := srv.Client().Get(srv.URL + "/api/thumb/a.jpg?w=512")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200 (w=512 slot was seeded)", res.StatusCode)
	}
}

func TestThumbInvalidWidthFallsBackToDefault(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "a.jpg")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	c := newThumbCache()
	// Seed the default (256) slot; invalid/out-of-range w should use it.
	key := c.key(p, info, 256)
	cached := filepath.Join(c.dir, key+".png")
	if err := os.WriteFile(cached, transparentPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(cached)

	srv := httptest.NewServer(ThumbHandler(root))
	defer srv.Close()

	for _, w := range []string{"0", "-5", "9999", "abc"} {
		res, err := srv.Client().Get(srv.URL + "/api/thumb/a.jpg?w=" + w)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Errorf("w=%s: got %d, want 200 (should fall back to 256)", w, res.StatusCode)
		}
	}
}

var transparentPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func TestGenerateThumbnailUnsupportedDoesNotCacheBlankPlaceholder(t *testing.T) {
	if !thumbQLManageWorks(t) {
		t.Skip("qlmanage not available or not runnable in this environment")
	}
	root := t.TempDir()
	// An empty file cannot be decoded by qlmanage, Go image, or ffmpeg;
	// generateThumbnail must return errThumbUnsupported instead of caching a
	// 1x1 blank PNG that would poison future fallback attempts.
	src := filepath.Join(root, "empty.bin")
	if err := os.WriteFile(src, []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out.png")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := generateThumbnail(ctx, src, out, 256)
	if !errors.Is(err, errThumbUnsupported) {
		t.Fatalf("generateThumbnail: got %v, want errThumbUnsupported", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Fatalf("output should not have been cached for unrenderable input (statErr=%v)", statErr)
	}
}

func TestGenerateThumbnailRealImage(t *testing.T) {
	if !thumbQLManageWorks(t) {
		t.Skip("qlmanage not available or not runnable in this environment")
	}
	root := t.TempDir()
	src := filepath.Join(root, "pixel.png")
	if err := os.WriteFile(src, transparentPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out.png")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := generateThumbnail(ctx, src, out, 64); err != nil {
		t.Fatalf("generateThumbnail: %v", err)
	}
	fi, err := os.Stat(out)
	if err != nil || fi.Size() == 0 {
		t.Fatalf("output missing or empty: %v", err)
	}
}

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 256), G: uint8(y % 256), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestThumbRejectsReservedAndNonMediaFiles(t *testing.T) {
	root := t.TempDir()
	files := []string{".env", "degu.db", "degu.db-wal", "index.json", "index.json.bak", "secrets.json", "notes.txt"}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "dir.jpg"), 0o755); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(ThumbHandler(root))
	defer srv.Close()

	for _, name := range files {
		res, err := srv.Client().Get(srv.URL + "/api/thumb/" + name)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("GET /api/thumb/%s: got %d, want 404", name, res.StatusCode)
		}
	}

	res, err := srv.Client().Get(srv.URL + "/api/thumb/dir.jpg")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("GET /api/thumb/dir.jpg: got %d, want 400", res.StatusCode)
	}
}

func TestThumbPureGoCrossPlatformResizeAndDashFilename(t *testing.T) {
	root := t.TempDir()
	// Also exercise leading-dash filename safety (no flag injection).
	jpgPath := filepath.Join(root, "-photo.jpg")
	if err := os.WriteFile(jpgPath, makeTestJPEG(t, 400, 200), 0o644); err != nil {
		t.Fatal(err)
	}
	pngPath := filepath.Join(root, "tall.png")
	if err := os.WriteFile(pngPath, makeTestPNG(t, 120, 240), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(ThumbHandler(root))
	defer srv.Close()

	// Wide JPEG resized to w=100 -> 100x50.
	res, err := srv.Client().Get(srv.URL + "/api/thumb/-photo.jpg?w=100")
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(res.Body)
	res.Body.Close()
	if err != nil {
		t.Fatalf("decode thumb PNG: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", res.StatusCode)
	}
	if b := img.Bounds(); b.Dx() != 100 || b.Dy() != 50 {
		t.Errorf("wide thumb size: got %dx%d, want 100x50", b.Dx(), b.Dy())
	}

	// Tall PNG resized to w=80 -> 40x80.
	res, err = srv.Client().Get(srv.URL + "/api/thumb/tall.png?w=80")
	if err != nil {
		t.Fatal(err)
	}
	img, err = png.Decode(res.Body)
	res.Body.Close()
	if err != nil {
		t.Fatalf("decode tall thumb PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 40 || b.Dy() != 80 {
		t.Errorf("tall thumb size: got %dx%d, want 40x80", b.Dx(), b.Dy())
	}
}

func TestThumbCacheValidationAndInvalidationOnEdit(t *testing.T) {
	root := t.TempDir()
	imgPath := filepath.Join(root, "edit.png")
	if err := os.WriteFile(imgPath, makeTestPNG(t, 64, 64), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(ThumbHandler(root))
	defer srv.Close()

	res1, err := srv.Client().Get(srv.URL + "/api/thumb/edit.png?w=64")
	if err != nil {
		t.Fatal(err)
	}
	res1.Body.Close()
	if res1.StatusCode != http.StatusOK {
		t.Fatalf("first fetch: got %d, want 200", res1.StatusCode)
	}
	if cc := res1.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control: got %q, want no-cache", cc)
	}
	etag1 := res1.Header.Get("ETag")
	if etag1 == "" {
		t.Fatalf("ETag missing")
	}

	// Matching If-None-Match yields 304 Not Modified.
	req304, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/thumb/edit.png?w=64", nil)
	req304.Header.Set("If-None-Match", etag1)
	res304, err := srv.Client().Do(req304)
	if err != nil {
		t.Fatal(err)
	}
	res304.Body.Close()
	if res304.StatusCode != http.StatusNotModified {
		t.Errorf("conditional fetch: got %d, want 304", res304.StatusCode)
	}

	// Overwrite the image (different size + mtime) -> ETag must change and return 200.
	if err := os.WriteFile(imgPath, makeTestPNG(t, 80, 40), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(5 * time.Second)
	_ = os.Chtimes(imgPath, future, future)

	req2, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/thumb/edit.png?w=64", nil)
	req2.Header.Set("If-None-Match", etag1)
	res2, err := srv.Client().Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != http.StatusOK {
		t.Errorf("post-edit fetch with old ETag: got %d, want 200", res2.StatusCode)
	}
	if etag2 := res2.Header.Get("ETag"); etag2 == "" || etag2 == etag1 {
		t.Errorf("post-edit ETag should change: old=%q new=%q", etag1, etag2)
	}
}

func TestThumbUnsupportedFormatReturns501WithoutTools(t *testing.T) {
	t.Setenv("PATH", "")
	root := t.TempDir()
	// Undecodable video bytes with no qlmanage/ffmpeg on PATH.
	if err := os.WriteFile(filepath.Join(root, "clip.mp4"), []byte("not-a-real-mp4"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(ThumbHandler(root))
	defer srv.Close()

	res, err := srv.Client().Get(srv.URL + "/api/thumb/clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotImplemented {
		t.Errorf("status: got %d, want 501", res.StatusCode)
	}
}

func TestThumbCacheBoundsConcurrency(t *testing.T) {
	root := t.TempDir()
	cacheDir := t.TempDir()
	const maxConc = 2
	const total = 6

	var active atomic.Int32
	var peak atomic.Int32

	c := newThumbCacheWith(cacheDir, maxConc, func(ctx context.Context, src, out string, size int) error {
		cur := active.Add(1)
		for {
			prev := peak.Load()
			if cur <= prev || peak.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		active.Add(-1)
		return os.WriteFile(out, transparentPNG, 0o644)
	})

	var wg sync.WaitGroup
	errs := make(chan error, total)
	for i := 0; i < total; i++ {
		p := filepath.Join(root, "f"+string(rune('a'+i))+".png")
		if err := os.WriteFile(p, transparentPNG, 0o644); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func(path string, fi os.FileInfo) {
			defer wg.Done()
			if _, err := c.get(context.Background(), path, fi, 64); err != nil {
				errs <- err
			}
		}(p, info)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("get failed: %v", err)
	}
	if got := peak.Load(); got > maxConc {
		t.Errorf("peak concurrent thumbnail generations: got %d, want <= %d", got, maxConc)
	}
}

func TestThumbCacheRejectsSymlinkAndUsesPrivateMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX dir permissions and symlink setup differ on Windows")
	}
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "thumbs")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "photo.png")
	if err := os.WriteFile(src, transparentPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	c := newThumbCacheWith(cacheDir, 1, func(_ context.Context, _, out string, _ int) error {
		return os.WriteFile(out, transparentPNG, 0o600)
	})
	key := c.key(src, info, 64)
	if err := os.Symlink(secret, filepath.Join(cacheDir, key+".png")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if _, err := c.get(context.Background(), src, info, 64); err == nil {
		t.Fatal("expected thumbCache.get to reject symlinked cache entry")
	}

	// Verify newThumbCache creates its directory with 0700.
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "xdg-cache"))
	t.Setenv("HOME", filepath.Join(dir, "home"))
	tc := newThumbCache()
	fi, err := os.Stat(tc.dir)
	if err != nil {
		t.Fatalf("stat cache dir: %v", err)
	}
	if perm := fi.Mode().Perm(); perm&0o077 != 0 {
		t.Errorf("cache dir mode %04o should not be group/world accessible", perm)
	}
}
