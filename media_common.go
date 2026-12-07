package main

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"

	"github.com/georgebuilds/degu/internal/api"
)

// newLoopbackMediaHandler builds a read-only GET/HEAD HTTP handler for
// /<token>/api/file/* backed by api.FileHandler. Used on Windows desktop so
// large videos stream directly over loopback TCP with HTTP Range support
// instead of being double-buffered in Wails' WebView2 AssetServer bridge.
//
// Security boundaries:
//   - Requires Host == expectedHost (defends against DNS rebinding).
//   - Requires the per-process 128-bit capability token in the URL prefix
//     compared in constant time.
//   - When Origin or Referer is present, allows only wails.localhost or
//     127.0.0.1 (WebView2 serves the SPA on http://wails.localhost/ and sends
//     Sec-Fetch-Site: cross-site to http://127.0.0.1:<port>, so we validate
//     Origin/Referer hosts instead of rejecting cross-site).
func newLoopbackMediaHandler(token, expectedHost, root string) http.Handler {
	fileHandler := api.FileHandler(root, nil)
	tokenBytes := []byte(token)
	tokenPrefix := "/" + token

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			api.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if expectedHost != "" && r.Host != expectedHost {
			api.WriteJSONError(w, http.StatusForbidden, "forbidden host")
			return
		}
		if !isAllowedLoopbackMediaCaller(r.Header.Get("Origin")) ||
			!isAllowedLoopbackMediaCaller(r.Header.Get("Referer")) {
			api.WriteJSONError(w, http.StatusForbidden, "forbidden origin")
			return
		}

		trimmed := strings.TrimPrefix(r.URL.Path, "/")
		seg, rest, ok := strings.Cut(trimmed, "/")
		if !ok || subtle.ConstantTimeCompare([]byte(seg), tokenBytes) != 1 || !strings.HasPrefix("/"+rest, "/api/file/") {
			api.WriteJSONError(w, http.StatusNotFound, "not found")
			return
		}

		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + rest
		if r2.URL.RawPath != "" {
			r2.URL.RawPath = strings.TrimPrefix(r2.URL.RawPath, tokenPrefix)
		}
		fileHandler.ServeHTTP(w, r2)
	})
}

func isAllowedLoopbackMediaCaller(raw string) bool {
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "wails.localhost" || host == "127.0.0.1" || host == "localhost"
}
