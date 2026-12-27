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
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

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

	var desktop *application.App
	var appWindow atomic.Pointer[application.WebviewWindow]
	var handler http.Handler
	var closing atomic.Bool
	var closeReady atomic.Bool
	flushed := make(chan struct{}, 1)
	beginClose := func() {
		if !closing.CompareAndSwap(false, true) {
			return
		}
		desktop.Event.Emit("degu:before-close")
		go func() {
			timer := time.NewTimer(closeFlushTimeout)
			defer timer.Stop()
			select {
			case <-flushed:
			case <-timer.C:
			}
			closeReady.Store(true)
			desktop.Quit()
		}()
	}

	instanceID := singleInstanceID(root)
	desktop = application.New(application.Options{
		Name:        "degu",
		Description: "local-first media browser",
		Icon:        appIcon,
		// The Wails runtime handles its own routes before handing application
		// requests to the same embedded handler used by the release CLI.
		Assets: application.AssetOptions{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				handler.ServeHTTP(w, r)
			}),
		},
		ShouldQuit: func() bool {
			if closeReady.Load() {
				return true
			}
			beginClose()
			return false
		},
		Mac:     application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		Windows: application.WindowsOptions{WebviewUserDataPath: webviewUserDataPath()},
		Linux:   application.LinuxOptions{ProgramName: "degu", ApplicationID: instanceID},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: instanceID,
			OnSecondInstanceLaunch: func(_ application.SecondInstanceData) {
				window := appWindow.Load()
				if window == nil || closing.Load() {
					return
				}
				application.InvokeAsync(func() {
					if closing.Load() {
						return
					}
					if runtime.GOOS == "darwin" {
						desktop.Show()
					}
					window.Show()
					window.UnMinimise()
					window.Focus()
				})
			},
		},
	})

	// Wails resolves the single-instance lock in New, before this process can
	// open the library or start its loopback media server.
	store, err := db.Open(context.Background(), root)
	if err != nil {
		fatalStartup(err.Error())
	}
	mediaBaseURL, closeMediaServer := startDesktopMediaServer(root)
	cleanup := sync.OnceFunc(func() {
		closeMediaServer()
		_ = store.Close()
	})
	defer cleanup()

	handler = server.New(server.Config{
		Root:         root,
		Version:      version,
		DB:           store,
		MediaBaseURL: mediaBaseURL,
	}).Handler()
	desktop.OnShutdown(cleanup)

	// Keep the Wails 2 asset origin for existing WebView preferences.
	webviewURL := ""
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		webviewURL = "wails://wails/"
	}
	mac := application.MacWindow{
		TitleBar:   application.MacTitleBarDefault,
		Appearance: application.NSAppearanceNameDarkAqua,
	}
	mac.WebviewPreferences.FullscreenEnabled.Set(true)
	window := desktop.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "degu",
		URL:              webviewURL,
		Width:            1280,
		Height:           820,
		MinWidth:         720,
		MinHeight:        480,
		BackgroundColour: application.NewRGB(5, 7, 21),
		Mac:              mac,
		Windows:          application.WindowsWindow{Theme: application.Dark},
		Linux:            application.LinuxWindow{Icon: appIcon, WebviewGpuPolicy: application.WebviewGpuPolicyNever},
	})
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if closeReady.Load() {
			return
		}
		event.Cancel()
		beginClose()
	})
	desktop.Event.On("degu:flushed", func(_ *application.CustomEvent) {
		if closing.Load() {
			select {
			case flushed <- struct{}{}:
			default:
			}
		}
	})
	appWindow.Store(window)

	if err := desktop.Run(); err != nil {
		cleanup()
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
	return "com.georgebuilds.degu.root" + hex.EncodeToString(sum[:])[:12]
}
