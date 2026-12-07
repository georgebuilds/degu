// Wails entry point for the cross-platform desktop app (macOS arm64, Linux x64, Windows x64).
//
// The CLI binary at cmd/degu/ is the headless flavour (used for releases that
// want to embed degu in a server, or for `degu serve` use-cases). This main.go
// wraps the same internal/server handler in a Wails-managed native webview so a
// double-click gives a real desktop app: native window chrome, app icon,
// single-instance lock, no browser tab.
//
// Wails' AssetServer takes any http.Handler — we hand it the very same handler
// the headless server exposes, serving /api/*, the embedded SPA bundle, and
// local single-threaded @ffmpeg/core WASM assets offline.
package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/georgebuilds/degu/internal/db"
	"github.com/georgebuilds/degu/internal/server"
)

//go:embed build/appicon.png
var appIcon []byte

// version is overridden at link time via -ldflags "-X main.version=…".
var version = "dev"

const closeFlushTimeout = 1500 * time.Millisecond

func main() {
	fs := flag.NewFlagSet("degu", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: degu [path]\n\n")
		fmt.Fprintf(os.Stderr, "  With no path, degu serves the folder the binary lives in.\n")
		fmt.Fprintf(os.Stderr, "  Pass a path to override.\n\n")
		fs.PrintDefaults()
	}
	_ = fs.Parse(filterDesktopArgs(os.Args[1:], runtime.GOOS))

	root, err := resolveRoot(fs.Arg(0))
	if err != nil {
		fatalStartup(err.Error())
	}

	ctx := context.Background()
	store, err := db.Open(ctx, root)
	if err != nil {
		fatalStartup(err.Error())
	}
	defer store.Close()

	mediaBaseURL, closeMediaServer := startDesktopMediaServer(root)
	defer closeMediaServer()

	srv := server.New(server.Config{
		Root:         root,
		Version:      version,
		DB:           store,
		MediaBaseURL: mediaBaseURL,
	})

	var appCtx atomic.Pointer[context.Context]
	var closingState atomic.Int32 // 0 = open, 1 = flushing pending edits, 2 = ready to close

	err = wails.Run(&options.App{
		Title:     "degu",
		Width:     1280,
		Height:    820,
		MinWidth:  720,
		MinHeight: 480,
		AssetServer: &assetserver.Options{
			Handler: srv.Handler(),
		},
		// landing-page --sky-0; same colour the SPA's body gradient bottoms
		// out to in its top corners, so the moment between window-open and
		// SPA-paint is a seamless step into the night sky.
		BackgroundColour: &options.RGBA{R: 5, G: 7, B: 21, A: 255},
		OnStartup: func(ctx context.Context) {
			appCtx.Store(&ctx)
		},
		OnBeforeClose: func(ctx context.Context) bool {
			if closingState.Load() == 2 {
				return false
			}
			if closingState.CompareAndSwap(0, 1) {
				done := make(chan struct{}, 1)
				wailsruntime.EventsOnce(ctx, "degu:flushed", func(_ ...interface{}) {
					select {
					case done <- struct{}{}:
					default:
					}
				})
				wailsruntime.EventsEmit(ctx, "degu:before-close")
				go func() {
					select {
					case <-done:
					case <-time.After(closeFlushTimeout):
					}
					closingState.Store(2)
					wailsruntime.Quit(ctx)
				}()
			}
			return true
		},
		Mac: &mac.Options{
			TitleBar: mac.TitleBarDefault(),
			About: &mac.AboutInfo{
				Title:   "degu",
				Message: "local-first media browser",
			},
			Appearance:           mac.NSAppearanceNameDarkAqua,
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Preferences: &mac.Preferences{
				FullscreenEnabled: mac.Enabled,
			},
		},
		Windows: &windows.Options{
			Theme:               windows.Dark,
			WebviewUserDataPath: webviewUserDataPath(),
		},
		Linux: &linux.Options{
			Icon:             appIcon,
			ProgramName:      "degu",
			WebviewGpuPolicy: linux.WebviewGpuPolicyNever,
		},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: singleInstanceID(root),
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				if ptr := appCtx.Load(); ptr != nil {
					c := *ptr
					wailsruntime.Show(c)
					if wailsruntime.WindowIsMinimised(c) {
						wailsruntime.WindowUnminimise(c)
					}
					wailsruntime.WindowShow(c)
				}
			},
		},
	})
	if err != nil {
		fatalStartup("wails: " + err.Error())
	}
}

func fatalStartup(msg string) {
	reportStartupError("degu could not start", msg)
	log.Fatalf("degu: %s", msg)
}

// filterDesktopArgs strips macOS LaunchServices process serial number flags
// (`-psn_*`) before flag parsing so Finder-launched apps never exit on unknown
// flags.
func filterDesktopArgs(args []string, goos string) []string {
	if goos != "darwin" {
		return args
	}
	out := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.HasPrefix(arg, "-psn_") {
			continue
		}
		out = append(out, arg)
	}
	return out
}

// isTranslocatedPath reports whether exe appears to be running inside macOS
// Gatekeeper App Translocation (a read-only randomized temporary mount).
func isTranslocatedPath(exe string) bool {
	return strings.Contains(filepath.ToSlash(exe), "/AppTranslocation/")
}

func webviewUserDataPath() string {
	cacheDir, err := os.UserCacheDir()
	if err != nil || cacheDir == "" {
		return ""
	}
	return filepath.Join(cacheDir, "com.georgebuilds.degu", "webview2")
}

// resolveRoot picks the media root: the folder the binary lives in.
//
// CLI arg always wins (so `degu /path` or `open -a degu --args /path` can
// override). With no arg, we use bundleHomeDir() — the directory the running
// degu executable sits in. There is NO automatic fallback to ~/Pictures or
// anywhere else: degu's whole proposition is "drop me into a folder and I
// serve that folder", which means putting the binary in /Applications,
// /usr/local/bin, or some other system location is a usage error rather
// than a hint to silently pivot to ~/Pictures. If os.Executable fails
// entirely we surface that — the user can recover with an explicit path.
func resolveRoot(arg string) (string, error) {
	if arg != "" {
		abs, err := filepath.Abs(arg)
		if err != nil {
			return "", fmt.Errorf("resolve %q: %w", arg, err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", fmt.Errorf("stat %q: %w", abs, err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("%q is not a directory", abs)
		}
		return abs, nil
	}

	if exe, err := os.Executable(); err == nil {
		resolved := exe
		if r, evalErr := filepath.EvalSymlinks(exe); evalErr == nil {
			resolved = r
		}
		if isTranslocatedPath(exe) || isTranslocatedPath(resolved) {
			return "", fmt.Errorf("macOS App Translocation isolated degu.app into a read-only temporary directory; drag degu.app into your media folder using Finder (do not launch it from the folder where it was unzipped), or run: xattr -cr degu.app")
		}
	}

	dir := bundleHomeDir()
	if dir == "" {
		return "", fmt.Errorf("could not determine the folder this binary lives in; pass an explicit path: degu <folder>")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("stat binary's folder %q: %w", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("binary's folder %q is not a directory", dir)
	}
	return dir, nil
}

// bundleHomeDir returns the directory the running degu binary appears to live
// in. On macOS that's the directory containing degu.app (we walk up out of
// degu.app/Contents/MacOS/). On Linux/Windows it's just the directory of the
// executable. Returns "" if os.Executable fails.
func bundleHomeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return bundleHomeDirFor(exe)
}

// bundleHomeDirFor is the path-only half of bundleHomeDir, split so tests can
// drive it without pinning to the real os.Executable.
//
// When the exe lives inside what *looks* like a macOS bundle (a parent named
// `MacOS`) but the rest of the bundle structure is missing, we deliberately
// return "" rather than the bare `…/MacOS` directory — handing back a path
// the caller may treat as a personal media root would surprise the user.
func bundleHomeDirFor(exe string) string {
	dir := filepath.Dir(exe)
	if filepath.Base(dir) == "MacOS" {
		contents := filepath.Dir(dir)
		if filepath.Base(contents) == "Contents" {
			bundle := filepath.Dir(contents)
			if strings.HasSuffix(bundle, ".app") {
				return filepath.Dir(bundle)
			}
		}
		return ""
	}
	return dir
}

// singleInstanceID keys Wails' SingleInstanceLock by a stable hash of the
// canonical media root path so multiple media folders or drives can be browsed
// simultaneously while relaunching the same folder still focuses its window.
func singleInstanceID(root string) string {
	return singleInstanceIDForOS(root, runtime.GOOS)
}

func singleInstanceIDForOS(root, goos string) string {
	canon := filepath.Clean(root)
	if resolved, err := filepath.EvalSymlinks(canon); err == nil {
		canon = resolved
	}
	canon = filepath.ToSlash(canon)
	if goos == "windows" {
		canon = strings.ToLower(canon)
	}
	sum := sha256.Sum256([]byte(canon))
	return "com.georgebuilds.degu." + hex.EncodeToString(sum[:])[:12]
}
