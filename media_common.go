package main

import (
	"net/http"
	"strings"

	"github.com/georgebuilds/degu/internal/api"
)

// newLoopbackMediaHandler builds a read-only GET/HEAD HTTP handler for
// /<token>/api/file/* backed by api.FileHandler. Used on Windows desktop so
// large videos stream directly over loopback TCP with HTTP Range support
// instead of being double-buffered in Wails' WebView2 AssetServer bridge.
func newLoopbackMediaHandler(token, root string) http.Handler {
	fileHandler := api.FileHandler(root, nil)
	tokenPrefix := "/" + token
	allowedPrefix := tokenPrefix + "/api/file/"

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			api.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			api.WriteJSONError(w, http.StatusForbidden, "forbidden cross-site request")
			return
		}
		if !strings.HasPrefix(r.URL.Path, allowedPrefix) {
			api.WriteJSONError(w, http.StatusNotFound, "not found")
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = strings.TrimPrefix(r.URL.Path, tokenPrefix)
		if r2.URL.RawPath != "" {
			r2.URL.RawPath = strings.TrimPrefix(r.URL.RawPath, tokenPrefix)
		}
		fileHandler.ServeHTTP(w, r2)
	})
}
