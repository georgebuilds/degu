package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestResolveRootExplicitArg(t *testing.T) {
	dir := t.TempDir()
	got, err := resolveRoot(dir)
	if err != nil {
		t.Fatalf("resolveRoot(%q): %v", dir, err)
	}
	if got != dir {
		t.Errorf("resolveRoot(%q) = %q, want %q", dir, got, dir)
	}
}

func TestResolveRootExplicitArgRejectsFiles(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "not-a-dir-*")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	f.Close()
	if _, err := resolveRoot(f.Name()); err == nil {
		t.Errorf("expected error when arg is a regular file, got nil")
	}
}

func TestResolveRootExplicitArgRejectsMissing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	if _, err := resolveRoot(missing); err == nil {
		t.Errorf("expected error when arg path is missing, got nil")
	}
}

// resolveRoot without an arg defers to bundleHomeDir(), which reads
// os.Executable() — under `go test` that's the compiled test binary in a
// temp dir, which both exists and is a directory. So calling resolveRoot("")
// must succeed and must NOT fall back to ~/Pictures anymore. We don't pin
// the exact path; we just assert "no error, and it's a real directory" to
// catch any future drift back toward a Pictures fallback.
func TestResolveRootNoArgUsesBundleHomeDir(t *testing.T) {
	got, err := resolveRoot("")
	if err != nil {
		t.Fatalf("resolveRoot(\"\"): %v", err)
	}
	info, err := os.Stat(got)
	if err != nil || !info.IsDir() {
		t.Fatalf("resolveRoot returned %q which is not a directory: %v", got, err)
	}
	if home, _ := os.UserHomeDir(); home != "" {
		pictures := filepath.Join(home, "Pictures")
		if got == pictures {
			t.Errorf("resolveRoot fell back to %q — strict mode should not", pictures)
		}
		if got == home {
			t.Errorf("resolveRoot fell back to home %q — strict mode should not", home)
		}
		if !strings.HasPrefix(got, os.TempDir()) && !strings.Contains(got, "go-build") {
			t.Logf("resolveRoot returned %q (likely the test binary's dir under TempDir)", got)
		}
	}
}

func TestBundleHomeDirMacAppBundle(t *testing.T) {
	exe := filepath.FromSlash("/Users/me/Photos/degu.app/Contents/MacOS/degu")
	got := bundleHomeDirFor(exe)
	want := filepath.FromSlash("/Users/me/Photos")
	if got != want {
		t.Errorf("bundleHomeDirFor(%q) = %q, want %q", exe, got, want)
	}
}

func TestBundleHomeDirPlainBinary(t *testing.T) {
	exe := filepath.FromSlash("/Users/me/Photos/degu")
	got := bundleHomeDirFor(exe)
	want := filepath.FromSlash("/Users/me/Photos")
	if got != want {
		t.Errorf("bundleHomeDirFor(%q) = %q, want %q", exe, got, want)
	}
}

// A binary that lives under a `MacOS` directory but isn't part of a real
// .app bundle should not be treated as a bundled install — returning the
// bare MacOS path would mislead resolveRoot into using it as a media root.
func TestBundleHomeDirPartialBundleReturnsEmpty(t *testing.T) {
	cases := []string{
		"/Users/me/Documents/MacOS/degu",
		"/Users/me/Documents/MacOS/Contents/MacOS/degu",
		"/Users/me/Documents/MacOS/Contents/degu/MacOS/degu",
	}
	for _, exe := range cases {
		got := bundleHomeDirFor(filepath.FromSlash(exe))
		if got != "" {
			t.Errorf("bundleHomeDirFor(%q) = %q, want \"\"", exe, got)
		}
	}
}

func TestSingleInstanceIDKeyedByCanonicalRoot(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()

	idA := singleInstanceID(dirA)
	idB := singleInstanceID(dirB)

	if !strings.HasPrefix(idA, "com.georgebuilds.degu.root") {
		t.Fatalf("unexpected prefix: %q", idA)
	}
	if len(strings.TrimPrefix(idA, "com.georgebuilds.degu.root")) != 12 {
		t.Errorf("expected 12-char hex suffix, got %q", idA)
	}
	if idA == idB {
		t.Errorf("distinct roots must produce distinct lock IDs: both %q", idA)
	}
	// Trailing slash / uncleaned path resolves to the same ID.
	if got := singleInstanceID(dirA + string(filepath.Separator) + "."); got != idA {
		t.Errorf("uncleaned path ID = %q, want %q", got, idA)
	}
	// Symlink to the same folder resolves to the same ID.
	link := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dirA, link); err == nil {
		if got := singleInstanceID(link); got != idA {
			t.Errorf("symlink ID = %q, want %q", got, idA)
		}
	}
}

func TestSingleInstanceIDWindowsCaseInsensitive(t *testing.T) {
	a := singleInstanceIDForOS(`\\NAS\Photos`, "windows")
	b := singleInstanceIDForOS(`\\nas\photos`, "windows")
	if a != b {
		t.Errorf("Windows singleInstanceID should be case-insensitive: %q != %q", a, b)
	}
}

func TestFilterDesktopArgsDarwinPSN(t *testing.T) {
	in := []string{"-psn_0_123456", "/Users/me/Photos"}
	gotDarwin := filterDesktopArgs(in, "darwin")
	wantDarwin := []string{"/Users/me/Photos"}
	if !reflect.DeepEqual(gotDarwin, wantDarwin) {
		t.Errorf("filterDesktopArgs(darwin) = %v, want %v", gotDarwin, wantDarwin)
	}
	gotLinux := filterDesktopArgs(in, "linux")
	if !reflect.DeepEqual(gotLinux, in) {
		t.Errorf("filterDesktopArgs(linux) = %v, want %v", gotLinux, in)
	}
}

func TestIsTranslocatedPath(t *testing.T) {
	if !isTranslocatedPath("/private/var/folders/xx/yy/T/AppTranslocation/ABC-123/d/degu.app/Contents/MacOS/degu") {
		t.Error("expected AppTranslocation path to be detected")
	}
	if isTranslocatedPath("/Users/me/Photos/degu.app/Contents/MacOS/degu") {
		t.Error("normal bundle path must not be flagged as translocated")
	}
}

func TestLoopbackMediaHandlerSecurityAndRange(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "clip.mp4"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	const expectedHost = "127.0.0.1:43210"
	h := newLoopbackMediaHandler("tok123", expectedHost, root)

	// Realistic Windows WebView2 request: SPA lives on http://wails.localhost/
	// and sends Sec-Fetch-Site: cross-site to http://127.0.0.1:<port>.
	req := httptest.NewRequest(http.MethodGet, "/tok123/api/file/clip.mp4", nil)
	req.Host = expectedHost
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Referer", "http://wails.localhost/")
	req.Header.Set("Range", "bytes=2-5")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("valid WebView2 range GET: got %d, want 206; body=%s", rec.Code, rec.Body.String())
	}
	body, _ := io.ReadAll(rec.Body)
	if string(body) != "2345" {
		t.Errorf("range body = %q, want 2345", string(body))
	}

	for _, origin := range []string{"wails://wails", "wails://localhost", "wails://elsewhere"} {
		t.Run(origin, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodHead, "/tok123/api/file/clip.mp4", nil)
			req.Host = expectedHost
			req.Header.Set("Origin", origin)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			want := http.StatusOK
			if origin == "wails://elsewhere" {
				want = http.StatusForbidden
			}
			if rec.Code != want {
				t.Errorf("HEAD from %s: got %d, want %d", origin, rec.Code, want)
			}
		})
	}

	// Foreign Host (DNS rebinding) rejected.
	reqBadHost := httptest.NewRequest(http.MethodGet, "/tok123/api/file/clip.mp4", nil)
	reqBadHost.Host = "evil.example:43210"
	recBadHost := httptest.NewRecorder()
	h.ServeHTTP(recBadHost, reqBadHost)
	if recBadHost.Code != http.StatusForbidden {
		t.Errorf("foreign host: got %d, want 403", recBadHost.Code)
	}

	// Foreign Origin/Referer rejected.
	reqBadOrigin := httptest.NewRequest(http.MethodGet, "/tok123/api/file/clip.mp4", nil)
	reqBadOrigin.Host = expectedHost
	reqBadOrigin.Header.Set("Origin", "https://evil.example")
	recBadOrigin := httptest.NewRecorder()
	h.ServeHTTP(recBadOrigin, reqBadOrigin)
	if recBadOrigin.Code != http.StatusForbidden {
		t.Errorf("foreign origin: got %d, want 403", recBadOrigin.Code)
	}

	reqBadRef := httptest.NewRequest(http.MethodGet, "/tok123/api/file/clip.mp4", nil)
	reqBadRef.Host = expectedHost
	reqBadRef.Header.Set("Referer", "https://evil.example/page")
	recBadRef := httptest.NewRecorder()
	h.ServeHTTP(recBadRef, reqBadRef)
	if recBadRef.Code != http.StatusForbidden {
		t.Errorf("foreign referer: got %d, want 403", recBadRef.Code)
	}

	// Wrong token rejected.
	reqBadTok := httptest.NewRequest(http.MethodGet, "/wrong/api/file/clip.mp4", nil)
	reqBadTok.Host = expectedHost
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBadTok)
	if recBad.Code != http.StatusNotFound {
		t.Errorf("wrong token: got %d, want 404", recBad.Code)
	}

	// DELETE refused on read-only media streamer.
	reqDel := httptest.NewRequest(http.MethodDelete, "/tok123/api/file/clip.mp4", nil)
	reqDel.Host = expectedHost
	recDel := httptest.NewRecorder()
	h.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusMethodNotAllowed {
		t.Errorf("DELETE: got %d, want 405", recDel.Code)
	}
}
