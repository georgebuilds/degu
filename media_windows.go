//go:build windows

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"
)

// startDesktopMediaServer starts an ephemeral loopback HTTP listener for
// read-only /api/file/ streaming on Windows so WebView2 <video> elements stream
// over TCP with Range backpressure instead of buffering entire files in Wails'
// WebResourceRequested response writer.
func startDesktopMediaServer(root string) (string, func()) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Printf("degu: loopback media server listen failed (falling back to AssetServer): %v", err)
		return "", func() {}
	}
	var tokenBytes [16]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		_ = ln.Close()
		log.Printf("degu: loopback media server token failed: %v", err)
		return "", func() {}
	}
	token := hex.EncodeToString(tokenBytes[:])

	srv := &http.Server{
		Handler:           newLoopbackMediaHandler(token, ln.Addr().String(), root),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("degu: loopback media server: %v", err)
		}
	}()

	baseURL := fmt.Sprintf("http://%s/%s", ln.Addr().String(), token)
	closeFn := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
	return baseURL, closeFn
}
